package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"xcsave/modulehub/saveshare"
)

func TestReplaceFirstSave(t *testing.T) {
	d, f := historicalImport(t)
	m, e := d.PS5RawWorkspace(f.DownloadDir)
	if e != nil {
		t.Fatal(e)
	}
	list, e := d.SaveTargets(m.ID)
	if e != nil || len(list) == 0 {
		t.Fatal(list, e)
	}
	first := list[0]
	if first.File != "saves/SARC0000" {
		t.Fatal(first)
	}
	source := saveshare.Slot{Title: "Sample", TitleID: "PPSA99999", Files: map[string][]byte{"game": f.EditedData}}
	apply := func() (string, error) {
		key := d.shares.set(source).ID
		return d.ReplaceSaveFile(m.ID, first.Path, first.Digest, key, "game")
	}
	if _, e = apply(); e == nil {
		t.Fatal("accepted other game")
	}
	source.TitleID = f.TitleID
	copyPath, e := apply()
	if e != nil {
		t.Fatal(e)
	}
	if old, e := os.ReadFile(copyPath); e != nil || !bytes.Equal(old, f.OriginalData) {
		t.Fatal("lost rollback copy", e)
	}
	if changed, e := os.ReadFile(filepath.Join(m.WorkspaceDir, first.Path)); e != nil || !bytes.Equal(changed, f.EditedData) {
		t.Fatal("wrong replacement", e)
	}
	if _, e = apply(); e == nil {
		t.Fatal("stale preview")
	}
	if !bytes.Equal(rawUploadReadZip(t, f.PackPath)[first.Path], f.OriginalData) {
		t.Fatal("original modified")
	}
}
