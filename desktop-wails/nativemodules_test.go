package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNativeModuleDirectDispatchHasNoNetworkAndEndsWithSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &externalModuleRun{ctx: ctx, native: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"direct":true}`)
	})}
	request := httptest.NewRequest("GET", "http://127.0.0.1/xcsave/editor", nil)
	response, err := moduleRoundTrip(run, nil, request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != `{"direct":true}` {
		t.Fatal(string(body))
	}
	cancel()
	if _, err := moduleRoundTrip(run, nil, request); err == nil {
		t.Fatal("closed native session accepted requests")
	}
	run.ctx = context.Background()
	run.native = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, strings.Repeat("x", (4<<20)+1)) })
	if _, err := moduleRoundTrip(run, nil, request); err == nil {
		t.Fatal("oversized native response accepted")
	}
}

func TestNativeExecutableRequiresHostBinary(t *testing.T) {
	name, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = checkNativeModuleExecutable(filepath.Dir(name), filepath.Base(name), runtime.GOOS, runtime.GOARCH); err != nil {
		t.Fatal(err)
	}
	other := "arm64"
	if runtime.GOARCH == "arm64" {
		other = "amd64"
	}
	if err = checkNativeModuleExecutable(filepath.Dir(name), filepath.Base(name), runtime.GOOS, other); err == nil {
		t.Fatal("wrong architecture accepted")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "script.exe"), []byte("print('not native')"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"", "python", "script.exe", "../outside.exe"} {
		if err = checkNativeModuleExecutable(dir, command, runtime.GOOS, runtime.GOARCH); err == nil {
			t.Fatalf("accepted %q", command)
		}
	}
}

func TestNativeMobilePickerUsesOnlyCopiedRealPath(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	source := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(source, []byte("selected"), 0600); err != nil {
		t.Fatal(err)
	}
	copy, err := approveNativeMobileModulePath("native-editor", "file", source)
	if err != nil {
		t.Fatal(err)
	}
	if copy == source || !filepath.IsAbs(copy) || strings.HasPrefix(copy, "/data/") {
		t.Fatal("native picker returned virtual or original path", copy)
	}
	data, err := os.ReadFile(copy)
	if err != nil || string(data) != "selected" {
		t.Fatal(string(data), err)
	}
}
