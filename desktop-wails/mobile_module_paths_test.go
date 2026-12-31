package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMobileModulePickerCopiesOnlySelectedFilesAndScopesExports(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	source := t.TempDir()
	chosen := filepath.Join(source, "selected.json")
	if err := os.WriteFile(chosen, []byte("selected"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "unselected.json"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	guest, err := approveMobileModulePath("mobile-demo", "file", chosen)
	if err != nil || !strings.HasPrefix(guest, "/data/imports/") {
		t.Fatalf("guest path %q: %v", guest, err)
	}
	data := filepath.Join(accountDataDir(), "module-data", "mobile-demo")
	copied := filepath.Join(data, filepath.FromSlash(strings.TrimPrefix(guest, "/data/")))
	bytes, err := os.ReadFile(copied)
	if err != nil || string(bytes) != "selected" {
		t.Fatalf("selected copy: %s %v", bytes, err)
	}
	if _, err = os.Stat(filepath.Join(filepath.Dir(copied), "unselected.json")); !os.IsNotExist(err) {
		t.Fatal("unselected sibling copied")
	}
	export, err := prepareMobileModuleExport("mobile-demo", "../../fields.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = approveMobileModulePath("different-module", "save-file", export); err == nil {
		t.Fatal("cross-module export approved")
	}
	if guest, err = approveMobileModulePath("mobile-demo", "save-file", export); err != nil || !strings.HasPrefix(guest, "/data/exports/") {
		t.Fatalf("export path %q %v", guest, err)
	}
	if _, err = approveMobileModulePath("../escape", "file", chosen); err == nil {
		t.Fatal("unsafe module ID accepted")
	}
}
