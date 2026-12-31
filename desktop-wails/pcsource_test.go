package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/saveformat/gta"
)

func TestPCSourceCompleteZIPDirectoryAndShareRoundTrip(t *testing.T) {
	data, err := os.ReadFile("vodka-runtime/testdata/native-template.asav")
	if err != nil {
		t.Fatal(err)
	}
	header, err := vodkaGameHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	// Existing fixture's native version, including both mandatory companions.
	fields := []byte{8, 0, 0, 0, 'S', 'A', 'R', 'C', '0', '0', '0', '1', 8, 0, 0, 0, 'S', 'A', 'R', 'C', '0', '0', '0', '1', 14, 0, 0, 0}
	fields = append(fields, []byte("Save Game Data")...)
	fields = append(fields, 16, 0, 0, 0)
	fields = append(fields, []byte("Save Game Header")...)
	version := vodkaTestZIP(t, map[string][]byte{"0": data, "1": header, "blobs": {2, 0, 0, 0}, "manifest": fields})
	secondPlain, err := gta.DecodePCV2(data, "SARC0001")
	if err != nil {
		t.Fatal(err)
	}
	bundle := vodkaTestZIP(t, map[string][]byte{"one/v3.zip": version, "browser/cookies.sqlite": []byte("private"), "launcher-config.json": []byte("private")})
	source, recognised, err := readPCSourceZIP(bundle)
	if err != nil || !recognised || source.Platform != "pc" || len(source.Files) != 1 {
		t.Fatal(recognised, source, err)
	}
	// The public exchange retains multiple independent story slots, without
	// copying a native target's slot identity or companion metadata.
	source.Files["SARC0002"] = bytes.Clone(secondPlain)
	packed, err := source.Pack()
	if err != nil {
		t.Fatal(err)
	}
	shared, err := saveshare.ReadZip(packed)
	if err != nil {
		t.Fatal(err)
	}
	if err = validatePCSource(shared); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(shared.Files["SARC0001"], secondPlain) || !bytes.Equal(shared.Files["SARC0002"], secondPlain) {
		t.Fatal("story changed")
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "v3.zip"), version, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	fromDir, recognised, err := readPCSourceDir(r)
	if err != nil || !recognised || !bytes.Equal(fromDir.Files["SARC0001"], secondPlain) {
		t.Fatal(recognised, err)
	}
	if _, err = pcSourceASAV(append([]byte("ASAV"), bytes.Repeat([]byte{0}, 200)...)); err == nil {
		t.Fatal("invalid native source accepted")
	}
	bad := vodkaTestZIP(t, map[string][]byte{"../v3.zip": version})
	if _, _, err = readPCSourceZIP(bad); err == nil {
		t.Fatal("unsafe ZIP accepted")
	}
	duplicate := vodkaTestZIP(t, map[string][]byte{"player1/v3.zip": version, "player2/v3.zip": version})
	if _, _, err = readPCSourceZIP(duplicate); err == nil {
		t.Fatal("ambiguous players merged")
	}
}

