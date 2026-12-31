package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/gamemodule"
)

func TestReplacementRejectsWrapperChangeWithoutWriting(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "single"
		if batch {
			name = "batch"
		}
		t.Run(name, func(t *testing.T) {
			f := newRawUploadFixture(t)
			m, err := readRawWorkspaceManifest(f.WorkspaceDir)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(m.WorkspaceDir, "image-000", f.Leaf, "saves", "SARC0000")
			original := []byte("ASAV original wrapped payload")
			if err := os.WriteFile(file, original, 0600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(m.WorkspaceDir)
			if err != nil {
				t.Fatal(err)
			}
			targets, err := saveTargets(m, root)
			root.Close()
			if err != nil || len(targets) != 1 || targets[0].Encoding != "ASAV" {
				t.Fatal(targets, err)
			}
			sourceName := "SARC0012"
			if batch {
				sourceName = targets[0].File
			}
			source := saveshare.Slot{TitleID: f.TitleID, Files: map[string][]byte{sourceName: []byte("JSAV shared unwrapped payload")}}
			if batch {
				_, err = applySaveBatch(m, source, targets)
			} else {
				_, err = replaceSaveFile(m, targets[0].Path, targets[0].Digest, source, sourceName)
			}
			if err == nil || !strings.Contains(err.Error(), "需要 ASAV") || !strings.Contains(err.Error(), "来源是 JSAV") {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, original) {
				t.Fatal("target changed after rejection", err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(m.WorkspaceDir), "replacements")); !os.IsNotExist(err) {
				t.Fatal("rejected import created recovery files", err)
			}
		})
	}
}

func TestBatchWrapperFailureLeavesOtherMatchedFilesUntouched(t *testing.T) {
	f := newRawUploadFixture(t)
	m, err := readRawWorkspaceManifest(f.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(m.WorkspaceDir, "image-000", f.Leaf, "saves")
	for _, name := range []string{"SARC0000", "SARC0001"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("ASAV original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(m.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := saveTargets(m, root)
	root.Close()
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	_, err = applySaveBatch(m, saveshare.Slot{TitleID: f.TitleID, Files: map[string][]byte{
		"saves/SARC0000": []byte("ASAV compatible wrapper"),
		"saves/SARC0001": []byte("JSAV incompatible wrapper"),
	}}, targets)
	if err == nil {
		t.Fatal("accepted wrapper change")
	}
	for _, name := range []string{"SARC0000", "SARC0001"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != "ASAV original" {
			t.Fatal("partially replaced batch", name, err)
		}
	}
}

func TestWrapperGuardsPreserveSameEncodingAndUnknownGameFiles(t *testing.T) {
	for _, pair := range [][2]string{{"ASAV", "ASAV"}, {"JSAV", "JSAV"}, {"", "JSAV"}, {"", ""}} {
		if err := validateReplacementEncoding("sample", pair[0], pair[1]); err != nil {
			t.Fatal(pair, err)
		}
	}
	for _, pair := range [][2]string{{"ASAV", "JSAV"}, {"JSAV", "ASAV"}, {"ASAV", ""}, {"JSAV", ""}} {
		if err := validateReplacementEncoding("sample", pair[0], pair[1]); err == nil {
			t.Fatal(pair)
		}
	}
	var drafts saveDrafts
	s := drafts.set(saveshare.Slot{Files: map[string][]byte{"SARC0012": []byte("JSAV sample"), "other": []byte("abcd")}})
	if s.Encodings["SARC0012"] != "JSAV" || s.Encodings["other"] != "" {
		t.Fatal(s.Encodings)
	}
}

func TestUploadRejectsExistingWrapperMismatchBeforeEncryption(t *testing.T) {
	dir := t.TempDir()
	original, edited := filepath.Join(dir, "original.zip"), filepath.Join(dir, "edited.zip")
	member := "image-000/sdimg_sce_sdmemory/memory.dat"
	rawUploadWriteZip(t, original, map[string][]byte{member: []byte("ASAV original")})
	rawUploadWriteZip(t, edited, map[string][]byte{member: []byte("JSAV incorrectly renamed")})
	linkage := ps5UploadLinkage{PackPath: original, Images: []ps5UploadImageLink{{Index: 0, Prefix: "image-000", Leaf: "sdimg_sce_sdmemory"}}}
	if _, err := diffPS5UploadPacks(linkage, edited, gamemodule.Manifest{}); err == nil || !strings.Contains(err.Error(), "需要 ASAV") {
		t.Fatal(err)
	}
	rawUploadWriteZip(t, edited, map[string][]byte{member: []byte("ASAV module-rebuilt")})
	changed, err := diffPS5UploadPacks(linkage, edited, gamemodule.Manifest{})
	if err != nil || len(changed) != 1 {
		t.Fatal(changed, err)
	}
	for _, data := range [][]byte{nil, []byte("a"), []byte("abc"), []byte("JSAV"), []byte("ASAV12345")} {
		rawUploadWriteZip(t, edited, map[string][]byte{member: data})
		pack, err := readPS5UploadPack(edited)
		if err != nil || pack[0].Files["memory.dat"] != rawUploadSHA(data) {
			t.Fatal("prefix inspection changed digest", err)
		}
	}
}
