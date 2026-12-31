package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func backupFolderFixture(t *testing.T) RawWorkspaceManifest {
	t.Helper()
	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	return RawWorkspaceManifest{
		ID: "same-record", WorkspaceDir: workspace, HostID: "001122334455", Host: "192.168.1.2",
		HostName: "Shared name", Owner: "19f7aab8", OwnerName: "Shared user",
		Titles: []RawWorkspaceTitle{{TitleID: "PPSA00001", Name: "Same game"}},
	}
}

func TestWorkspaceBackupFoldersSeparateDeviceUserGameAndSourceCopy(t *testing.T) {
	base := backupFolderFixture(t)
	first, err := workspaceBackupFolders(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 4 || first[0] != "device-001122334455" || first[1] != "user-19f7aab8" || first[2] != "game-ppsa00001" {
		t.Fatal(first)
	}
	variants := []struct {
		index  int
		change func(*RawWorkspaceManifest)
	}{
		{0, func(m *RawWorkspaceManifest) { m.HostID = "aabbccddeeff" }},
		{1, func(m *RawWorkspaceManifest) { m.Owner = "another-user" }},
		{2, func(m *RawWorkspaceManifest) {
			m.Titles = []RawWorkspaceTitle{{TitleID: "PPSA00002", Name: "Same game"}}
		}},
		{3, func(m *RawWorkspaceManifest) { m.ID = "another-record" }},
		{3, func(m *RawWorkspaceManifest) {
			m.WorkspaceDir = filepath.Join(t.TempDir(), "other")
			if err := os.Mkdir(m.WorkspaceDir, 0700); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, variant := range variants {
		copy := base
		variant.change(&copy)
		folders, err := workspaceBackupFolders(copy)
		if err != nil {
			t.Fatal(err)
		}
		if folders[variant.index] == first[variant.index] {
			t.Fatal("mixed independent backups", variant.index, folders)
		}
	}
}

func TestWorkspaceBackupFoldersUseStableIdentitiesAndGameSets(t *testing.T) {
	m := backupFolderFixture(t)
	m.Titles = []RawWorkspaceTitle{{TitleID: "PPSA00002"}, {TitleID: "PPSA00001"}}
	before, err := workspaceBackupFolders(m)
	if err != nil {
		t.Fatal(err)
	}
	m.HostName = "Renamed console"
	m.OwnerName = "Renamed user"
	m.HostID = "001122334455"
	m.Owner = "19F7AAB8"
	m.Titles = []RawWorkspaceTitle{{TitleID: "ppsa00001"}, {TitleID: "PPSA00002"}, {TitleID: "PPSA00001"}}
	after, err := workspaceBackupFolders(m)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(before, after, err)
	}
	if !strings.HasPrefix(after[2], "games-") {
		t.Fatal("multi-game workspace labelled as a single game")
	}
}

func TestWorkspaceBackupFoldersKeepLocalLegacyAndUnknownSourcesSeparate(t *testing.T) {
	m := backupFolderFixture(t)
	device, err := workspaceBackupFolders(m)
	if err != nil {
		t.Fatal(err)
	}
	m.LocalOnly = true
	local, err := workspaceBackupFolders(m)
	if err != nil {
		t.Fatal(err)
	}
	m.LocalOnly = false
	m.HostID = ""
	address, err := workspaceBackupFolders(m)
	if err != nil {
		t.Fatal(err)
	}
	m.Host = ""
	unknown, err := workspaceBackupFolders(m)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]bool{}
	for _, folders := range [][]string{device, local, address, unknown} {
		if values[folders[0]] {
			t.Fatal("mixed source categories")
		}
		values[folders[0]] = true
	}
}

func TestWorkspaceBackupFoldersKeepUnusableMetadataInsideBackupRoot(t *testing.T) {
	m := backupFolderFixture(t)
	m.HostID = "../../device"
	m.Owner = "CON/../user"
	m.ID = "../record"
	m.Titles = []RawWorkspaceTitle{{TitleID: "/../../game"}}
	folders, err := workspaceBackupFolders(m)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "workspace-backups")
	path := filepath.Join(append([]string{root}, folders...)...)
	relative, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(relative) {
		t.Fatal("escaped archive root", path, err)
	}
	for _, folder := range folders {
		if strings.ContainsAny(folder, "/\\:") || strings.Contains(folder, "..") || len(folder) > 40 {
			t.Fatal("invalid backup folder", folder)
		}
	}
}
