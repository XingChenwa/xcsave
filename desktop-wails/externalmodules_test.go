package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitExternalModuleState(t *testing.T, desktop *Desktop, id, state string) ExternalModuleInfo {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		info, err := desktop.ExternalModuleStatus(id)
		if err != nil {
			t.Fatal(err)
		}
		if info.Status == state {
			return info
		}
		if time.Now().After(deadline) {
			t.Fatalf("status = %s, want %s", info.Status, state)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestExternalModuleSessionPrefixResolvedAndRotated(t *testing.T) {
	paths := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("UI readiness request exposed an authorization token")
		}
		paths <- r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", fmt.Sprintf(`{
		"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0",
		"name":"Editor","platforms":["ps5"],"ui":"web",
		"entry":{"type":"external","url":%q,"openMode":"embedded","readyTimeoutSeconds":1}
	}`, server.URL+"/{moduleToken}/"), nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	desktop.ps5transfer.backupRootOverride = t.TempDir()
	defer desktop.ShutdownExternalModules()
	defer desktop.StopHostBridge()
	opened := make(chan ModuleUIPresentation, 2)
	desktop.externalRuntime().openUI = func(p ModuleUIPresentation) error { opened <- p; return nil }
	previous := ""
	for index := 0; index < 2; index++ {
		if _, err := desktop.LaunchExternalModule("editor", ""); err != nil {
			t.Fatal(err)
		}
		waitExternalModuleState(t, desktop, "editor", "running")
		runtime := desktop.externalRuntime()
		runtime.mu.Lock()
		token := runtime.running["editor"].token
		runtime.mu.Unlock()
		if len(token) != 40 || token == previous {
			t.Fatal("Module session must get a fresh 40-character token")
		}
		select {
		case presentation := <-opened:
			if presentation.URL != server.URL+"/"+token+"/" {
				t.Fatal("Module UI did not receive its session prefix")
			}
		case <-time.After(time.Second):
			t.Fatal("Module UI did not open")
		}
		select {
		case path := <-paths:
			if path != "/"+token+"/" {
				t.Fatal("Readiness probe used a different session prefix")
			}
		case <-time.After(time.Second):
			t.Fatal("Module readiness probe was not received")
		}
		previous = token
		desktop.StopExternalModule("editor")
	}
}

func TestExternalModuleWorkspaceSwitchRequiresSavedStop(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", `{
		"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0",
		"name":"Editor","platforms":["ps5"],
		"entry":{"type":"external","url":"http://127.0.0.1:1/","openMode":"none"}
	}`, nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	defer desktop.ShutdownExternalModules()
	defer desktop.StopHostBridge()
	backupRoot := t.TempDir()
	desktop.ps5transfer.backupRootOverride = backupRoot
	firstDir, _ := writeTestRawWorkspace(t, backupRoot, "ws-A")
	if err := os.Rename(firstDir, filepath.Join(filepath.Dir(firstDir), "20260101-000001")); err != nil {
		t.Fatal(err)
	}
	writeTestRawWorkspace(t, backupRoot, "ws-B")
	first, err := desktop.LaunchExternalModule("editor", "ws-A")
	if err != nil || first.WorkspaceID != "ws-A" {
		t.Fatalf("first launch = %#v, %v", first, err)
	}
	if _, err := desktop.LaunchExternalModule("editor", "ws-B"); err == nil || !strings.Contains(err.Error(), "保存") {
		t.Fatalf("workspace switch must require saving/stopping: %v", err)
	}
	current, _ := desktop.ExternalModuleStatus("editor")
	if !current.Running || current.WorkspaceID != "ws-A" {
		t.Fatalf("current instance was changed: %#v", current)
	}
	desktop.StopExternalModule("editor")
	second, err := desktop.LaunchExternalModule("editor", "ws-B")
	if err != nil || second.WorkspaceID != "ws-B" {
		t.Fatalf("launch after stopping = %#v, %v", second, err)
	}
}

func TestExternalModuleReopensReadyUI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("web probe received a form token")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", fmt.Sprintf(`{
		"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0",
		"name":"Editor","platforms":["ps5"],
		"entry":{"type":"external","url":%q,"openMode":"browser","readyTimeoutSeconds":1}
	}`, server.URL), nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	desktop.ps5transfer.backupRootOverride = t.TempDir()
	defer desktop.ShutdownExternalModules()
	defer desktop.StopHostBridge()
	opened := make(chan string, 3)
	desktop.externalRuntime().openUI = func(presentation ModuleUIPresentation) error { opened <- presentation.URL; return nil }
	if _, err := desktop.LaunchExternalModule("editor", ""); err != nil {
		t.Fatal(err)
	}
	waitExternalModuleState(t, desktop, "editor", "running")
	if _, err := desktop.LaunchExternalModule("editor", ""); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 2; index++ {
		select {
		case url := <-opened:
			if url != server.URL {
				t.Fatalf("opened %q", url)
			}
		case <-time.After(time.Second):
			t.Fatal("ready module UI was not reopened")
		}
	}
}

func TestExternalModuleReadinessFailureIsVisible(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer server.Close()
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", fmt.Sprintf(`{
		"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0",
		"name":"Editor","platforms":["ps5"],
		"entry":{"type":"external","url":%q,"readyTimeoutSeconds":1}
	}`, server.URL), nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	desktop.ps5transfer.backupRootOverride = t.TempDir()
	defer desktop.ShutdownExternalModules()
	defer desktop.StopHostBridge()
	desktop.externalRuntime().openUI = func(ModuleUIPresentation) error { t.Error("unready UI must not open"); return nil }
	if _, err := desktop.LaunchExternalModule("editor", ""); err != nil {
		t.Fatal(err)
	}
	info := waitExternalModuleState(t, desktop, "editor", "error")
	if !strings.Contains(info.Error, "超时") {
		t.Fatalf("missing diagnostic: %#v", info)
	}
}

func TestModuleCatalogKeepsIncompatiblePackageDiagnostics(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "future", `{
		"schemaVersion":1,"apiVersion":2,"id":"future","version":"1.0.0",
		"minHostVersion":"999.0.0","name":"Future editor","platforms":["ps5"],
		"entry":{"type":"external","url":"http://127.0.0.1:1/","openMode":"none"}
	}`, nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	entries := desktop.ModuleCatalog()
	if len(entries) != 1 || entries[0].Compatible || entries[0].Status != "incompatible" || !strings.Contains(entries[0].Error, "999.0.0") {
		t.Fatalf("catalog = %#v", entries)
	}
	if _, err := desktop.LaunchExternalModule("future", ""); err == nil || !strings.Contains(err.Error(), "999.0.0") {
		t.Fatalf("incompatible module launch lost its diagnostic: %v", err)
	}
}

func writeTestExternalModule(t testing.TB, root, id, manifest string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if json.Unmarshal([]byte(manifest), &document) == nil {
		if entry, ok := document["entry"].(map[string]any); ok && entry["type"] == "external" &&
			(entry["command"] == nil || entry["command"] == "" || entry["command"] == "python" || entry["command"] == "cmd") {
			writeNativeFixture(t, dir)
			entry["command"] = nativeFixtureCommand()
			entry["args"] = []string{"-test.run=^TestNativeFixtureProcess$"}
			entry["env"] = map[string]string{"XCSAVE_NATIVE_FIXTURE": "1"}
			raw, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			manifest = string(raw)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "module.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestExternalModulesDiscovery(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", `{
		"schemaVersion": 1,
		"apiVersion": 2,
		"id": "editor",
		"version": "1.2.3",
		"name": {"zh": "测试编辑器", "en": "Test Editor"},
		"shortName": {"zh": "测试", "en": "Test"},
		"subtitle": {"zh": "PS5 · 存档编辑"},
		"description": {"zh": "自带 UI 与后端的模块"},
		"platforms": ["ps5"],
		"titleIds": ["PPSA01547", "PPSA38500"],
		"entry": {"type": "external", "command": "python", "args": ["server.py"], "url": "http://127.0.0.1:48620/", "openMode": "browser"},
		"ui": "external",
		"assets": {"cover": "assets/cover.svg", "icon": "assets/icon.svg"},
		"permissions": ["loopback"]
	}`, map[string]string{
		"assets/cover.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#111"/></svg>`,
		"assets/icon.svg":  `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8" fill="#f00"/></svg>`,
	})
	writeTestExternalModule(t, root, "broken", `{"schemaVersion":1,"apiVersion":9,"id":"broken","version":"1.0.0","name":"Broken","platforms":["ps5"],"entry":{"type":"external","command":"x"}}`, nil)

	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	modules := desktop.ExternalModules()
	if len(modules) != 1 {
		t.Fatalf("modules = %#v", modules)
	}
	module := modules[0]
	if module.ID != "editor" || module.Version != "1.2.3" || module.Name != "测试编辑器" ||
		module.ShortName != "测试" || module.Subtitle != "PS5 · 存档编辑" ||
		len(module.TitleIDs) != 2 || module.TitleIDs[0] != "PPSA01547" ||
		module.Status != "stopped" || module.Running || module.UI != "web" {
		t.Fatalf("module = %#v", module)
	}
	if !strings.HasPrefix(module.CoverDataURL, "data:image/svg+xml;base64,") ||
		!strings.HasPrefix(module.IconDataURL, "data:image/svg+xml;base64,") {
		t.Fatalf("assets = %q / %q", module.CoverDataURL, module.IconDataURL)
	}
	if module.URL != "http://127.0.0.1:48620/" {
		t.Fatalf("url = %q", module.URL)
	}
}

