package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupStorageRecovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	m := &ps5TransferManager{dataDir: dir}
	if rows, err := m.listBackups(); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	if err := os.MkdirAll(filepath.Dir(m.storageConfigPath()), 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"null", "{", "[]"} {
		if err := os.WriteFile(m.storageConfigPath(), []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := m.effectiveBackupRoot(); err == nil {
			t.Fatal("damaged settings silently changed the backup root")
		}
	}
	custom := filepath.Join(dir, "external")
	if _, err := m.setBackupRoot(custom); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(custom, custom+"-offline"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.listBackups(); err == nil {
		t.Fatal("missing configured folder reported as empty")
	}
	if err := os.Rename(custom+"-offline", custom); err != nil {
		t.Fatal(err)
	}
	if _, err := m.listBackups(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.setBackupRoot(""); err != nil {
		t.Fatal(err)
	}
	if settings, err := m.storageSettings(); err != nil || settings.Custom {
		t.Fatal(settings, err)
	}
}
