package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortableWebIsolationAndAssets(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "ui"), 0700)
	os.WriteFile(filepath.Join(dir, "ui/index.html"), []byte("<html>module</html>"), 0600)
	os.WriteFile(filepath.Join(dir, "ui/styles.css"), []byte("body{display:grid}"), 0600)
	os.WriteFile(filepath.Join(dir, "private.txt"), []byte("private"), 0600)
	os.WriteFile(filepath.Join(dir, "web-assets.json"), []byte(`{"origin":"https://assets.example.test","prefix":"/assets3d/","paths":["thumbs/test.webp"]}`), 0600)
	p := &portableModule{}
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{Entry: externalModuleEntry{WebRoot: "ui", WebAssets: "web-assets.json"}}}
	base, err := p.startWeb(pkg, "session-secret", ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.webClose()
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(r *http.Request, v []*http.Request) error { return http.ErrUseLastResponse }}
	for _, test := range []struct {
		path     string
		status   int
		contains string
	}{
		{"", 200, "<html>module"}, {"styles.css", 200, "display:grid"},
		{"../private.txt", 404, ""}, {"%2e%2e/private.txt", 404, ""}, {"gallery/thumbs/test.webp", 302, ""},
		{"gallery/thumbs/not-allowed.webp", 404, ""}, {"module.wasm", 404, ""},
	} {
		response, e := client.Get(base + test.path)
		if e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != test.status || !strings.Contains(string(body), test.contains) {
			t.Fatalf("%s: HTTP %d", test.path, response.StatusCode)
		}
		if test.path == "styles.css" && !strings.HasPrefix(response.Header.Get("Content-Type"), "text/css") {
			t.Fatal("incorrect CSS MIME")
		}
		if response.StatusCode == 302 && response.Header.Get("Location") != "https://assets.example.test/assets3d/thumbs/test.webp" {
			t.Fatal("unexpected image redirect")
		}
	}
	u, _ := url.Parse(base)
	for _, request := range []struct{ path, host, origin string }{
		{u.Scheme + "://" + u.Host + "/", "", ""}, {base, "attacker.invalid", ""}, {base, "", "https://attacker.invalid"},
	} {
		req, _ := http.NewRequest("GET", request.path, nil)
		if request.host != "" {
			req.Host = request.host
		}
		req.Header.Set("Origin", request.origin)
		response, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		response.Body.Close()
		if response.StatusCode != 404 {
			t.Fatal("unauthorized request accepted")
		}
	}
	p2 := &portableModule{}
	offline, e := p2.startWeb(pkg, "offline-secret", ModulePreferences{Config: `{"onlineImages":false}`})
	if e != nil {
		t.Fatal(e)
	}
	defer p2.webClose()
	response, e := client.Get(offline + "gallery/thumbs/test.webp")
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if response.StatusCode != 404 || strings.Contains(response.Header.Get("Content-Security-Policy"), "assets.example.test") {
		t.Fatal("offline setting ignored")
	}
	p.webClose()
	if response, e := client.Get(base); e == nil {
		response.Body.Close()
		t.Fatal("closed session still served assets")
	}
}

func TestPortableWebExternalStoryEditor(t *testing.T) {
	dir := os.Getenv("XCSAVE_STORY_EDITOR_WEB")
	if dir == "" {
		t.Skip("set XCSAVE_STORY_EDITOR_WEB to the prepared original browser module")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	manifest, e := os.ReadFile(filepath.Join(dir, "module.json"))
	if e != nil {
		t.Fatal(e)
	}
	pkg := externalModulePackage{Dir: dir}
	if json.Unmarshal(manifest, &pkg.Manifest) != nil {
		t.Fatal("manifest")
	}
	for _, host := range []string{"windows", "darwin", "android", "ios"} {
		t.Run(host, func(t *testing.T) {
			p, e := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
			if e != nil {
				t.Fatal(e)
			}
			defer p.close()
			p.config = p.config.WithEnv("XCSAVE_MODULE_TOKEN", "test-session").WithEnv("XCSAVE_HOST_OS", host)
			for _, path := range []string{"/api/state", "/api/garments", "/api/charlooks/presets"} {
				req, _ := http.NewRequest("GET", "http://module.invalid"+path, nil)
				start := time.Now()
				response, e := p.request(req)
				if e != nil {
					t.Fatal(path, e)
				}
				raw, e := io.ReadAll(response.Body)
				response.Body.Close()
				if e != nil || response.StatusCode != 200 || !json.Valid(raw) {
					t.Fatalf("%s: HTTP %d %s %v", path, response.StatusCode, string(raw[:min(len(raw), 500)]), e)
				}
				t.Logf("%s: %d bytes in %s", path, len(raw), time.Since(start).Round(time.Millisecond))
			}
		})
	}
}

// Opt-in manual preview uses only an empty workspace, never a user's saves.
func TestPortableWebBrowserPreview(t *testing.T) {
	dir := os.Getenv("XCSAVE_STORY_EDITOR_PREVIEW")
	if dir == "" {
		t.Skip("manual preview")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	pkg := externalModulePackage{Dir: dir}
	raw, e := os.ReadFile(filepath.Join(dir, "module.json"))
	if e != nil {
		t.Fatal(e)
	}
	if json.Unmarshal(raw, &pkg.Manifest) != nil {
		t.Fatal("manifest")
	}
	p, e := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if e != nil {
		t.Fatal(e)
	}
	defer p.close()
	base, e := p.startWeb(pkg, "local-empty-workspace-preview", ModulePreferences{})
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(filepath.Dir(dir), "preview-url.txt")
	if e = os.WriteFile(file, []byte(base), 0600); e != nil {
		t.Fatal(e)
	}
	defer os.Remove(file)
	t.Log("Empty-workspace preview ready")
	deadline := time.NewTimer(20 * time.Minute)
	defer deadline.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-deadline.C:
			return
		case <-tick.C:
			if _, e = os.Stat(filepath.Join(filepath.Dir(dir), "stop-preview")); e == nil {
				return
			}
		}
	}
}
