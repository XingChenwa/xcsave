package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localFixture(t *testing.T) (*Core, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "notes"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("local text"), 0600); err != nil {
		t.Fatal(err)
	}
	core := &Core{}
	if err := core.selectRoot(root); err != nil {
		t.Fatal(err)
	}
	return core, root
}
func TestCoreStartsWithoutAccessingAnyFolder(t *testing.T) {
	view, err := (&Core{}).Browse("")
	if err != nil || view.Label != "" || len(view.Entries) != 0 {
		t.Fatal(view, err)
	}
	if _, err := (&Core{}).ReadText("readme.txt"); err == nil {
		t.Fatal("read without selection")
	}
}
func TestCoreListsAndPreviewsOnlySelectedFiles(t *testing.T) {
	core, _ := localFixture(t)
	view, err := core.Browse("")
	if err != nil || len(view.Entries) != 2 || !view.Entries[0].Directory {
		t.Fatal(view, err)
	}
	text, err := core.ReadText("readme.txt")
	if err != nil || text != "local text" {
		t.Fatal(text, err)
	}
	if _, err := core.Browse("../"); err == nil {
		t.Fatal("accepted an outside path")
	}
	if _, err := core.ReadText("../outside.txt"); err == nil {
		t.Fatal("accepted an outside file")
	}
}
func TestCoreTextPreviewRejectsOversizeBinaryAndOtherFormats(t *testing.T) {
	core, root := localFixture(t)
	files := map[string][]byte{"large.txt": make([]byte, 512*1024+1), "invalid.txt": {0xff, 0xfe}, "data.bin": []byte("text")}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := core.ReadText(name); err == nil {
			t.Fatal("accepted", name)
		}
	}
}
func TestCoreBackupsSeparateRootsAndPreserveOriginals(t *testing.T) {
	profile := t.TempDir()
	t.Setenv("XCSAVE_PUBLIC_DATA_DIR", profile)
	a, sourceA := localFixture(t)
	b, _ := localFixture(t)
	first, err := a.BackupFolder("")
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.BackupFolder("")
	if err != nil {
		t.Fatal(err)
	}
	other, err := b.BackupFolder("")
	if err != nil {
		t.Fatal(err)
	}
	if first.Path == second.Path || filepath.Dir(first.Path) != filepath.Dir(second.Path) || filepath.Dir(first.Path) == filepath.Dir(other.Path) {
		t.Fatal(first, second, other)
	}
	data, err := os.ReadFile(filepath.Join(sourceA, "readme.txt"))
	if err != nil || string(data) != "local text" {
		t.Fatal("source changed", err)
	}
	reader, err := zip.OpenReader(first.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	found := false
	for _, file := range reader.File {
		if strings.HasPrefix(file.Name, "/") || strings.Contains(file.Name, "..") {
			t.Fatal("invalid entry", file.Name)
		}
		if file.Name != "readme.txt" {
			continue
		}
		f, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || string(data) != "local text" {
			t.Fatal("archive content changed", err)
		}
		found = true
	}
	if !found {
		t.Fatal("missing text file")
	}
}
func TestArchiveNeverOverwritesOrWritesIntoSource(t *testing.T) {
	_, root := localFixture(t)
	target := filepath.Join(t.TempDir(), "old.zip")
	if err := os.WriteFile(target, []byte("old archive"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := archiveDirectory(root, target); err == nil {
		t.Fatal("overwrote an existing target")
	}
	original, err := os.ReadFile(target)
	if err != nil || string(original) != "old archive" {
		t.Fatal(err)
	}
	inside := filepath.Join(root, "nested.zip")
	if _, err := archiveDirectory(root, inside); err == nil {
		t.Fatal("archived into input")
	}
	if _, err := os.Stat(inside); !os.IsNotExist(err) {
		t.Fatal("left incomplete output", err)
	}
}
func TestTextAndZipDoNotFollowOutsideLinks(t *testing.T) {
	core, root := localFixture(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("OS does not permit symlink creation")
	}
	if _, err := core.ReadText("link.txt"); err == nil {
		t.Fatal("followed an outside link")
	}
	target := filepath.Join(t.TempDir(), "export.zip")
	if _, err := archiveDirectory(root, target); err == nil {
		t.Fatal("archived a symbolic link")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("left incomplete output")
	}
}
