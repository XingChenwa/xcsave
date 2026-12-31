package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceArchiveSnapshotAndExclusiveTarget(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(filepath.Join(workspace, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"workspace.json": `{"schema":1,"id":"fixture"}`, "nested/story.dat": "local editable file", "notes.txt": "local notes"}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(workspace, filepath.FromSlash(name)), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(root, "snapshot.zip")
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := archiveLocalWorkspace(workspace, target)
	if err != nil || saved != filepath.Join(canonicalRoot, "snapshot.zip") {
		t.Fatal(saved, err)
	}
	archive, err := zip.OpenReader(saved)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	found := 0
	for _, file := range archive.File {
		if strings.Contains(file.Name, "\\") || strings.HasPrefix(file.Name, "/") || strings.Contains(file.Name, "..") {
			t.Fatal("nonportable archive path", file.Name)
		}
		if file.FileInfo().IsDir() {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil || string(data) != files[file.Name] {
			t.Fatal("archive contents changed", file.Name, err)
		}
		found++
	}
	if found != len(files) {
		t.Fatal("missing files", found)
	}
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := archiveLocalWorkspace(workspace, target); err == nil {
		t.Fatal("overwrote an existing archive")
	}
	after, err := os.ReadFile(target)
	if err != nil || string(before) != string(after) {
		t.Fatal("existing archive changed", err)
	}
	for name, want := range files {
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(name)))
		if err != nil || string(data) != want {
			t.Fatal("source changed", name, err)
		}
	}
}

func TestWorkspaceArchiveRejectsDestinationInsideWorkspace(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "recursive.zip")
	if _, err := archiveLocalWorkspace(root, target); err == nil {
		t.Fatal("archived into the input tree")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("created a recursive output", err)
	}
}

func TestWorkspaceArchiveRejectsMissingSourceWithoutCreatingOutput(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "output.zip")
	if _, err := archiveLocalWorkspace(filepath.Join(root, "missing"), target); err == nil {
		t.Fatal("accepted missing workspace")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("left an incomplete output", err)
	}
}

func TestWorkspaceArchiveBackupsAreDistinctAndPreserveSource(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", filepath.Join(root, "profile"))
	workspace := filepath.Join(root, "source", "workspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "workspace.json"), []byte(`{"schema":1,"id":"local-fixture","titles":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "source", "imported.zip"), []byte("opaque original fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	d := &Desktop{}
	legacyDirectory := filepath.Join(root, "profile", "workspace-backups")
	if err := os.MkdirAll(legacyDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(legacyDirectory, "old-snapshot.zip")
	if err := os.WriteFile(legacyPath, []byte("historical archive"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := d.BackupExistingWorkspace(workspace)
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.BackupExistingWorkspace(workspace)
	if err != nil {
		t.Fatal(err)
	}
	canonicalLegacy, err := filepath.EvalSymlinks(legacyDirectory)
	if err != nil {
		t.Fatal(err)
	}
	relative, relErr := filepath.Rel(canonicalLegacy, filepath.Dir(first))
	if first == second || filepath.Dir(first) != filepath.Dir(second) || relErr != nil || !filepath.IsLocal(relative) || len(strings.Split(relative, string(filepath.Separator))) != 4 {
		t.Fatal(first, second)
	}
	legacy, err := os.ReadFile(legacyPath)
	if err != nil || string(legacy) != "historical archive" {
		t.Fatal("moved or overwrote a historical archive", err)
	}
	for _, path := range []string{first, second} {
		z, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(z.File) != 1 || z.File[0].Name != "workspace.json" {
			t.Fatal("unexpected snapshot contents")
		}
		_ = z.Close()
	}
	data, err := os.ReadFile(filepath.Join(root, "source", "imported.zip"))
	if err != nil || string(data) != "opaque original fixture" {
		t.Fatal("changed source package", err)
	}
}

func TestWorkspaceArchiveMissingPreparedCopyNeverImports(t *testing.T) {
	root := t.TempDir()
	profile := filepath.Join(root, "profile")
	t.Setenv("XCSAVE_DATA_DIR", profile)
	source := filepath.Join(root, "source.asav")
	if err := os.WriteFile(source, []byte("local fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Desktop{}).BackupExistingWorkspace(source); err == nil {
		t.Fatal("accepted missing prepared workspace")
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("created an unexpected backup or import", err)
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 || files[0].Name() != "source.asav" {
		t.Fatal("source changed", err)
	}
}
