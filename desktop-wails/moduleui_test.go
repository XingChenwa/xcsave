package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"xcsave/modulehub"
)

func TestModuleFormResponseLimitAndTrailingJSON(t *testing.T) {
	doc := `{"schemaVersion":1,"title":"Test","fields":[{"id":"x","type":"text","label":"X"}],"values":{}}`
	for _, extra := range []string{"{}", strings.Repeat(" ", 1<<20)} {
		res := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(doc + extra))}
		if _, err := decodeModuleForm(context.Background(), res, "form"); err == nil {
			t.Fatal("invalid response accepted")
		}
	}
}

func TestPythonAndURLModuleExamplesAreRejected(t *testing.T) {
	for _, example := range []string{"external-module-demo", "native-form-demo", "standard-editor-demo", "url-only"} {
		t.Run(example, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("XCSAVE_MODULES_DIR", root)
			t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			var raw []byte
			if example == "url-only" {
				raw = []byte(fmt.Sprintf(`{"schemaVersion":1,"apiVersion":2,"id":"url-only","version":"1.0.0","name":"Legacy URL","platforms":["pc"],"workspaceMode":"none","entry":{"type":"external","url":%q,"openMode":"embedded"}}`, server.URL))
			} else {
				var err error
				raw, err = os.ReadFile(filepath.Join("..", "examples", example, "module.json"))
				if err != nil {
					t.Fatal(err)
				}
			}
			var manifest externalModuleManifest
			if err := json.Unmarshal(raw, &manifest); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, manifest.ID)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			// Keep the legacy declaration verbatim; the native fixture helper
			// intentionally supplies compiled entries for current protocol tests.
			if err := os.WriteFile(filepath.Join(dir, "module.json"), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadExternalModulePackage(dir); err == nil || !strings.Contains(err.Error(), "原生") {
				t.Fatalf("non-native package passed discovery: %v", err)
			}
			desktop := NewDesktop()
			t.Cleanup(func() { desktop.ShutdownExternalModules(); desktop.StopHostBridge() })
			var opened atomic.Int32
			desktop.externalRuntime().openUI = func(ModuleUIPresentation) error { opened.Add(1); return nil }
			catalog := desktop.ModuleCatalog()
			if len(catalog) != 1 || catalog[0].ID != manifest.ID || catalog[0].Compatible || !strings.Contains(catalog[0].Error, "原生") {
				t.Fatalf("legacy module lost its native migration diagnostic: %#v", catalog)
			}
			if _, err := desktop.LaunchExternalModule(manifest.ID, ""); err == nil || !strings.Contains(err.Error(), "原生") {
				t.Fatalf("non-native package was launched: %v", err)
			}
			if opened.Load() != 0 || requests.Load() != 0 || len(desktop.ModuleUIPresentations()) != 0 {
				t.Fatal("rejected package opened a UI or contacted its legacy backend")
			}
		})
	}
}

func TestNativeModuleFormLoadsSavesAndKeepsSessionBoundary(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	root := t.TempDir()
	t.Setenv("XCSAVE_MODULES_DIR", root)
	desktop := NewDesktop()
	desktop.ps5transfer.backupRootOverride = t.TempDir()
	var mu sync.Mutex
	var posts int
	document := modulehub.FormDocument{SchemaVersion: 1, Title: "Stats", Fields: []modulehub.FormField{{ID: "money", Label: "Money", Type: "integer", Required: true}, {ID: "account", Label: "Account", Type: "text", ReadOnly: true}}, Values: map[string]any{"money": float64(10), "account": "owner"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt := desktop.externalRuntime()
		rt.mu.Lock()
		run := rt.running["native-editor"]
		token := ""
		if run != nil {
			token = run.token
		}
		rt.mu.Unlock()
		if token == "" || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/backend/xcsave/form" {
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "POST" {
			var body struct {
				WorkspaceID string         `json:"workspaceId"`
				Values      map[string]any `json:"values"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			document.Values = body.Values
			posts++
		}
		_ = json.NewEncoder(w).Encode(document)
	}))
	defer server.Close()
	writeTestExternalModule(t, root, "native-editor", fmt.Sprintf(`{"schemaVersion":1,"apiVersion":2,"id":"native-editor","version":"1.0.0","minHostVersion":"0.1.0","name":"Native Editor","platforms":["ps5"],"ui":"form","entry":{"type":"external","url":%q,"openMode":"embedded","readyTimeoutSeconds":1}}`, server.URL+"/backend"), nil)
	opened := make(chan ModuleUIPresentation, 1)
	desktop.externalRuntime().openUI = func(ui ModuleUIPresentation) error { opened <- ui; return nil }
	closed := make(chan string, 2)
	desktop.externalRuntime().closeUI = func(id, sessionID string) { closed <- sessionID }
	t.Cleanup(func() { desktop.ShutdownExternalModules(); desktop.StopHostBridge() })
	if _, err := desktop.LaunchExternalModule("native-editor", ""); err != nil {
		t.Fatal(err)
	}
	var ui ModuleUIPresentation
	select {
	case ui = <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("native form did not open")
	}
	if ui.Mode != "form" || ui.SessionID == "" {
		t.Fatalf("presentation: %#v", ui)
	}
	loaded, err := desktop.ModuleForm(ui.ID, ui.SessionID)
	if err != nil || loaded.Values["account"] != "owner" {
		t.Fatalf("form: %#v %v", loaded, err)
	}
	if _, err = desktop.SaveModuleForm(ui.ID, ui.SessionID, map[string]any{"money": float64(25), "account": "owner"}); err != nil {
		t.Fatal(err)
	}
	if _, err = desktop.SaveModuleForm(ui.ID, ui.SessionID, map[string]any{"money": float64(25), "account": "tampered"}); err == nil {
		t.Fatal("read-only field update reached engine")
	}
	if _, err = desktop.SaveModuleForm(ui.ID, "old-session", map[string]any{}); err == nil {
		t.Fatal("stale session reached engine")
	}
	mu.Lock()
	count := posts
	mu.Unlock()
	if count != 1 {
		t.Fatalf("unexpected writes: %d", count)
	}
	desktop.StopExternalModule(ui.ID)
	if _, err = desktop.ModuleForm(ui.ID, ui.SessionID); err == nil {
		t.Fatal("stopped session remained accessible")
	}
	select {
	case id := <-closed:
		if id != ui.SessionID {
			t.Fatal("closed wrong UI session")
		}
	default:
		t.Fatal("module UI was not closed with its backend")
	}
}
func TestNativeFormRejectsRedirectAndCancelsStoppedRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("redirect") == "1" {
			http.Redirect(w, r, "http://example.com", 302)
			return
		}
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	run := &externalModuleRun{url: server.URL + "?redirect=1", ctx: ctx, token: strings.Repeat("a", 64)}
	if _, err := requestModuleForm(run, nil); err == nil || !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("redirect accepted: %v", err)
	}
	run.url = server.URL
	done := make(chan error, 1)
	go func() { _, err := requestModuleForm(run, nil); done <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled request succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("stopped request was not cancelled")
	}
}
