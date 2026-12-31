package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"xcsavebeta/sfo"
)

func TestAdoptSaveSourceRetargetsRegionAndAccount(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	t.Cleanup(d.StopHostBridge)
	t.Cleanup(d.ShutdownExternalModules)
	d.ps5transfer.backupRootOverride = filepath.Join(t.TempDir(), "ps5-backups")

	source := filepath.Join(t.TempDir(), "slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), librarySFO("PPSA38500"))
	writeLibraryFile(t, filepath.Join(source, "memory.dat"), []byte("JSAVdata"))
	inspected, err := d.InspectSaveSource(source, true)
	if err != nil || inspected.TitleID != "PPSA38500" {
		t.Fatal(inspected, err)
	}
	if _, err = d.AdoptSaveSource(inspected.ID, "CUSA00001", "1122334455667788"); err == nil {
		t.Fatal("accepted a different game")
	}
	backup, err := d.AdoptSaveSource(inspected.ID, "PPSA01547", "1122334455667788")
	if err != nil {
		t.Fatal(err)
	}
	if !backup.LocalOnly || !backup.HasWorkspace || backup.TitleID != "PPSA01547" {
		t.Fatalf("adopted backup %#v", backup)
	}
	manifest, err := d.PS5RawWorkspace(backup.DownloadDir)
	if err != nil || manifest.TargetAccount != "1122334455667788" || len(manifest.Images) != 1 || manifest.Images[0].TitleID != "PPSA01547" {
		t.Fatal(manifest, err)
	}
	parsed, err := sfo.ReadFile(filepath.Join(manifest.WorkspaceDir, manifest.Images[0].Prefix, manifest.Images[0].Leaf, "sce_sys", "param.sfo"))
	if err != nil || parsed.TitleID() != "PPSA01547" || binary.LittleEndian.Uint64(parsed.Bytes("ACCOUNT_ID")) != 0x1122334455667788 {
		t.Fatal(parsed.TitleID(), parsed.AccountID(), err)
	}
	if _, err = d.SetPS5ReplacementAccount(manifest.ID, "8877665544332211"); err != nil {
		t.Fatal(err)
	}
	identity, err := d.PS5ReplacementIdentity(manifest.ID)
	if err != nil || identity.Account != "8877665544332211" {
		t.Fatal(identity, err)
	}
}

func TestAdoptSaveSourceAllowsEmptyAccount(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	t.Cleanup(d.StopHostBridge)
	t.Cleanup(d.ShutdownExternalModules)
	d.ps5transfer.backupRootOverride = filepath.Join(t.TempDir(), "ps5-backups")

	source := filepath.Join(t.TempDir(), "slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(source, "memory.dat"), []byte("JSAVdata"))
	inspected, err := d.InspectSaveSource(source, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.AdoptSaveSource(inspected.ID, "PPSA01547", "not-an-account"); err == nil {
		t.Fatal("accepted an invalid account")
	}
	backup, err := d.AdoptSaveSource(inspected.ID, "PPSA01547", "")
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := d.PS5RawWorkspace(backup.DownloadDir)
	if err != nil || manifest.TargetAccount != "" || manifest.Images[0].TitleID != "PPSA01547" {
		t.Fatal(manifest, err)
	}
}

func TestReplaceSameGameRegionalTitle(t *testing.T) {
	d, f := historicalImport(t)
	m, err := d.PS5RawWorkspace(f.DownloadDir)
	if err != nil {
		t.Fatal(err)
	}
	list, err := d.SaveTargets(m.ID)
	if err != nil || len(list) == 0 {
		t.Fatal(list, err)
	}
	first := list[0]
	source := filepath.Join(t.TempDir(), "slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), librarySFO("PPSA38500"))
	writeLibraryFile(t, filepath.Join(source, first.File), f.EditedData)
	inspected, err := d.InspectSaveSource(source, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.ReplaceSaveFile(m.ID, first.Path, first.Digest, inspected.ID, first.File); err != nil {
		t.Fatal(err)
	}
	if changed, e := os.ReadFile(filepath.Join(m.WorkspaceDir, first.Path)); e != nil || string(changed) != string(f.EditedData) {
		t.Fatal("regional replacement failed", e)
	}
}
