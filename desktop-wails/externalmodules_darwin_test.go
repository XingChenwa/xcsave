package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDarwinExternalEntry(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "entry")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"./entry", "Windows.EXE", "bin/start.cmd", "../entry", "entry.bat"} {
		if checkModulePlatform(dir, cmd) == nil {
			t.Errorf("accepted %s", cmd)
		}
	}
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"", "./entry", "python", "python3", "node"} {
		if err := checkModulePlatform(dir, cmd); err != nil {
			t.Errorf("%s: %v", cmd, err)
		}
	}
	if err := os.Rename(exe, filepath.Join(dir, "python3")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if found, err := lookupModuleTool("python"); err != nil || found != filepath.Join(dir, "python3") {
		t.Fatalf("python3 fallback %q, %v", found, err)
	}
}