func TestPCSourceReadsLatestBeforeBudgetAndExcludesNonStorySlots(t *testing.T) {
	data, err := os.ReadFile("vodka-runtime/testdata/native-template.asav")
	if err != nil {
		t.Fatal(err)
	}
	header, err := vodkaGameHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	manifest := func(slot string) []byte {
		var out bytes.Buffer
		for _, s := range []string{slot, slot, "Save Game Data", "Save Game Header"} {
			out.Write([]byte{byte(len(s)), 0, 0, 0})
			out.WriteString(s)
		}
		return out.Bytes()
	}
	files := map[string][]byte{"story/v2/0": data, "story/v2/1": header, "story/v2/blobs": {2, 0, 0, 0}, "story/v2/manifest": manifest("SARC0001"),
		"settings/v3/0": []byte("non-story"), "settings/v3/1": []byte("companion"), "settings/v3/blobs": {2, 0, 0, 0}, "settings/v3/manifest": manifest("PROFILE"),
		"story/v1.zip": []byte("old version is intentionally unreadable")}
	source, recognised, err := readPCSourceZIP(vodkaTestZIP(t, files))
	if err != nil || !recognised || len(source.Files) != 1 || source.Excluded != 1 {
		t.Fatal(recognised, source.Excluded, err)
	}
	packed, err := source.Pack()
	if err != nil {
		t.Fatal(err)
	}
	back, err := saveshare.ReadZip(packed)
	if err != nil || len(back.Files) != 1 || back.Excluded != 0 {
		t.Fatal(back, err)
	}
	var drafts saveDrafts
	if view := drafts.set(source); view.ExcludedSlots != 1 || view.Slots != 1 {
		t.Fatal(view)
	}
	selected := pcSourceLatestNames([]string{"slot/v2.zip", "slot/v10/0", "slot/v10/1", "slot/v10/blobs", "slot/v10/manifest", "other/v3.zip"})
	if selected["slot/v2.zip"] || !selected["slot/v10/0"] || !selected["other/v3.zip"] {
		t.Fatal(selected)
	}
	dir := t.TempDir()
	for name, b := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(full, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	fromDir, recognised, err := readPCSourceDir(r)
	if err != nil || !recognised || len(fromDir.Files) != 1 || fromDir.Excluded != 1 {
		t.Fatal(recognised, fromDir.Excluded, err)
	}
}

// Opt-in real package interoperability check. Only the selected game's save
// entries are read; unrelated browser/launcher data is not opened or copied.
func TestPCSourceUploadedCollection(t *testing.T) {
	name := os.Getenv("XCSAVE_PC_COLLECTION_ARCHIVE")
	if name == "" {
		t.Skip("opt-in user package")
	}
	z, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	files := map[string][]byte{}
	for _, entry := range z.File {
		if entry.FileInfo().IsDir() || !strings.Contains("/"+strings.ToLower(entry.Name), "/7952987a/saves/") {
			continue
		}
		if !pcSourceEntry(entry.Name) {
			continue
		}
		r, e := entry.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(io.LimitReader(r, saveshare.Limit+1))
		r.Close()
		if e != nil || uint64(len(b)) != entry.UncompressedSize64 {
			t.Fatal("game entry read failed", e)
		}
		files[entry.Name] = b
	}
	source, recognised, err := readPCSourceZIP(vodkaTestZIP(t, files))
	if err != nil || !recognised || len(source.Files) == 0 {
		t.Fatal("collection rejected", recognised, err)
	}
	if err = validatePCSource(source); err != nil {
		t.Fatal(err)
	}
	packed, err := source.Pack()
	if err != nil {
		t.Fatal(err)
	}
	back, err := saveshare.ReadZip(packed)
	if err != nil || back.Count() != source.Count() {
		t.Fatal("public package roundtrip", err)
	}
	t.Logf("validated story slots: %d; excluded non-story slots: %d", len(source.Files), source.Excluded)
}

func TestVodkaBatchMatchingRequiresEverySourceExactlyOnce(t *testing.T) {
	plain := pcASAVSamples(t)["shared.jsav"]
	source := saveshare.Slot{Platform: "pc", TitleID: "GTA6", Files: map[string][]byte{"SARC0001": plain, "SARC0002": plain}}
	saves := []VodkaSlot{{Slot: "SARC0001", Provider: "player", Version: 3, Supported: true}, {Slot: "SARC0002", Provider: "player", Version: 5, Supported: true}}
	plan, err := vodkaBatchSelections(source, "source", "folder", "player", []string{"SARC0001", "SARC0002"}, saves)
	if err != nil || len(plan) != 2 || plan[1].ExpectedVersion != 5 {
		t.Fatal(plan, err)
	}
	if _, err = vodkaBatchSelections(source, "source", "folder", "player", []string{"SARC0001", "SARC0002"}, saves[:1]); err == nil {
		t.Fatal("missing target silently skipped")
	}
	if _, err = vodkaBatchSelections(source, "source", "folder", "player", []string{"SARC0001", "SARC0001"}, saves); err == nil {
		t.Fatal("same target selected twice")
	}
	if _, err = vodkaBatchSelections(source, "source", "folder", "", []string{"SARC0001"}, append(saves, VodkaSlot{Slot: "SARC0001", Provider: "other", Supported: true})); err == nil {
		t.Fatal("ambiguous target silently selected")
	}
}
