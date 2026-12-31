package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildEncryptedImageArchive(t *testing.T) {
	sourceDir := t.TempDir()
	firstPath := filepath.Join(sourceDir, "first.bin")
	secondPath := filepath.Join(sourceDir, "second.bin")
	firstContent := []byte("sdimg first payload")
	secondContent := []byte("sdimg second payload")
	if err := os.WriteFile(firstPath, firstContent, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondPath, secondContent, 0o600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "encrypted-save.zip")
	size, err := buildEncryptedImageArchive(archivePath, []garlicJobFile{
		{Name: "sdimg_SAVEDATAPlayer", Path: firstPath},
		{Name: "sdimg_batch001_SAVEDATASARC0000", Path: secondPath},
	})
	if err != nil {
		t.Fatal(err)
	}
	if size <= 0 {
		t.Fatalf("archive size = %d", size)
	}
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	contents := make(map[string][]byte)
	for _, entry := range reader.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			t.Fatal(err)
		}
		contents[entry.Name] = content
	}
	if string(contents["sdimg_SAVEDATAPlayer"]) != string(firstContent) ||
		string(contents["sdimg_batch001_SAVEDATASARC0000"]) != string(secondContent) ||
		len(contents) != 2 {
		t.Fatalf("archive members = %#v", contents)
	}
}

func TestBuildEncryptedImageArchiveRejectsDuplicateAndUnsafeNames(t *testing.T) {
	source := filepath.Join(t.TempDir(), "image.bin")
	if err := os.WriteFile(source, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "encrypted-save.zip")
	if _, err := buildEncryptedImageArchive(output, []garlicJobFile{
		{Name: "sdimg_test", Path: source},
		{Name: "sdimg_test", Path: source},
	}); err == nil {
		t.Fatal("duplicate archive names were accepted")
	}
	if _, err := buildEncryptedImageArchive(output, []garlicJobFile{
		{Name: "../sdimg_test", Path: source},
	}); err == nil {
		t.Fatal("unsafe archive name was accepted")
	}
}