func TestExternalModuleLaunchNativeFixture(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "noop", `{
		"schemaVersion": 1,
		"apiVersion": 2,
		"id": "noop",
		"version": "1.0.0",
		"name": "No-op",
		"platforms": ["ps5"],
		"entry": {"type": "external", "url": "http://127.0.0.1:1/", "openMode": "none"}
	}`, nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	defer desktop.ShutdownExternalModules()
	defer desktop.StopHostBridge()

	info, err := desktop.LaunchExternalModule("noop", "")
	if err != nil {
		t.Fatal(err)
	}
	if !info.Running || info.Status == "stopped" {
		t.Fatalf("info = %#v", info)
	}
	bridge := desktop.HostBridgeInfo()
	if !bridge.Running || bridge.URL == "" || bridge.Token == "" {
		t.Fatalf("bridge = %#v", bridge)
	}
	if _, err := os.Stat(filepath.Join(accountDataDir(), "bridge.json")); err != nil {
		t.Fatalf("bridge.json missing: %v", err)
	}
	stopped := desktop.StopExternalModule("noop")
	if stopped.Running {
		t.Fatalf("module still running after stop: %#v", stopped)
	}
}

func TestExternalModuleLaunchInjectsEnvironmentNative(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "envecho", `{
		"schemaVersion": 1,
		"apiVersion": 2,
		"id": "envecho",
		"version": "1.0.0",
		"name": "Env Echo",
		"platforms": ["ps5"],
		"entry": {
			"type": "external",
			"command": "cmd",
			"args": ["/c", "echo %XCSAVE_BRIDGE_URL%>bridge-url.txt"],
			"openMode": "none"
		}
	}`, nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	defer desktop.ShutdownExternalModules()
	defer desktop.StopHostBridge()

	info, err := desktop.LaunchExternalModule("envecho", "")
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "envecho" {
		t.Fatalf("info = %#v", info)
	}
	path := filepath.Join(root, "envecho", "bridge-url.txt")
	deadline := time.Now().Add(8 * time.Second)
	for {
		raw, readErr := os.ReadFile(path)
		if readErr == nil && strings.TrimSpace(string(raw)) != "" {
			if !strings.HasPrefix(strings.TrimSpace(string(raw)), "http://127.0.0.1:") {
				t.Fatalf("bridge url = %q", string(raw))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("module did not write bridge-url.txt: %v", readErr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestRawWorkspaceModuleRouteFindsExternalModule(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", `{
		"schemaVersion": 1,
		"apiVersion": 2,
		"id": "editor",
		"version": "1.0.0",
		"name": {"zh": "测试编辑器", "en": "Test Editor"},
		"platforms": ["ps5"],
		"titleIds": ["PPSA01547", "PPSA38500"],
		"entry": {"type": "external", "url": "http://127.0.0.1:1/", "openMode": "none"}
	}`, nil)
	t.Setenv("XCSAVE_MODULES_DIR", root)
	manager := &ps5TransferManager{}
	id, name := manager.moduleRoute("PPSA01547")
	if id != "editor" || name != "测试编辑器" {
		t.Fatalf("moduleRoute = %q / %q, want editor / 测试编辑器", id, name)
	}
	if id, _ := manager.moduleRoute("PPSA99999"); id != "" {
		t.Fatalf("unexpected route for unknown title: %q", id)
	}
}
