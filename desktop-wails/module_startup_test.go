package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"xcsave/modulehub"
)

func TestStartupFormConsumedOnceAndInvalidatedByWrite(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	var reads atomic.Int32
	document := modulehub.FormDocument{SchemaVersion: 1, Title: "Startup", Fields: []modulehub.FormField{{ID: "money", Label: "Money", Type: "integer"}}, Values: map[string]any{"money": 10}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			reads.Add(1)
		}
		_ = json.NewEncoder(w).Encode(document)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	run := &externalModuleRun{ctx: ctx, ui: "form", sessionID: "first", url: server.URL}
	desktop.externalRuntime().running["startup-form"] = run
	ready, err := requestModuleForm(run, nil)
	if err != nil {
		t.Fatal(err)
	}
	run.initialForm = &ready
	if _, err = desktop.ModuleForm("startup-form", "other"); err == nil {
		t.Fatal("startup document crossed session boundary")
	}
	first, err := desktop.ModuleForm("startup-form", "first")
	if err != nil || first.Title != "Startup" || reads.Load() != 1 {
		t.Fatal("first display repeated startup read", reads.Load(), err)
	}
	if _, err = desktop.ModuleForm("startup-form", "first"); err != nil || reads.Load() != 2 {
		t.Fatal("later explicit read did not refresh", err)
	}
	run.initialForm = &ready
	if _, err = desktop.SaveModuleForm("startup-form", "first", map[string]any{"money": float64(20)}); err != nil {
		t.Fatal(err)
	}
	if run.initialForm != nil || reads.Load() != 3 {
		t.Fatal("write reused startup validation")
	}
	run.initialForm = &ready
	cancel()
	if _, err = desktop.ModuleForm("startup-form", "first"); err == nil {
		t.Fatal("cancelled session returned startup document")
	}
}
