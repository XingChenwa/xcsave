package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/pcsaves"
)

func pcShareZIP(t *testing.T) []byte {
	t.Helper()
	v := pcASAVSamples(t)
	packed, err := (saveshare.Slot{
		Title: "GTA VI", TitleID: "PPSA38500",
		Roots: []string{"first", "second"}, Progresses: []string{"First", "Second"},
		Files: map[string][]byte{
			"first/SARC0001":    v["original.jsav"],
			"second/memory.dat": v["shared.jsav"],
			"second/Player":     []byte("not a story"),
		},
	}).Pack()
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

func TestPCShareDownloadPreviewApplyRestore(t *testing.T) {
	d, dir := pcFixture(t)
	v := pcASAVSamples(t)
	live := pcSampleSlot(t, dir, v["manual.asav"])
	pcSeed(t, dir, pcOther, "leave alone")
	state := pcSelect(t, d, dir)
	original, err := pcsaves.Read(filepath.Join(dir, pcManual))
	if err != nil {
		t.Fatal(err)
	}

	zip := pcShareZIP(t)
	id := strings.Repeat("f", 48)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/saves/"+id+"/download" {
			w.Header().Set("Content-Type", "application/zip")
			w.Write(zip)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/experience") {
			w.Write([]byte("{}"))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	d.account.baseURL = server.URL
	d.account.token = strings.Repeat("t", 43)
	if _, err = d.DownloadSharedSave(id, strings.Repeat("0", 64)); err == nil {
		t.Fatal("digest mismatch accepted")
	}
	source, err := d.DownloadSharedSave(id, saveshare.Digest(zip))
	if err != nil || source.Slots != 2 {
		t.Fatal(err, source)
	}
	choice := PCShareSelection{Profile: state.Selected, SourceID: source.ID, Target: pcManual, Digest: original.Digest, File: "second/memory.dat"}
	plan, err := d.PreviewPCShare(choice)
	if err != nil || plan.Incoming.Name != pcManual || plan.Previous.Digest != original.Digest || !strings.Contains(plan.Source, choice.File) {
		t.Fatal(plan, err)
	}
	if err = original.Verify(filepath.Join(dir, pcManual)); err != nil {
		t.Fatal("preview modified live files", err)
	}
	if _, err = os.Stat(state.Folder); !os.IsNotExist(err) {
		t.Fatal("preview created a backup or module copy")
	}
	if err = d.ApplyPCSave(plan.Token); err != nil {
		t.Fatal(err)
	}
	if err = d.ApplyPCSave(plan.Token); err == nil {
		t.Fatal("repeated confirmation accepted")
	}
	actual, err := os.ReadFile(live)
	if err != nil || !bytes.Equal(actual, v["expected-manual.asav"]) {
		t.Fatal("wrong slot or content", err)
	}
	pcCheck(t, dir, pcOther, "leave alone")
	after, err := d.PCSaveLibrary(state.Selected, false)
	if err != nil || len(after.Records) != 1 || after.Records[0].Kind != "auto" || after.Records[0].Slot.Digest != original.Digest {
		t.Fatal(after.Records, err)
	}
	revert, err := d.pcPreview(state.Selected, after.Records[0].ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.ApplyPCSave(revert.Token); err != nil {
		t.Fatal(err)
	}
	if err = original.Verify(filepath.Join(dir, pcManual)); err != nil {
		t.Fatal(err)
	}
}

func TestPCSharedZIPModuleCopy(t *testing.T) {
	d, dir := pcFixture(t)
	pcFakeEditor(t)
	v := pcASAVSamples(t)
	live := pcSampleSlot(t, dir, v["manual.asav"])
	state := pcSelect(t, d, dir)
	zip := filepath.Join(t.TempDir(), "community.zip")
	if err := os.WriteFile(zip, pcShareZIP(t), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := d.InspectSaveSource(zip, false)
	if err != nil {
		t.Fatal(err)
	}
	selection := PCShareSelection{Profile: state.Selected, Target: pcManual, Digest: state.Slots[0].Digest, SourceID: source.ID, File: "second/memory.dat"}
	id, err := d.PreparePCShareModule(selection, pcGTA)
	if err != nil {
		t.Fatal(err)
	}
	d.CloseSaveSource(source.ID)
	m, err := d.pcWorkspace(id, pcGTA)
	if err != nil || !m.LocalOnly || m.Host != "pc" {
		t.Fatal(err)
	}
	leaf := filepath.Join(m.WorkspaceDir, "image-000", "pc-save")
	data, err := os.ReadFile(filepath.Join(leaf, "SARC0001"))
	if err != nil || !bytes.Equal(data, v["expected-manual.asav"]) {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(leaf, "Player")); !os.IsNotExist(err) {
		t.Fatal("non-story data present")
	}
	still, err := os.ReadFile(live)
	if err != nil || !bytes.Equal(still, v["manual.asav"]) {
		t.Fatal("module changed live save")
	}
	plan, err := d.pcPreview(state.Selected, id, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.ApplyPCSave(plan.Token); err != nil {
		t.Fatal(err)
	}
	now, err := os.ReadFile(live)
	if err != nil || !bytes.Equal(now, data) {
		t.Fatal(err)
	}
}

func TestPCShareGuards(t *testing.T) {
	d, dir := pcFixture(t)
	v := pcASAVSamples(t)
	pcSampleSlot(t, dir, v["manual.asav"])
	state := pcSelect(t, d, dir)
	original, err := pcsaves.Read(filepath.Join(dir, pcManual))
	if err != nil {
		t.Fatal(err)
	}
	choice := PCShareSelection{Profile: state.Selected, Target: pcManual, Digest: original.Digest, File: "SARC0012"}
	set := func(title, name string, data []byte) {
		choice.SourceID = d.shares.set(saveshare.Slot{TitleID: title, Files: map[string][]byte{name: data}}).ID
	}
	reject := func(c PCShareSelection) {
		t.Helper()
		if _, e := d.PreviewPCShare(c); e == nil {
			t.Fatal("unexpected preview", c.File)
		}
	}
	set("PPSA99999", choice.File, v["shared.jsav"])
	reject(choice)
	set("PPSA01547", "Player", v["shared.jsav"])
	reject(choice)
	set("PPSA01547", choice.File, []byte("JSAV"))
	reject(choice)
	set("PPSA01547", choice.File, v["original.jsav"])
	reject(choice)
	set("PPSA29660", choice.File, v["shared.jsav"])
	bad := choice
	bad.File = "../SARC0012"
	reject(bad)
	bad = choice
	bad.Digest = ""
	reject(bad)
	bad = choice
	bad.Target = pcOld
	reject(bad)
	bad = choice
	bad.Profile = pcStandaloneID
	reject(bad)
	plan, err := d.PreviewPCShare(choice)
	if err != nil {
		t.Fatal(err)
	}
	d.CloseSaveSource(choice.SourceID)
	if err = d.ApplyPCSave(plan.Token); err == nil {
		t.Fatal("accepted closed source")
	}
	set("PPSA29660", choice.File, v["shared.jsav"])
	plan, err = d.PreviewPCShare(choice)
	if err != nil {
		t.Fatal(err)
	}
	if err = original.Verify(filepath.Join(dir, pcManual)); err != nil {
		t.Fatal(err)
	}
	pcWrite(t, dir, pcManual, "1", "other progress")
	if err = d.ApplyPCSave(plan.Token); err == nil {
		t.Fatal("accepted changed target")
	}
	reject(choice)
	now, err := os.ReadFile(filepath.Join(dir, pcManual, "v1", "1"))
	if err != nil || string(now) != "other progress" {
		t.Fatal("target overwritten")
	}
	if _, err = os.Stat(state.Folder); !os.IsNotExist(err) {
		t.Fatal("created spurious records")
	}
}
