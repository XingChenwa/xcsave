package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceLocationCacheReadsCurrentMetadataAndTracksRoots(t *testing.T) {
	m := &ps5TransferManager{dataDir: t.TempDir(), backupRootOverride: t.TempDir()}
	dir := filepath.Join(m.backupRootOverride, "ps5", "user", "PPSA00001", "one")
	workspace := filepath.Join(dir, rawWorkspaceRel)
	writeLibraryFile(t, filepath.Join(dir, "download.json"), []byte(`{"schema":1,"raw":true}`))
	manifest := filepath.Join(workspace, rawWorkspaceManifestName)
	writeLibraryFile(t, manifest, []byte(`{"schema":1,"id":"location-test","owner":"before"}`))
	first, err := m.rawWorkspaceByID("location-test")
	if err != nil || first.Owner != "before" {
		t.Fatal(first, err)
	}
	writeLibraryFile(t, manifest, []byte(`{"schema":1,"id":"location-test","owner":"after"}`))
	again, err := m.rawWorkspaceByID("location-test")
	if err != nil || again.Owner != "after" || again.DownloadDir != dir || again.WorkspaceDir != workspace {
		t.Fatal("cached save content instead of just its location", again, err)
	}
	if err = os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if _, err = m.rawWorkspaceByID("location-test"); err == nil {
		t.Fatal("cached missing metadata")
	}
	writeLibraryFile(t, manifest, []byte(`{"schema":1,"id":"location-test"}`))
	if _, err = m.rawWorkspaceByID("location-test"); err != nil {
		t.Fatal(err)
	}
	m.backupRootOverride = t.TempDir()
	if _, err = m.rawWorkspaceByID("location-test"); err == nil {
		t.Fatal("cache crossed backup scopes")
	}
}

func TestDuplicateWorkspaceIdentityRequiresSeparateImport(t *testing.T) {
	m := &ps5TransferManager{dataDir: t.TempDir(), backupRootOverride: t.TempDir()}
	for _, copy := range []string{"one", "two"} {
		dir := filepath.Join(m.backupRootOverride, "ps5", "user", "PPSA00001", copy)
		writeLibraryFile(t, filepath.Join(dir, "download.json"), []byte(`{"schema":1}`))
		writeLibraryFile(t, filepath.Join(dir, rawWorkspaceRel, rawWorkspaceManifestName), []byte(`{"schema":1,"id":"duplicate"}`))
	}
	if _, err := m.rawWorkspaceByID("duplicate"); err == nil || !strings.Contains(err.Error(), "独立副本") {
		t.Fatal("ambiguous identity silently chose a backup", err)
	}
}
