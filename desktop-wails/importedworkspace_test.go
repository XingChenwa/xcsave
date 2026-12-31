package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func historicalImport(t *testing.T) (*Desktop, rawUploadFixture) {
	t.Helper()
	f := newRawUploadFixture(t)
	t.Setenv("XCSAVE_DATA_DIR", f.DataDir)
	t.Setenv("XCSAVE_MODULES_DIR", t.TempDir())
	d := NewDesktop()
	t.Cleanup(d.StopHostBridge)
	t.Cleanup(d.ShutdownExternalModules)
	d.ps5transfer.backupRootOverride = filepath.Join(f.DataDir, "ps5-backups")
	// Simulate the state left by the former built-in editor.
	path := filepath.Join(f.DownloadDir, "download.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r ps5DownloadRecord
	if err = json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	r.ModuleID = "retired"
	r.Raw = false
	r.Workspace = ""
	data, err = json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(f.WorkspaceDir, filepath.Join(f.DataDir, "old-copy")); err != nil {
		t.Fatal(err)
	}
	return d, f
}

func TestImportedWorkspacePreservesEditsAndUsesSelectedTitle(t *testing.T) {
	d, f := historicalImport(t)
	rows, err := d.PS5Backups()
	if err != nil || len(rows) != 1 || !rows[0].Raw || rows[0].HasWorkspace {
		t.Fatalf("legacy listing: %v %v", rows, err)
	}
	if _, err := os.Stat(f.WorkspaceDir); !os.IsNotExist(err) {
		t.Fatal("listing extracted an import")
	}
	ws, err := d.PS5RawWorkspace(rows[0].DownloadDir)
	if err != nil {
		t.Fatal(err)
	}
	if ws.ID == "" || len(ws.Images) != 1 || ws.Images[0].Leaf != f.Leaf || ws.Images[0].TitleID != f.TitleID {
		t.Fatalf("workspace: %#v", ws)
	}
	if _, err := d.selectExternalWorkspace(externalModuleManifest{TitleIDs: []string{"OTHER"}}, ws.ID); err == nil {
		t.Fatal("accepted incompatible title")
	}
	selected, err := d.selectExternalWorkspace(externalModuleManifest{TitleIDs: []string{f.TitleID}}, ws.ID)
	if err != nil || selected.WorkspaceDir != f.WorkspaceDir {
		t.Fatalf("selection failed: %v", err)
	}
	member := filepath.Join("image-000", f.Leaf, "saves", "SARC0000")
	edited := filepath.Join(f.WorkspaceDir, member)
	if err = os.WriteFile(edited, f.EditedData, 0600); err != nil {
		t.Fatal(err)
	}
	again, err := d.PS5RawWorkspace(f.PackPath)
	if err != nil || again.ID != ws.ID {
		t.Fatalf("reopen: %v", err)
	}
	content, err := os.ReadFile(edited)
	if err != nil || string(content) != string(f.EditedData) {
		t.Fatal("reopen lost edits")
	}
	if string(rawUploadReadZip(t, f.PackPath)[filepath.ToSlash(member)]) != string(f.OriginalData) {
		t.Fatal("original import changed")
	}
	for _, path := range []string{f.WorkspaceDir, f.PackPath} {
		link, err := loadPS5UploadLinkage(path, f.DataDir)
		if err != nil || !link.Record.Raw || link.WorkspaceDir != f.WorkspaceDir {
			t.Fatalf("wrong upload adapter for %s: %v", path, err)
		}
	}
}

func TestImportedWorkspaceRejectsInvalidAndUnlistedImports(t *testing.T) {
	d, f := historicalImport(t)
	root := d.ps5transfer.backupRootOverride
	d.ps5transfer.backupRootOverride = t.TempDir()
	if _, err := d.PS5RawWorkspace(f.PackPath); err == nil {
		t.Fatal("materialized unlisted file")
	}
	d.ps5transfer.backupRootOverride = root
	rawUploadWriteZip(t, f.PackPath, map[string][]byte{"image-000/wrong/data": []byte("bad")})
	if _, err := d.PS5RawWorkspace(f.PackPath); err == nil {
		t.Fatal("accepted mismatched image")
	}
	if _, err := os.Stat(f.WorkspaceDir); !os.IsNotExist(err) {
		t.Fatal("partial workspace left behind")
	}
	if err := os.Mkdir(f.WorkspaceDir, 0700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(f.WorkspaceDir, "unsaved")
	if err := os.WriteFile(keep, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PS5RawWorkspace(f.DownloadDir); err == nil {
		t.Fatal("overwrote a workspace missing its manifest")
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "edited" {
		t.Fatal("existing files removed")
	}
}
