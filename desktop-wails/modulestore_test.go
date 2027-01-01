package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"xcsave/modulehub"
)

type storeFixture struct {
	desktop      *Desktop
	root         string
	data         string
	manifest     modulehub.Manifest
	archive      []byte
	release      modulehub.Release
	servePackage func(http.ResponseWriter, *http.Request)
}

func newStoreFixture(t *testing.T) *storeFixture {
	t.Helper()
	f := &storeFixture{root: t.TempDir(), data: t.TempDir()}
	f.manifest = modulehub.Manifest{SchemaVersion: 1, APIVersion: 2, ID: "test-editor", Version: "1.1.0", Name: modulehub.Localized{Zh: "Test editor"}, Authors: []modulehub.Author{{Name: "Author A"}, {Name: "Author B"}}, Language: "Go", Hosts: []string{runtime.GOOS}, Platforms: []string{"ps5"}, Entry: modulehub.Entry{Type: "external", Command: nativeFixtureCommand(), Args: []string{"-test.run=^TestNativeFixtureProcess$"}, Env: map[string]string{"XCSAVE_NATIVE_FIXTURE": "1"}, OpenMode: "none"}}
	var buffer bytes.Buffer
	z := zip.NewWriter(&buffer)
	manifestBytes, _ := json.Marshal(f.manifest)
	for name, content := range map[string][]byte{"module.json": manifestBytes, f.manifest.Entry.Command: nativeFixtureExecutable(t)} {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		mode := os.FileMode(0600)
		if name == f.manifest.Entry.Command {
			mode = 0755
		}
		header.SetMode(mode)
		w, err := z.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.archive = buffer.Bytes()
	hash := sha256.Sum256(f.archive)
	f.release = modulehub.Release{Key: "reviewed", Version: f.manifest.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, Runtime: "native", Hosts: []string{runtime.GOOS}, Size: int64(len(f.archive)), SHA256: hex.EncodeToString(hash[:]), DownloadURL: "/package"}
	f.servePackage = func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(f.archive) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/modules":
			if r.URL.Query().Get("runtime") != "native" || r.URL.Query().Get("os") != runtime.GOOS || r.URL.Query().Get("arch") != runtime.GOARCH {
				t.Error("module catalog did not request the current native target")
			}
			_ = json.NewEncoder(w).Encode(modulehub.Catalog{SchemaVersion: 1, Modules: []modulehub.Module{{ID: f.manifest.ID, Name: f.manifest.Name.Display(), Authors: f.manifest.Authors, Language: f.manifest.Language, Platforms: f.manifest.Platforms, Releases: []modulehub.Release{f.release}}}})
		case "/v1/app-updates":
			_ = json.NewEncoder(w).Encode(modulehub.AppUpdate{Available: true, CurrentVersion: betaVersion, Release: &f.release})
		case "/package":
			f.servePackage(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Setenv("XCSAVE_DATA_DIR", f.data)
	t.Setenv("XCSAVE_MODULES_DIR", f.root)
	f.desktop = NewDesktop()
	f.desktop.storeOverride = server.URL
	f.desktop.account.baseURL = server.URL
	f.desktop.account.token = strings.Repeat("t", 43)
	f.desktop.ps5transfer.backupRootOverride = t.TempDir()
	t.Cleanup(func() { f.desktop.CancelModuleTransfer(); waitTransferFinished(t, f.desktop); server.Close() })
	return f
}

func waitTransferFinished(t *testing.T, d *Desktop) ModuleTransferStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		status := d.ModuleTransferStatus()
		if status.State == "complete" || status.State == "failed" || status.State == "cancelled" || status.State == "idle" {
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("transfer did not finish")
	return ModuleTransferStatus{}
}

func (f *storeFixture) installPrevious(t *testing.T) string {
	t.Helper()
	previous := f.manifest
	previous.Version = "1.0.0"
	raw, _ := json.Marshal(previous)
	dir := filepath.Join(f.root, "previous-folder")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "module.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(dir, filepath.FromSlash(previous.Entry.Command))
	if err := os.MkdirAll(filepath.Dir(command), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(command, nativeFixtureExecutable(t), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old-marker"), []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestModuleStoreInstallsReviewedPackageAndUpdatesExistingFolder(t *testing.T) {
	f := newStoreFixture(t)
	target := f.installPrevious(t)
	prefs := filepath.Join(f.data, "module-data", f.manifest.ID, "prefs.json")
	if err := os.MkdirAll(filepath.Dir(prefs), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prefs, []byte("persistent settings"), 0600); err != nil {
		t.Fatal(err)
	}
	catalog, err := f.desktop.AvailableModules()
	if err != nil || len(catalog) != 1 || !catalog[0].UpdateAvailable || catalog[0].Authors[1].Name != "Author B" {
		t.Fatalf("catalog: %#v, %v", catalog, err)
	}
	if _, err = f.desktop.StartModuleInstall(f.manifest.ID, f.manifest.Version); err != nil {
		t.Fatal(err)
	}
	if status := waitTransferFinished(t, f.desktop); status.State != "complete" {
		t.Fatalf("install: %#v", status)
	}
	if _, err = os.Stat(filepath.Join(target, "old-marker")); !os.IsNotExist(err) {
		t.Fatal("old code remained")
	}
	if _, err = os.Stat(filepath.Join(target, filepath.FromSlash(f.manifest.Entry.Command))); err != nil {
		t.Fatal(err)
	}
	installed := f.desktop.ModuleCatalog()
	if len(installed) != 1 || installed[0].Version != "1.1.0" || installed[0].Authors[0].Name != "Author A" || !installed[0].Compatible {
		t.Fatalf("installed: %#v", installed)
	}
	if content, err := os.ReadFile(prefs); err != nil || string(content) != "persistent settings" {
		t.Fatal("persistent module data changed")
	}
	entries, _ := os.ReadDir(f.root)
	if len(entries) != 1 {
		t.Fatalf("temporary install or rollback directories remained: %#v", entries)
	}
}

func TestModuleStoreRejectsBadHashWithoutReplacingPreviousVersion(t *testing.T) {
	f := newStoreFixture(t)
	target := f.installPrevious(t)
	f.release.SHA256 = strings.Repeat("0", 64)
	if _, err := f.desktop.StartModuleInstall(f.manifest.ID, f.manifest.Version); err != nil {
		t.Fatal(err)
	}
	status := waitTransferFinished(t, f.desktop)
	if status.State != "failed" || !strings.Contains(status.Error, "哈希") {
		t.Fatalf("status: %#v", status)
	}
	if data, err := os.ReadFile(filepath.Join(target, "old-marker")); err != nil || string(data) != "previous" {
		t.Fatal("previous version damaged")
	}
	entries, _ := os.ReadDir(f.root)
	if len(entries) != 1 {
		t.Fatal("failed package was not cleaned up")
	}
}

func TestModuleStoreCancellationPreservesPreviousVersion(t *testing.T) {
	f := newStoreFixture(t)
	target := f.installPrevious(t)
	started := make(chan struct{})
	f.servePackage = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(f.archive)))
		_, _ = w.Write(f.archive[:10])
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}
	if _, err := f.desktop.StartModuleInstall(f.manifest.ID, f.manifest.Version); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("download did not start")
	}
	if _, err := f.desktop.StartModuleInstall(f.manifest.ID, f.manifest.Version); err == nil {
		t.Fatal("concurrent install accepted")
	}
	f.desktop.CancelModuleTransfer()
	if status := waitTransferFinished(t, f.desktop); status.State != "cancelled" {
		t.Fatalf("status: %#v", status)
	}
	if _, err := os.Stat(filepath.Join(target, "old-marker")); err != nil {
		t.Fatal("previous package damaged")
	}
}

