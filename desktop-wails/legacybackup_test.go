package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyBackupsVisibleWithNewDefaultAndCustomScope(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := &ps5TransferManager{dataDir: t.TempDir()}
	want := map[string]bool{}
	for _, product := range []string{"fun.xcsave", "com.xiaohaweb.save"} {
		dir := filepath.Join(home, "Documents", product, "save", "ps5", "user", "PPSA00001", "20261225-120000")
		writeLibraryFile(t, filepath.Join(dir, "download.json"), []byte(`{"schema":1,"raw":true}`))
		writeLibraryFile(t, filepath.Join(dir, "local/workspace/workspace.json"), []byte(`{"schema":1,"id":"`+product+`"}`))
		want[product] = true
	}
	rows, err := m.listBackups()
	if err != nil || len(rows) != 2 {
		t.Fatalf("old backups hidden when new directory is absent: %d %v", len(rows), err)
	}
	workspaces, err := m.listRawWorkspaces()
	if err != nil || len(workspaces) != 2 {
		t.Fatal(workspaces, err)
	}
	for _, workspace := range workspaces {
		if !want[workspace.ID] {
			t.Fatal("unexpected backup root")
		}
	}
	settings, err := m.storageSettings()
	if err != nil || len(settings.LegacyBackupRoots) != 2 || settings.BackupRoot != filepath.Join(home, "Documents", "xcsave", "save") {
		t.Fatal(settings, err)
	}
	if _, err = m.setBackupRoot(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	rows, err = m.listBackups()
	if err != nil || len(rows) != 0 {
		t.Fatal("custom scope unexpectedly included legacy files", err)
	}
	for _, product := range []string{"fun.xcsave", "com.xiaohaweb.save"} {
		path := filepath.Join(home, "Documents", product, "save", "ps5", "user", "PPSA00001", "20261225-120000", "download.json")
		data, err := os.ReadFile(path)
		if err != nil || string(data) != `{"schema":1,"raw":true}` {
			t.Fatal("legacy record changed", err)
		}
	}
}
