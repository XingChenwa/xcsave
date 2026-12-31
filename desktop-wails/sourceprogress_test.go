package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"xcsave/modulehub/saveshare"
)

func TestRawSaveProgressUsesSelectedContainerMetadata(t *testing.T) {
	src := saveshare.Slot{Title: "Sample", TitleID: "PPSA99999", Progress: "Chapter 8", Files: map[string][]byte{"save.dat": []byte("sample payload")}}
	packed, err := src.Pack()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range zr.File {
		if f.Name != "sce_sys/param.sfo" {
			continue
		}
		input, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		meta, err := io.ReadAll(input)
		input.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "sce_sys"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sce_sys/param.sfo"), meta, 0600); err != nil {
			t.Fatal(err)
		}
	}
	slot := saveshare.Slot{Files: src.Files}
	inspectRawSaveProgress(filepath.Join(dir, "save.dat"), src.Files["save.dat"], &slot)
	if slot.Progress != "Chapter 8" || slot.TitleID != "PPSA99999" {
		t.Fatalf("lost selected source progress: %+v", slot)
	}
	nested := saveshare.Slot{}
	inspectRawSaveProgress(filepath.Join(dir, "saves", "SARC0000"), []byte("payload"), &nested)
	if nested.Progress != "Chapter 8" {
		t.Fatal("nested file lost container progress", nested.Progress)
	}
	var drafts saveDrafts
	preview := drafts.set(slot)
	if preview.FileProgress["save.dat"] != "Chapter 8" {
		t.Fatal(preview)
	}
	empty := saveshare.Slot{}
	inspectRawSaveProgress(filepath.Join(t.TempDir(), "save.dat"), []byte("payload"), &empty)
	if empty.Progress != "" {
		t.Fatal("invented progress without metadata")
	}
}

func TestSourceProgressStaysWithItsOwnSlot(t *testing.T) {
	var drafts saveDrafts
	got := drafts.set(saveshare.Slot{Roots: []string{"slot-b", "slot-a"}, Progress: "Combined summary", Progresses: []string{"Chapter 9", "Chapter 2"}, Files: map[string][]byte{"slot-a/save.dat": []byte("a"), "slot-b/save.dat": []byte("b")}})
	if got.FileProgress["slot-a/save.dat"] != "Chapter 2" || got.FileProgress["slot-b/save.dat"] != "Chapter 9" {
		t.Fatal(got.FileProgress)
	}
}

func TestUploadSaveNamesUseEncryptedContainer(t *testing.T) {
	names := uploadSaveNames(PS5UploadPreview{ChangedImages: []PS5UploadPreviewImage{{Name: "decrypted-leaf", RemotePath: "/save/Encrypted-Slot-01", ChangedSlots: []string{"memory.dat"}}}})
	if len(names) != 1 || names[0] != "Encrypted-Slot-01" {
		t.Fatal(names)
	}
	manager := &ps5TransferManager{uploadStatus: PS5UploadStatus{ChangedSaveNames: names}}
	copy := manager.currentUploadStatus()
	copy.ChangedSaveNames[0] = "other"
	if manager.currentUploadStatus().ChangedSaveNames[0] != "Encrypted-Slot-01" {
		t.Fatal("status aliases encrypted names")
	}
}