func TestModuleStoreBlocksIncompatibleAndRunningEditors(t *testing.T) {
	f := newStoreFixture(t)
	f.release.MinHostVersion = "999.0.0"
	if _, err := f.desktop.StartModuleInstall(f.manifest.ID, f.manifest.Version); err == nil || !strings.Contains(err.Error(), "升级") {
		t.Fatalf("host requirement ignored: %v", err)
	}
	f.release.MinHostVersion = ""
	f.installPrevious(t)
	if _, err := f.desktop.LaunchExternalModule(f.manifest.ID, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.desktop.ShutdownExternalModules(); f.desktop.StopHostBridge() })
	if _, err := f.desktop.StartModuleInstall(f.manifest.ID, f.manifest.Version); err == nil || !strings.Contains(err.Error(), "停止") {
		t.Fatalf("running editor replaced: %v", err)
	}
}

func TestAppUpdateDownloadAndIntegrityFailure(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprint(corrupt), func(t *testing.T) {
			f := newStoreFixture(t)
			f.archive = []byte("MZ-verified-test-installer")
			if runtime.GOOS == "darwin" {
				f.archive = []byte("xar!verified-test-installer")
			}
			hash := sha256.Sum256(f.archive)
			f.desktop.account.token = ""
			f.release.Version = "999.0.0"
			f.release.ArtifactType = "installer"
			f.release.Size = int64(len(f.archive))
			f.release.SHA256 = hex.EncodeToString(hash[:])
			if corrupt {
				f.release.SHA256 = strings.Repeat("0", 64)
			}
			if _, err := f.desktop.StartAppUpdateDownload(f.release.Version); err != nil {
				t.Fatal(err)
			}
			status := waitTransferFinished(t, f.desktop)
			expected := "Download software update completed"
			if corrupt {
				expected = "Download software update failed"
			}
			found := false
			for _, entry := range f.desktop.logs.snapshot(0).Entries {
				if entry.Source == "update" && entry.Message == expected {
					found = true
				}
			}
			if !found {
				t.Fatal("missing update diagnostic", expected, status, f.desktop.logs.snapshot(0).Entries)
			}
			if corrupt {
				if status.State != "failed" {
					t.Fatalf("bad hash accepted: %#v", status)
				}
				entries, _ := os.ReadDir(filepath.Join(f.data, "updates"))
				if len(entries) != 0 {
					t.Fatal("corrupt installer retained")
				}
			} else {
				if status.State != "complete" {
					t.Fatalf("update: %#v", status)
				}
				data, err := os.ReadFile(status.Path)
				if err != nil || !bytes.Equal(data, f.archive) {
					t.Fatal("downloaded update differs")
				}
			}
		})
	}
}

