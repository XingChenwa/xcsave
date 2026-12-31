package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wasisys "github.com/tetratelabs/wazero/sys"
	"xcsave/modulehub"
)

func TestPortableFailureDiagnosticsAreBoundedAndPrivate(t *testing.T) {
	for _, item := range []struct{ text, code string }{
		{"MemoryError: C:/Users/private/file?token=secret", "module_memory_limit"},
		{"can't open file /workspace/private-save", "module_resource_missing"},
		{"usage: private-tool --secret", "module_entry_arguments"},
		{"private diagnostic", "module_exited"},
	} {
		output := &portableDiagnosticOutput{}
		large := strings.Repeat("x", 80<<10)
		if n, err := output.Write([]byte(large)); err != nil || n != len(large) || len(output.tail) != 64<<10 {
			t.Fatal("stderr volume killed or exceeded its limit")
		}
		_, _ = output.Write([]byte(item.text))
		err := portableGuestFailure(wasisys.NewExitError(2), output)
		var failure *portableFailure
		if !errors.As(err, &failure) || failure.code != item.code || failure.exit != 2 {
			t.Fatal("wrong diagnostic category", err)
		}
		for _, forbidden := range []string{"secret", "private", "C:/", "/workspace"} {
			if strings.Contains(err.Error(), forbidden) || strings.Contains(logDetail(err), forbidden) {
				t.Fatal("raw guest details leaked")
			}
		}
	}
	if err := portableGuestFailure(context.DeadlineExceeded, &portableDiagnosticOutput{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("deadline cause lost")
	}
}

func TestPortableVerboseStderrAndExitTwoRecovery(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	code, err := os.ReadFile("testdata/portable-stream.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "module.wasm"), code, 0600); err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{ID: "failure-fixture", Version: "1.0.0", Entry: externalModuleEntry{Type: "wasm", Command: "module.wasm", Transport: modulehub.PortableStreamTransport}}}
	p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	request, _ := http.NewRequest("GET", "http://module.invalid/xcsave/editor/verbose", nil)
	response, err := p.request(request)
	if err != nil {
		t.Fatal("stderr volume interrupted guest", err)
	}
	response.Body.Close()
	request, _ = http.NewRequest("GET", "http://module.invalid/xcsave/editor/exit-two", nil)
	_, err = p.request(request)
	var failure *portableFailure
	if !errors.As(err, &failure) || failure.exit != 2 || failure.code != "module_resource_missing" {
		t.Fatal("exit two was not classified", err)
	}
	_, again := p.request(request)
	if again == nil || again.Error() != err.Error() {
		t.Fatal("closed guest lost its useful diagnostic", again)
	}
}
