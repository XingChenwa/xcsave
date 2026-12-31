package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"xcsave/modulehub"
)

func TestPortableStreamRetainsMemoryAndCancels(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	guest, err := os.ReadFile("testdata/portable-stream.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "module.wasm"), guest, 0600); err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{ID: "stream-test", Version: "1.0.0", Entry: externalModuleEntry{Type: "wasm", Command: "module.wasm", Transport: modulehub.PortableStreamTransport}}}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	for counter := 1; counter <= 3; counter++ {
		req, _ := http.NewRequest("GET", "http://module.invalid/xcsave/editor", nil)
		reply, err := p.request(req)
		if err != nil {
			t.Fatal(err)
		}
		var value struct{ Counter int }
		err = json.NewDecoder(reply.Body).Decode(&value)
		reply.Body.Close()
		if err != nil || value.Counter != counter {
			t.Fatalf("counter=%d result=%+v error=%v", counter, value, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://module.invalid/xcsave/editor/hang", nil)
	started := time.Now()
	if _, err = p.request(req); err == nil {
		t.Fatal("unresponsive guest ignored cancellation")
	}
	if time.Since(started) > 2*time.Second {
		t.Fatal("cancellation did not release guest")
	}
	req, _ = http.NewRequest("GET", "http://module.invalid/xcsave/editor", nil)
	if _, err = p.request(req); err == nil {
		t.Fatal("closed stream accepted a new request")
	}

	spinning, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer spinning.close()
	req, _ = http.NewRequest("GET", "http://module.invalid/xcsave/editor/idle-spin", nil)
	if _, err = spinning.request(req); err == nil {
		t.Fatal("guest continued running after its response")
	}
}

func TestPortableModuleFreshRandomnessPerRequest(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	guest, err := os.ReadFile("testdata/portable-random.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "module.wasm"), guest, 0600); err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{
		ID: "randomness-test", Version: "1.0.0", Entry: externalModuleEntry{Type: "wasm", Command: "module.wasm"},
	}}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	seen := map[string]bool{}
	for range 3 {
		req, _ := http.NewRequest("GET", "http://module.invalid/xcsave/editor", nil)
		reply, err := p.request(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(reply.Body)
		reply.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		var value struct {
			Random string `json:"random"`
		}
		if json.Unmarshal(body, &value) != nil || len(value.Random) != 64 || seen[value.Random] {
			t.Fatalf("fresh WASI instance reused a random value: %s", body)
		}
		seen[value.Random] = true
	}
}

func TestPortablePythonEditorHostFilesystem(t *testing.T) {
	dir := os.Getenv("XCSAVE_PORTABLE_PYTHON_MODULE")
	fixture := os.Getenv("XCSAVE_PORTABLE_PYTHON_FIXTURE")
	if dir == "" || fixture == "" {
		t.Skip("set XCSAVE_PORTABLE_PYTHON_MODULE and XCSAVE_PORTABLE_PYTHON_FIXTURE")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	work := filepath.Join(t.TempDir(), "workspace")
	if err := os.CopyFS(work, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir}
	manifest, err := os.ReadFile(filepath.Join(dir, "module.json"))
	if err != nil || json.Unmarshal(manifest, &pkg.Manifest) != nil {
		t.Fatal("invalid test module manifest", err)
	}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{ID: "ws-probe", WorkspaceDir: work}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	p.config = p.config.WithEnv("XCSAVE_MODULE_TOKEN", "host-filesystem-test")
	revision := ""
	request := func(path string, payload map[string]any, expected int) map[string]any {
		t.Helper()
		method := "GET"
		var body []byte
		if payload != nil {
			method = "POST"
			payload["workspaceId"], payload["revision"] = "ws-probe", revision
			body, _ = json.Marshal(payload)
		}
		req, _ := http.NewRequest(method, "http://module.invalid/xcsave/editor"+path, bytes.NewReader(body))
		reply, err := p.request(req)
		if err != nil {
			t.Fatal(err)
		}
		defer reply.Body.Close()
		raw, _ := io.ReadAll(reply.Body)
		if reply.StatusCode != expected {
			t.Fatalf("%s: HTTP %d: %s", path, reply.StatusCode, raw)
		}
		var result map[string]any
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		state := result
		if nested, ok := result["state"].(map[string]any); ok {
			state = nested
		}
		if next, ok := state["revision"].(string); ok {
			revision = next
		}
		return state
	}
	request("", nil, 200)
	request("/page?categoryId=i0.growth&offset=0&limit=10", nil, 200)
	target := filepath.Join(work, "image-000", "Career000", "CareerData.SAV")
	original, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	changed := request("/action", map[string]any{"query": map[string]any{"categoryId": "i0.growth"}, "rowId": "battingAP", "actionId": "editScalar", "values": map[string]any{"value": 199}}, 200)
	if changed["dirty"] != true {
		t.Fatal("action did not retain the draft")
	}
	if state := request("/history", map[string]any{"operation": "undo"}, 200); state["dirty"] != false {
		t.Fatal("undo did not restore the original value")
	}
	request("/history", map[string]any{"operation": "redo"}, 200)
	beforeSave, _ := os.ReadFile(target)
	if !bytes.Equal(original, beforeSave) {
		t.Fatal("draft mutated workspace before save")
	}
	if saved := request("/save", map[string]any{}, 200); saved["dirty"] != false {
		t.Fatal("save did not clear the draft")
	}
	afterSave, _ := os.ReadFile(target)
	if bytes.Equal(original, afterSave) {
		t.Fatal("save did not update the selected copy")
	}
}

func TestPortableGoEditorHostFilesystem(t *testing.T) {
	dir, fixture := os.Getenv("XCSAVE_PORTABLE_NIOH_MODULE"), os.Getenv("XCSAVE_PORTABLE_NIOH_FIXTURE")
	if dir == "" || fixture == "" {
		t.Skip("set XCSAVE_PORTABLE_NIOH_MODULE and XCSAVE_PORTABLE_NIOH_FIXTURE")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	work := filepath.Join(t.TempDir(), "workspace")
	if err := os.CopyFS(work, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir}
	raw, err := os.ReadFile(filepath.Join(dir, "module.json"))
	if err != nil || json.Unmarshal(raw, &pkg.Manifest) != nil {
		t.Fatal(err)
	}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{ID: "ws-probe", WorkspaceDir: work}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	p.config = p.config.WithEnv("XCSAVE_MODULE_TOKEN", "host-go-test")
	call := func(payload any) modulehub.FormDocument {
		t.Helper()
		method := "GET"
		var raw []byte
		if payload != nil {
			method = "POST"
			raw, _ = json.Marshal(payload)
		}
		req, _ := http.NewRequest(method, "http://module.invalid/xcsave/editor", bytes.NewReader(raw))
		response, err := p.request(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != 200 {
			t.Fatalf("HTTP %d: %s", response.StatusCode, body)
		}
		var doc modulehub.FormDocument
		if err = json.Unmarshal(body, &doc); err != nil {
			t.Fatal(err)
		}
		if err = modulehub.PrepareEditor(&doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	doc := call(nil)
	key := ""
	for id := range doc.Values {
		if strings.HasSuffix(id, ".gold") {
			key = id
			break
		}
	}
	if key == "" {
		t.Fatal("fixture did not load the gold field")
	}
	doc.Values[key] = json.Number("9999")
	after := call(map[string]any{"workspaceId": "ws-probe", "values": doc.Values})
	if fmt.Sprint(after.Values[key]) != "9999" {
		t.Fatal(after.Values[key])
	}
}

func TestPortableModuleRealGuest(t *testing.T) {
	pack := os.Getenv("XCSAVE_PORTABLE_EXAMPLE")
	if pack == "" {
		t.Skip("set XCSAVE_PORTABLE_EXAMPLE to the packaged four-platform demo")
	}
	info, err := modulehub.InspectPackage(pack)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	dir := filepath.Join(base, "module")
	if err = modulehub.ExtractPackage(pack, dir, info); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XCSAVE_DATA_DIR", filepath.Join(base, "host-data"))
	raw, err := os.ReadFile(filepath.Join(dir, "module.json"))
	if err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir}
	if err = json.Unmarshal(raw, &pkg.Manifest); err != nil {
		t.Fatal(err)
	}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	run := &externalModuleRun{portable: p, ctx: context.Background(), ui: "form", url: "http://127.0.0.1", workspaceID: ""}
	before, err := requestModuleForm(run, nil)
	if err != nil || before.Values["note"] != "Hello from WASI" {
		t.Fatal(before, err)
	}
	after, err := requestModuleForm(run, map[string]any{"note": "从同一个 WASI 模块保存"})
	if err != nil || after.Values["note"] != "从同一个 WASI 模块保存" {
		t.Fatal(after, err)
	}
	p.close()
	// A new guest session reads state from /data, independent of linear memory.
	p2, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p2.close()
	run.portable = p2
	reopened, err := requestModuleForm(run, nil)
	if err != nil || reopened.Values["note"] != after.Values["note"] {
		t.Fatal(reopened, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1/xcsave/form", nil)
	if _, err = p2.request(req); err == nil {
		t.Fatal("cancelled request succeeded")
	}
	data, err := os.ReadFile(filepath.Join(base, "host-data/module-data/four-platform-demo/example.json"))
	if err != nil || !bytes.Contains(data, []byte("WASI")) {
		t.Fatal(string(data), err)
	}
	if !strings.Contains(reopened.Description, "WASI interpreter") {
		t.Fatal(reopened.Description)
	}
}

func TestPortableModuleHostLifecycle(t *testing.T) {
	pack := os.Getenv("XCSAVE_PORTABLE_EXAMPLE")
	if pack == "" {
		t.Skip("set XCSAVE_PORTABLE_EXAMPLE")
	}
	info, err := modulehub.InspectPackage(pack)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	t.Setenv("XCSAVE_MODULES_DIR", filepath.Join(t.TempDir(), "modules"))
	if err = modulehub.ExtractPackage(pack, filepath.Join(externalModulesRoot(), info.Manifest.ID), info); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop()
	defer d.ShutdownExternalModules()
	var opened ModuleUIPresentation
	closed := false
	d.externalRuntime().openUI = func(p ModuleUIPresentation) error { opened = p; return nil }
	d.externalRuntime().closeUI = func(id, session string) { closed = true }
	launched, err := d.LaunchExternalModule(info.Manifest.ID, "")
	if err != nil || !launched.Running || opened.SessionID == "" {
		t.Fatal(launched, err)
	}
	form, err := d.ModuleForm(info.Manifest.ID, opened.SessionID)
	if err != nil || form.Values["note"] != "Hello from WASI" {
		t.Fatal(form, err)
	}
	saved, err := d.SaveModuleForm(info.Manifest.ID, opened.SessionID, map[string]any{"note": "Saved through the host"})
	if err != nil || saved.Values["note"] != "Saved through the host" {
		t.Fatal(saved, err)
	}
	stopped := d.StopExternalModule(info.Manifest.ID)
	if stopped.Running || !closed {
		t.Fatal(stopped, closed)
	}
}
