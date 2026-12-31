package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
)

func TestPortableWebFailureResponses(t *testing.T) {
	for _, tt := range []struct {
		name, code string
		err        error
		closed     bool
		status     int
	}{
		{"timeout", "module_timeout", fmt.Errorf("private-save-path?token=secret: %w", context.DeadlineExceeded), true, 504},
		{"stopped", "module_stopped", errors.New("private-save-path?token=secret"), true, 503},
		{"failed", "module_request_failed", errors.New("private-save-path?token=secret"), false, 502},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var logged string
			p := &portableModule{closed: tt.closed, logWebFailure: func(code string) { logged = code }}
			w := httptest.NewRecorder()
			p.writeWebRequestError(w, tt.err)
			var body map[string]string
			if w.Code != tt.status || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["code"] != tt.code || body["error"] == "" {
				t.Fatalf("expected structured %s error, got HTTP %d", tt.code, w.Code)
			}
			if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || logged != tt.code {
				t.Fatal("browser error or diagnostic category missing")
			}
			if strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "private-save-path") {
				t.Fatal("guest or session details leaked into the browser response")
			}
		})
	}
}

func TestPortableWebGuestFailureKeepsBrowserAvailable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "ui"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui/index.html"), []byte("module shell"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &portableModule{runtime: wazero.NewRuntime(context.Background()), ctx: context.Background(), web: true, stream: true, webGate: make(chan struct{}, 1)}
	defer p.close()
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{Entry: externalModuleEntry{WebRoot: "ui"}}}
	base, err := p.startWeb(pkg, "test-browser-session", ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	p.closeGuest()
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(base + "api/missions")
	if err != nil {
		t.Fatal("guest failure aborted the browser connection:", err)
	}
	var body map[string]string
	err = json.NewDecoder(response.Body).Decode(&body)
	response.Body.Close()
	if err != nil || response.StatusCode != 503 || body["code"] != "module_stopped" {
		t.Fatal("closed guest did not return its recovery message")
	}
	response, err = client.Get(base)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal("browser shell unavailable after guest failure")
	}
	p.close()
	if response, err = client.Get(base); err == nil {
		response.Body.Close()
		t.Fatal("explicit stop did not close the browser session")
	}
}

// Opt-in regression uses a private copy of a supplied workspace, only GET
// requests, and verifies that every source byte survives the page reads.
func TestPortableWebStoryPages(t *testing.T) {
	dir, source := os.Getenv("XCSAVE_STORY_EDITOR_WEB"), os.Getenv("XCSAVE_STORY_EDITOR_WORKSPACE")
	if dir == "" || source == "" {
		t.Skip("set XCSAVE_STORY_EDITOR_WEB and XCSAVE_STORY_EDITOR_WORKSPACE for the read-only story-page regression")
	}
	if err := noModuleLinks(source); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.CopyFS(workspace, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	digest := func() map[string][32]byte {
		files := map[string][32]byte{}
		if err := filepath.WalkDir(workspace, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if err == nil {
				files[path] = sha256.Sum256(data)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := digest()
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	manifest, err := os.ReadFile(filepath.Join(dir, "module.json"))
	if err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir}
	if err = json.Unmarshal(manifest, &pkg.Manifest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	var input struct{ ID string }
	if err = json.Unmarshal(data, &input); err != nil || input.ID == "" {
		t.Fatal("fixture workspace ID missing")
	}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{ID: input.ID, WorkspaceDir: workspace}, ModulePreferences{Config: `{"onlineImages":false}`})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	p.config = p.config.WithEnv("XCSAVE_MODULE_TOKEN", "read-only-story-test")
	base, err := p.startWeb(pkg, "read-only-story-test", ModulePreferences{Config: `{"onlineImages":false}`})
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 130 * time.Second}
	get := func(endpoint string) []byte {
		t.Helper()
		start := time.Now()
		response, err := client.Get(base + strings.TrimPrefix(endpoint, "/"))
		if err != nil {
			t.Fatal(strings.Split(endpoint, "?")[0], err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, (32<<20)+1))
		var failure struct{ Error string }
		_ = json.Unmarshal(body, &failure)
		if err != nil || len(body) > 32<<20 || response.StatusCode != 200 || !json.Valid(body) || failure.Error != "" {
			t.Fatalf("%s: HTTP %d, error %q, read error %v", strings.Split(endpoint, "?")[0], response.StatusCode, failure.Error, err)
		}
		t.Logf("%s: %d bytes in %s", strings.Split(endpoint, "?")[0], len(body), time.Since(start).Round(time.Millisecond))
		return body
	}
	var state struct{ Slots []struct{ File string } }
	if json.Unmarshal(get("/api/state"), &state) != nil || len(state.Slots) == 0 {
		t.Fatal("fixture story slot did not load")
	}
	t.Logf("loaded %d story slots", len(state.Slots))
	for _, endpoint := range []string{"/api/missions", "/api/slot", "/api/stats", "/api/savedata", "/api/completion", "/api/trophies", "/api/items", "/api/garage", "/api/world", "/api/items/catalog", "/api/garments", "/api/charlooks/presets"} {
		get(endpoint + "?file=" + url.QueryEscape(state.Slots[0].File))
	}
	if !reflect.DeepEqual(before, digest()) {
		t.Fatal("GET page requests modified the workspace")
	}
}
