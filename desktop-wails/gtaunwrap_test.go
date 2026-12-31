package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/saveformat/gta"
)

func TestInspectSaveSourceUnwrapsASAVStory(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	t.Cleanup(d.StopHostBridge)
	t.Cleanup(d.ShutdownExternalModules)

	v := rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
	source := filepath.Join(t.TempDir(), "slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(source, "memory.dat"), v["auto.asav"])
	inspected, err := d.InspectSaveSource(source, true)
	if err != nil {
		t.Fatal(err)
	}
	if inspected.Encodings["memory.dat"] != "JSAV" {
		t.Fatalf("encodings %#v", inspected.Encodings)
	}
	slot, err := d.shares.get(inspected.ID)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gta.Decode(v["auto.asav"], "memory.dat")
	if err != nil || !bytes.Equal(slot.Files["memory.dat"], plain) {
		t.Fatal("ASAV story was not unwrapped", err)
	}
}

func TestInspectSaveSourceUnwrapsMultiSlotASAV(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	t.Cleanup(d.StopHostBridge)
	t.Cleanup(d.ShutdownExternalModules)

	v := rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
	source := t.TempDir()
	writeLibraryFile(t, filepath.Join(source, "auto", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(source, "auto", "memory.dat"), v["auto.asav"])
	writeLibraryFile(t, filepath.Join(source, "manual", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(source, "manual", "saves", "SARC0001"), v["manual.asav"])
	inspected, err := d.InspectSaveSource(source, true)
	if err != nil {
		t.Fatal(err)
	}
	if inspected.Slots != 2 {
		t.Fatalf("slots %d", inspected.Slots)
	}
	slot, err := d.shares.get(inspected.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range slot.Files {
		if !gta.Supports("PPSA01547", name) {
			continue
		}
		if replacementEncoding(data) != "JSAV" {
			t.Fatalf("%s still wrapped: %s", name, replacementEncoding(data))
		}
	}
}

func TestReadLibraryCollectionUnwrapsASAV(t *testing.T) {
	v := rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
	workspace := t.TempDir()
	writeLibraryFile(t, filepath.Join(workspace, "image-000", "sdimg_sce_sdmemory", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(workspace, "image-000", "sdimg_sce_sdmemory", "memory.dat"), v["auto.asav"])
	writeLibraryFile(t, filepath.Join(workspace, "image-001", "sdimg_SAVEDATASARC0001", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(workspace, "image-001", "sdimg_SAVEDATASARC0001", "saves", "SARC0001"), v["manual.asav"])
	m := RawWorkspaceManifest{
		WorkspaceDir: workspace,
		Images: []RawWorkspaceImage{
			{Index: 0, Prefix: "image-000", Leaf: "sdimg_sce_sdmemory", TitleID: "PPSA01547"},
			{Index: 1, Prefix: "image-001", Leaf: "sdimg_SAVEDATASARC0001", TitleID: "PPSA01547"},
		},
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	got, err := readLibraryCollection(m, root, "PPSA01547")
	if err != nil {
		t.Fatal(err)
	}
	if got.Count() != 2 {
		t.Fatalf("slots %d", got.Count())
	}
	plain, err := gta.Decode(v["auto.asav"], "memory.dat")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for name, data := range got.Files {
		if filepath.Base(name) != "memory.dat" {
			continue
		}
		found = true
		if !bytes.Equal(data, plain) {
			t.Fatal("library collection kept ASAV")
		}
	}
	if !found {
		t.Fatal(got.Names())
	}
}

func TestRetargetDirectImportStoryRenamesManualSlot(t *testing.T) {
	v := rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SARC0000"), v["shared.jsav"], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := retargetDirectImportStory(dir, "PPSA01547", "sdimg_sce_sdmemory"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SARC0000")); !os.IsNotExist(err) {
		t.Fatal("manual story file was kept after autosave retarget")
	}
	if err := convertDirectImportImage(dir, "PPSA01547", map[string][]byte{"memory.dat": v["auto.asav"]}); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(dir, "memory.dat"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gta.Decode(out, "memory.dat")
	if err != nil || replacementEncoding(out) != "ASAV" || !bytes.Equal(plain, v["shared.jsav"]) {
		t.Fatal("retargeted story was not converted for the autosave slot", err, replacementEncoding(out))
	}
}

func TestConvertDirectImportImageUsesConsoleTemplate(t *testing.T) {
	v := rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "memory.dat"), v["shared.jsav"], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := convertDirectImportImage(dir, "PPSA01547", map[string][]byte{"memory.dat": v["auto.asav"]}); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(filepath.Join(dir, "memory.dat"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gta.Decode(out, "memory.dat")
	if err != nil || replacementEncoding(out) != "ASAV" || !bytes.Equal(plain, v["shared.jsav"]) || len(out) != 2*1024*1024 {
		t.Fatal("direct import did not restore console ASAV", err, replacementEncoding(out), len(out))
	}
}

func TestWorkspaceNeedsGTATemplates(t *testing.T) {
	dir := t.TempDir()
	writeLibraryFile(t, filepath.Join(dir, "image-000", "sdimg_slot", "memory.dat"), []byte("JSAVdata"))
	if !workspaceNeedsGTATemplates(RawWorkspaceManifest{
		WorkspaceDir: dir,
		Images:       []RawWorkspaceImage{{Prefix: "image-000", Leaf: "sdimg_slot", TitleID: "PPSA01547"}},
	}) {
		t.Fatal("JSAV story should request console templates")
	}
	writeLibraryFile(t, filepath.Join(dir, "image-000", "sdimg_slot", "memory.dat"), []byte("imported-slot"))
	if workspaceNeedsGTATemplates(RawWorkspaceManifest{
		WorkspaceDir: dir,
		Images:       []RawWorkspaceImage{{Prefix: "image-000", Leaf: "sdimg_slot", TitleID: "PPSA01547"}},
	}) {
		t.Fatal("plain fixture should skip templates")
	}
}

func TestPublicShareStillRejectsASAV(t *testing.T) {
	dir := t.TempDir()
	writeLibraryFile(t, filepath.Join(dir, "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(dir, "memory.dat"), []byte("ASAVwrapped"))
	if _, err := saveshare.ReadDir(os.DirFS(dir)); err == nil {
		t.Fatal("public read accepted ASAV")
	}
}
