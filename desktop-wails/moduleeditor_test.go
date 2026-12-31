package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"xcsave/modulehub"
)

func TestPagedModuleSessionValidationAndNativePickerApproval(t *testing.T) {
	state := modulehub.EditorState{Revision: "1"}
	var writes atomic.Int32
	action := modulehub.EditorCommand{ID: "import", Label: "导入车辆", Fields: []modulehub.EditorParameter{{FormField: modulehub.FormField{ID: "file", Type: "text", Label: "文件", Required: true}, Picker: "file"}}, Values: map[string]any{"file": ""}, Mutates: true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("X-XCSAVE-Editor-Protocol") != "2" {
			t.Error("missing session auth or protocol negotiation")
			http.Error(w, "unauthorized", 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xcsave/editor":
			_ = json.NewEncoder(w).Encode(modulehub.FormDocument{SchemaVersion: 2, Title: "大数据编辑器", State: &state, Categories: []modulehub.EditorCategory{{ID: "stats", Name: "统计"}}})
		case "/xcsave/editor/page":
			_ = json.NewEncoder(w).Encode(modulehub.EditorPage{CategoryID: "stats", State: state, Offset: 23720, Limit: 40, Total: 23760, Rows: []modulehub.EditorRow{{ID: "last", Title: "23760", Actions: []modulehub.EditorCommand{action}}}})
		case "/xcsave/editor/action":
			writes.Add(1)
			_ = json.NewEncoder(w).Encode(state)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := &externalModuleRun{url: srv.URL, ui: "editor", sessionID: "session", ctx: ctx, token: "test-token"}
	d.externalRuntime().running["paged"] = run
	doc, err := d.ModuleForm("paged", "session")
	if err != nil || doc.SchemaVersion != 2 {
		t.Fatalf("catalog %v %v", doc, err)
	}
	q := modulehub.EditorQuery{CategoryID: "stats", Offset: 23720, Limit: 40}
	page, err := d.ModuleEditorPage("paged", "session", q)
	if err != nil || page.Total != 23760 {
		t.Fatalf("page %v %v", page, err)
	}
	if _, err = d.ModuleEditorPage("paged", "stale", q); err == nil {
		t.Fatal("stale session accepted")
	}
	in := modulehub.EditorInvocation{Revision: "1", Query: q, RowID: "last", ActionID: "import", Values: map[string]any{"file": "C:/chosen.json"}}
	if _, err = d.ModuleEditorAction("paged", "session", in); err == nil || !strings.Contains(err.Error(), "文件选择器") {
		t.Fatalf("unapproved file passed: %v", err)
	}
	run.editorPaths = map[string]string{editorPathKey(in, "file"): "C:/chosen.json"}
	if _, err = d.ModuleEditorAction("paged", "session", in); err != nil {
		t.Fatal(err)
	}
	in.Revision = "old"
	if _, err = d.ModuleEditorAction("paged", "session", in); err == nil {
		t.Fatal("stale revision accepted")
	}
	in.Revision = "1"
	in.RowID = "forged"
	if _, err = d.ModuleEditorAction("paged", "session", in); err == nil {
		t.Fatal("forged row accepted")
	}
	if writes.Load() != 1 {
		t.Fatalf("unexpected module mutations: %d", writes.Load())
	}
}

func TestPagedPythonExampleThroughDesktopRPC(t *testing.T) {
	python, err := exec.LookPath("python")
	if err != nil {
		t.Skip("Python 3 not installed")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_, port, _ := net.SplitHostPort(address)
	_ = listener.Close()
	root, err := filepath.Abs("../examples/paged-editor-demo")
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, filepath.Join(root, "server.py"))
	cmd.Env = append(os.Environ(), "XCSAVE_PORT="+port, "XCSAVE_MODULE_TOKEN=example-token", "XCSAVE_MODULE_DATA_DIR="+data, "XCSAVE_WORKSPACE_ID=")
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	run := &externalModuleRun{url: "http://" + address, ui: "editor", sessionID: "example-session", ctx: ctx, token: "example-token"}
	d.externalRuntime().running["paged-editor-demo"] = run
	var doc modulehub.FormDocument
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		doc, err = d.ModuleForm("paged-editor-demo", run.sessionID)
		if err == nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err != nil || doc.SchemaVersion != 2 {
		t.Fatalf("example startup %v", err)
	}
	q := modulehub.EditorQuery{CategoryID: "stats", Offset: 23720, Limit: 40}
	page, err := d.ModuleEditorPage("paged-editor-demo", run.sessionID, q)
	if err != nil || page.Total != 23760 || len(page.Rows) != 40 {
		t.Fatalf("full dataset page: %v %v", page, err)
	}
	in := modulehub.EditorInvocation{Revision: page.State.Revision, Query: q, RowID: "r23759", ActionID: "edit", Values: map[string]any{"value": float64(123)}}
	st, err := d.ModuleEditorAction("paged-editor-demo", run.sessionID, in)
	if err != nil || !st.Dirty {
		t.Fatalf("action %v %v", st, err)
	}
	choice := modulehub.EditorInvocation{Revision: st.Revision, Query: q, ActionID: "choose", FieldID: "item", Offset: 23700}
	options, err := d.ModuleEditorOptions("paged-editor-demo", run.sessionID, choice)
	if err != nil || options.Total != 23760 || len(options.Options) != 60 {
		t.Fatalf("remote choices: %v %v", options, err)
	}
	st, err = d.SaveModuleEditor("paged-editor-demo", run.sessionID, st.Revision)
	if err != nil || st.Dirty {
		t.Fatalf("save: %v %v", st, err)
	}
	raw, err := os.ReadFile(filepath.Join(data, "demo-values.json"))
	if err != nil || !strings.Contains(string(raw), `"23759": 123`) {
		t.Fatalf("saved values: %s %v", raw, err)
	}
}