func TestModuleStoreURLRejectsInsecureRemoteAndForeignArtifacts(t *testing.T) {
	for _, value := range []string{"http://example.com", "https://user:password@example.com", "https://other.example/package.zip"} {
		if _, err := resolveStoreURL("https://example.com", value); err == nil {
			t.Fatalf("invalid store accepted: %s", value)
		}
	}

}

type hubTransportFunc func(*http.Request) (*http.Response, error)

func (fn hubTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// Exercise the production addresses without using the live service. The
// loopback fixtures intentionally keep v1 for local integration tests.
func TestDesktopServiceOrigins(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	t.Setenv("XCSAVE_MODULES_DIR", t.TempDir())
	d := NewDesktop()
	const api = "https://api.xcsave.fun/v2"
	const updates = "https://api.github.com/repos/" + modulehub.ClientReleaseRepository + "/releases/latest"
	if url, err := d.account.endpoint("/auth/start"); err != nil || url != api+"/auth/start" {
		t.Fatalf("account endpoint: %s, %v", url, err)
	}
	d.account.token = "test-account"
	name := "xcsave-v99999.0.0-windows-amd64-setup.exe"
	if runtime.GOOS == "darwin" {
		name = "xcsave-v99999.0.0-macos-universal.dmg"
	}
	release := &modulehub.Release{
		Version: "99999.0.0", OS: runtime.GOOS, Arch: runtime.GOARCH, ArtifactType: "installer",
		Size: 128, SHA256: strings.Repeat("a", 64), DownloadURL: modulehub.ClientReleasePage + "/download/v99999.0.0/" + name,
	}
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = hubTransportFunc(func(r *http.Request) (*http.Response, error) {
		target := r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
		authorized := target == api+"/inbox" || target == api+"/saves"
		if (authorized && r.Header.Get("Authorization") != "Bearer test-account") ||
			(!authorized && r.Header.Get("Authorization") != "") {
			t.Errorf("unexpected authorization for %s", target)
		}
		w := httptest.NewRecorder()
		switch target {
		case api + "/inbox":
			w.WriteString(`{}`)
		case api + "/saves", api + "/games":
			w.WriteString(`[]`)
		case api + "/modules":
			w.WriteString(`{"schemaVersion":1,"modules":[]}`)
		case api + "/themes":
			w.WriteString(`{"themes":[]}`)
		case updates:
			if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
				t.Error("update request disclosed account or version details")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v99999.0.0", "assets": []any{map[string]any{
				"name": name, "browser_download_url": release.DownloadURL, "size": release.Size, "digest": "sha256:" + release.SHA256,
			}}})
		default:
			t.Errorf("unexpected service request: %s", target)
			w.WriteHeader(http.StatusNotFound)
		}
		return w.Result(), nil
	})
	if _, err := d.Messages(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SharedSaves(false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GameDirectory(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AvailableModules(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ThemeStoreCatalog(); err != nil {
		t.Fatal(err)
	}
	if got, err := d.CheckAppUpdate(); err != nil || got.Release == nil || got.Release.DownloadURL != release.DownloadURL {
		t.Fatalf("GitHub update service: %#v, %v", got, err)
	}
	release.DownloadURL = "https://other.example/downloads/installer"
	if _, err := d.CheckAppUpdate(); err == nil {
		t.Fatal("accepted a foreign URL for an installer")
	}
}

// Explicit opt-in checks the deployed service and downloads its published
// installer over normal TLS without running the installer or touching user data.
func TestLiveDistributionReadOnly(t *testing.T) {
	base := os.Getenv("XCSAVE_LIVE_STORE_URL")
	if base == "" {
		t.Skip("set XCSAVE_LIVE_STORE_URL to verify a deployed release")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	t.Setenv("XCSAVE_MODULES_DIR", t.TempDir())
	if base != hubBaseURL {
		t.Fatalf("expected %s", hubBaseURL)
	}
	desktop := NewDesktop()
	if _, err := desktop.AvailableModules(); err != nil {
		t.Fatal(err)
	}
	current := betaVersion
	from := os.Getenv("XCSAVE_LIVE_PREVIOUS_VERSION")
	if from != "" {
		if update, err := desktop.CheckAppUpdate(); err != nil || update.Available || update.CurrentVersion != current {
			t.Fatalf("current build %s should be up to date: %#v, %v", current, update, err)
		}
		betaVersion = from
	} else {
		betaVersion = "0.0.0"
	}
	t.Cleanup(func() { betaVersion = current })
	update, err := desktop.CheckAppUpdate()
	if err != nil || !update.Available || update.Release == nil {
		t.Fatalf("published update: %#v, %v", update, err)
	}
	if from != "" && (update.CurrentVersion != from || update.Release.Version != current) {
		t.Fatalf("expected %s -> %s, got %s -> %s", from, current, update.CurrentVersion, update.Release.Version)
	}
	if file := os.Getenv("XCSAVE_LIVE_INSTALLER"); file != "" {
		hash, size, err := modulehub.HashFile(file)
		if err != nil || hash != update.Release.SHA256 || size != update.Release.Size {
			t.Fatalf("published package differs from the local installer: %v", err)
		}
	}
	t.Logf("published %s, %d bytes, SHA256 %s", update.Release.Version, update.Release.Size, update.Release.SHA256)
	if _, err = desktop.StartAppUpdateDownload(update.Release.Version); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { desktop.CancelModuleTransfer(); waitTransferFinished(t, desktop) })
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		status := desktop.ModuleTransferStatus()
		if status.State == "failed" || status.State == "cancelled" {
			t.Fatalf("download: %#v", status)
		}
		if status.State == "complete" {
			hash, size, err := modulehub.HashFile(status.Path)
			if err != nil || hash != update.Release.SHA256 || size != update.Release.Size {
				t.Fatalf("downloaded artifact differs: %s %d %v", hash, size, err)
			}
			t.Log("public HTTPS download matches the published installer")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("live download timed out")
}

func TestHostedArtworkDoesNotRelaxPackageOrigins(t *testing.T) {
	base := "https://api.xcsave.fun"
	hosted := "https://i.uuze.cn/uploadsi/2026/12/19/cover.png"
	if got, err := resolveStoreImageURL(base, hosted); err != nil || got != hosted {
		t.Fatal(got, err)
	}
	if _, err := resolveStoreURL(base, hosted); err == nil {
		t.Fatal("image host accepted as package origin")
	}
	for _, raw := range []string{"http://i.uuze.cn/uploadsi/x.png", "https://other.example/uploadsi/x.png", "https://user@i.uuze.cn/uploadsi/x.png", "https://i.uuze.cn/api/upload", "https://i.uuze.cn/uploadsi/x.png?token=secret", "https://i.uuze.cn/uploadsi/%2e%2e/x"} {
		if _, err := resolveStoreImageURL(base, raw); err == nil {
			t.Fatal("invalid artwork accepted", raw)
		}
	}
}
