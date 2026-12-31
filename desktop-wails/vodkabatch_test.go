package main

import (
	"os"
	"path/filepath"
	"testing"

	"xcsave/modulehub/saveshare"
)

func TestVodkaPCCollectionPreflightsAllRecordsAndWritesVerifiedVersion(t *testing.T) {
	d, folder, _ := vodkaFixture(t)
	state, err := d.SelectVodkaFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	target := state.Saves[0]
	plain, err := os.ReadFile(filepath.Join(folder, "edited.jsav"))
	if err != nil {
		t.Fatal(err)
	}
	source := d.shares.set(saveshare.Slot{Platform: "pc", TitleID: "GTA6", Title: "GTA VI", Files: map[string][]byte{"SARC0001": plain}})
	ids, err := d.PrepareVodkaImports(source.ID, folder, target.Provider, []string{"SARC0001"})
	if err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	if p := d.VodkaOperationProgress(); p.Kind != "import-batch" || p.Status != "done" {
		t.Fatal(p)
	}
	other, err := d.PrepareVodkaImports(source.ID, folder, target.Provider, []string{"SARC0001"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.PreviewVodkaSaves([]string{ids[0], other[0]}); err == nil {
		t.Fatal("duplicate target preview accepted")
	}
	if err = vodkaGameClosed(); err != nil {
		t.Skip("write requires supported host with game closed", err)
	}
	if _, err = d.WriteVodkaSaves([]string{ids[0], other[0]}); err == nil {
		t.Fatal("duplicate batch wrote before complete preflight")
	}
	var current vodkaRead
	if err = vodkaCall(folder, "", map[string]any{"action": "read", "provider": target.Provider, "slot": target.Slot}, &current); err != nil || current.Version != 3 {
		t.Fatal("preflight modified live slot", current.Version, err)
	}
	preview, err := d.PreviewVodkaSaves(ids)
	if err != nil || len(preview) != 1 || !preview[0].Changed {
		t.Fatal(preview, err)
	}
	written, err := d.WriteVodkaSaves(ids)
	if err != nil || written.Failed != "" || written.Total != 1 || len(written.Completed) != 1 || len(written.Pending) != 0 {
		t.Fatal(written, err)
	}
	if !written.Completed[0].Verified || written.Completed[0].Version != 4 || written.Completed[0].Backup == "" {
		t.Fatal(written)
	}
	if _, err = d.WriteVodkaSaves(ids); err == nil {
		t.Fatal("stale record was written twice")
	}
}
