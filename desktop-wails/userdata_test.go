package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanProfileIsolation(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "HOME", "USERPROFILE"} {
		t.Setenv(k, home)
	}
	t.Setenv("XCSAVE_DATA_DIR", "")
	t.Setenv("XCSAVE_MODULES_DIR", "")
	parent, err := os.UserConfigDir()
	rel, relErr := filepath.Rel(home, parent)
	if err != nil || relErr != nil || !filepath.IsLocal(rel) {
		t.Fatal("test home not isolated")
	}
	store := func(p, value string) {
		t.Helper()
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
	}
	backup := func(root, id string) {
		dir := filepath.Join(root, "ps5", "demo", "PPSA10000", "20261217-124500")
		store(filepath.Join(dir, "download.json"), `{"schema":1,"raw":true}`)
		store(filepath.Join(dir, filepath.FromSlash(rawWorkspaceRel), rawWorkspaceManifestName), `{"schema":1,"id":"`+id+`"}`)
	}
	appRoot := filepath.Join(parent, "fun.xcsave")
	profile := filepath.Join(appRoot, "profile")
	defaultRoot := filepath.Join(home, "Documents", "xcsave", "save")
	priorRoot := filepath.Join(home, "Documents", "fun.xcsave", "save")
	oldPrefs, _ := json.Marshal(ps5StorageFile{BackupRoot: priorRoot})
	oldDevice := strings.Repeat("a", 32)
	old := []string{filepath.Join(parent, "other-client"), appRoot}
	for _, dir := range old {
		store(filepath.Join(dir, "device-id"), oldDevice)
		store(filepath.Join(dir, "account-hub-v1.json"), "old-secret")
		store(filepath.Join(dir, "save-provider"), "moon")
		store(filepath.Join(dir, "ps5", "storage.json"), string(oldPrefs))
		store(filepath.Join(dir, "modules", "demo", "module.json"), "old")
	}
	backup(priorRoot, "old")
	d := NewDesktop()
	if betaSingleInstanceID != betaProductID || d.account.dataDir != profile || d.ps5pair.dataDir != profile || d.ps5transfer.dataDir != profile || d.garlic.dataDir != profile || webviewDataDir() != filepath.Join(profile, "webview") || externalModulesRoot() != filepath.Join(profile, "modules") {
		t.Fatal("inconsistent data roots", profile)
	}
	if d.account.lastError != "" || d.account.deviceID == "" || d.account.deviceID == oldDevice || !d.garlic.moonEnabled.Load() {
		t.Fatal("inherited old state")
	}
	for _, file := range []string{"account-hub-v1.json", "modules/demo/module.json", "ps5/storage.json", "save-provider"} {
		if _, e := os.Stat(filepath.Join(profile, file)); !os.IsNotExist(e) {
			t.Fatal("imported", file)
		}
	}
	if root, e := d.ps5transfer.effectiveBackupRoot(); e != nil || root != defaultRoot {
		t.Fatal(root, e)
	}
	store(filepath.Join(profile, "ps5", "consoles", "demo", "downloads", "old", "download.json"), "{}")
	store(filepath.Join(profile, "ps5", "consoles", "demo", "downloads", "old", filepath.FromSlash(rawWorkspaceRel), rawWorkspaceManifestName), `{"schema":1,"id":"hidden"}`)
	check := func(d *Desktop, want ...string) {
		t.Helper()
		rows, e := d.PS5Backups()
		if e != nil {
			t.Fatal(e)
		}
		work, e := d.ps5transfer.listRawWorkspaces()
		if e != nil {
			t.Fatal(e)
		}
		if len(rows) != len(want) || len(work) != len(want) {
			t.Fatal("unexpected backup scope", want, rows, work)
		}
		for _, id := range want {
			found := false
			for _, item := range work {
				found = found || item.ID == id
			}
			if !found {
				t.Fatal("missing preserved backup", id)
			}
		}
	}
	check(d, "old")
	backup(defaultRoot, "new")
	check(d, "new", "old")
	if _, err = d.SetPS5BackupRoot(priorRoot); err != nil {
		t.Fatal(err)
	}
	again := NewDesktop()
	if again.account.deviceID != d.account.deviceID {
		t.Fatal("fresh profile must persist across launches")
	}
	check(again, "old")
	if _, err = again.SetPS5BackupRoot(""); err != nil {
		t.Fatal(err)
	}
	check(again, "new", "old")
	for _, dir := range old {
		for file, want := range map[string]string{"device-id": oldDevice, "account-hub-v1.json": "old-secret", "ps5/storage.json": string(oldPrefs), "modules/demo/module.json": "old"} {
			b, e := os.ReadFile(filepath.Join(dir, file))
			if e != nil || string(b) != want {
				t.Fatal("previous files changed", file, e)
			}
		}
	}
}

func TestExplicitProfilePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dir)
	if accountDataDir() != dir || webviewDataDir() != filepath.Join(dir, "webview") {
		t.Fatal("explicit profile override ignored")
	}
}
