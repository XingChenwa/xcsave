package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xcsavebeta/pcsaves"
	"xcsavebeta/sfo"
)

const pcGTA = "gta6-standard-editor"
const pcManual = "SARC0001~0102030405060708"

func pcASAVSamples(t *testing.T) map[string][]byte {
	t.Helper()
	return rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
}

func pcSampleSlot(t *testing.T, dir string, data []byte) string {
	t.Helper()
	h := make([]byte, 296)
	binary.LittleEndian.PutUint32(h, 6)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(data)))
	copy(h[16:24], data[32:40])
	copy(h[28:36], data[24:32])
	copy(h[36:40], data[40:44])
	h[43] = 13
	var m bytes.Buffer
	for _, s := range []string{"SARC0001", "SARC0001", "Save Game Data", "Save Game Header"} {
		binary.Write(&m, binary.LittleEndian, uint32(len(s)))
		m.WriteString(s)
	}
	pcWrite(t, dir, pcManual, "1", string(h))
	pcWrite(t, dir, pcManual, "manifest", m.String())
	return pcWrite(t, dir, pcManual, "0", string(data))
}

func pcFakeEditor(t *testing.T) {
	t.Helper()
	writeTestExternalModule(t, os.Getenv("XCSAVE_MODULES_DIR"), pcGTA, `{
      "schemaVersion":1,"apiVersion":2,"id":"gta6-standard-editor","version":"1.1.0","name":"GTA VI",
      "platforms":["ps5"],"titleIds":["PPSA01547"],"ui":"editor","workspaceMode":"required","minHostVersion":"0.1.20",
      "entry":{"type":"external","command":"cmd","args":[],"url":"http://127.0.0.1:{port}/","openMode":"embedded"}
    }`, nil)
	if _, err := loadExternalModulePackage(filepath.Join(os.Getenv("XCSAVE_MODULES_DIR"), pcGTA)); err != nil {
		t.Fatal(err)
	}
}

func TestPCFindNestedProfilesAndFiles(t *testing.T) {
	d, _ := pcFixture(t)
	parent := filepath.Join(os.Getenv("APPDATA"), "app.skuza.vodka", "data", "账户", "saves")
	nested := filepath.Join(parent, "0001", "00fe12ab-0000-0000-0000-000000000000")
	v := pcASAVSamples(t)
	story := pcSampleSlot(t, nested, v["manual.asav"])
	other := filepath.Join(parent, "0002", "player")
	pcSeed(t, other, pcOther, "other")
	pcSeed(t, filepath.Join(parent, "_old"), pcOther, "old")
	pcSeed(t, filepath.Join(parent, "backups"), pcOld, "backup")
	if _, err := d.SelectPCSaveFolder(parent); err == nil {
		t.Fatal("accepted intermediate saves folder")
	}
	state, err := d.PCSaveLibrary("", false)
	if err != nil || len(state.Profiles) != 2 {
		t.Fatal(state, err)
	}
	found, err := d.SearchPCSaves(context.Background(), "%APPDATA%"+strings.TrimPrefix(parent, os.Getenv("APPDATA")), "path")
	if err != nil || len(found.Hits) != 2 || found.Partial {
		t.Fatal(found, err)
	}
	for _, input := range []string{story, filepath.Dir(story), filepath.Dir(filepath.Dir(story))} {
		found, err = d.SearchPCSaves(context.Background(), `"`+input+`"`, "path")
		if err != nil || len(found.Hits) != 1 || found.Hits[0].Slot != pcManual || !equalPS5Path(found.Hits[0].Path, nested) {
			t.Fatal(found, err)
		}
	}
	state, err = d.SelectPCSaveFolder(nested)
	if err != nil || len(state.Slots) != 1 || state.Slots[0].Format != "ASAV" {
		t.Fatal(state, err)
	}
	again, err := d.PCSaveLibrary("", false)
	if err != nil || again.Selected != state.Selected {
		t.Fatal("selection not persisted", err)
	}
	folder := t.TempDir()
	loose := filepath.Join(folder, "另存.ASAV")
	if err = os.WriteFile(loose, v["manual.asav"], 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(folder, "not.asav"), make([]byte, 500), 0600); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{folder, loose} {
		found, err = d.SearchPCSaves(context.Background(), input, "path")
		if err != nil || len(found.Hits) != 1 || !found.Hits[0].File || found.Hits[0].Slot != "SARC0001" {
			t.Fatal(found, err)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err = d.SearchPCSaves(ctx, folder, "path"); err == nil {
		t.Fatal("cancel ignored")
	}
	for _, bad := range []string{"", "../relative", filepath.Join(folder, "not.asav")} {
		if _, err = d.SearchPCSaves(context.Background(), bad, "path"); err == nil {
			t.Fatal("accepted invalid path", bad)
		}
	}
}

func TestPCEditorAdapter(t *testing.T) {
	d, dir := pcFixture(t)
	pcFakeEditor(t)
	v := pcASAVSamples(t)
	live := pcSampleSlot(t, dir, v["manual.asav"])
	state := pcSelect(t, d, dir)
	id, err := d.PreparePCModule(state.Selected, pcManual, pcGTA)
	if err != nil {
		t.Fatal(err)
	}
	tools := d.ExternalModules()
	if len(tools) != 1 || tools[0].PCEditorTitle != "PPSA01547" {
		t.Fatal(tools)
	}
	pkg, err := loadExternalModulePackage(filepath.Join(os.Getenv("XCSAVE_MODULES_DIR"), pcGTA))
	if err != nil {
		t.Fatal(err)
	}
	m, err := d.selectExternalWorkspace(pkg.Manifest, id)
	if err != nil || !m.LocalOnly || m.Host != "pc" || len(m.Images) != 1 || m.PackPath != "" {
		t.Fatal(m, err)
	}
	if _, err = d.ps5transfer.rawWorkspaceByID(id); err == nil {
		t.Fatal("PC record leaked into console workflow")
	}
	img := filepath.Join(m.WorkspaceDir, m.Images[0].Prefix, m.Images[0].Leaf)
	info, err := sfo.ReadFile(filepath.Join(img, "sce_sys", "param.sfo"))
	if err != nil || info.TitleID() != "PPSA01547" || len(info.Fields) != 3 {
		t.Fatal(err, info)
	}
	copyPath := filepath.Join(img, "SARC0001")
	raw, err := os.ReadFile(copyPath)
	if err != nil || !bytes.Equal(raw, v["manual.asav"]) {
		t.Fatal("ASAV must pass through unchanged", err)
	}
	if err = os.WriteFile(copyPath, v["source.asav"], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = d.pcPreview(state.Selected, id, ""); err == nil {
		t.Fatal("accepted a different slot")
	}
	if err = os.WriteFile(copyPath, v["expected-manual.asav"], 0600); err != nil {
		t.Fatal(err)
	}
	preview, err := d.pcPreview(state.Selected, id, "")
	if err != nil {
		t.Fatal(err)
	}
	if !equalPS5Path(preview.Source, copyPath) {
		t.Fatal("preview must show the edited file")
	}
	if err = os.WriteFile(copyPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = d.ApplyPCSave(preview.Token); err == nil {
		t.Fatal("a changed editor copy was accepted after preview")
	}
	if err = os.WriteFile(copyPath, v["expected-manual.asav"], 0600); err != nil {
		t.Fatal(err)
	}
	preview, err = d.pcPreview(state.Selected, id, "")
	if err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(live)
	if !bytes.Equal(original, raw) {
		t.Fatal("modified live save before confirmation")
	}
	if err = d.ApplyPCSave(preview.Token); err != nil {
		t.Fatal(err)
	}
	installed, _ := os.ReadFile(live)
	if !bytes.Equal(installed, v["expected-manual.asav"]) {
		t.Fatal("wrong installed ASAV")
	}
	header, _ := os.ReadFile(filepath.Join(filepath.Dir(live), "1"))
	if int(binary.LittleEndian.Uint32(header[4:])) != len(installed) || header[43] != 13 || !bytes.Equal(header[28:36], installed[24:32]) {
		t.Fatal("invalid companion")
	}
	next, err := d.PCSaveLibrary(state.Selected, false)
	if err != nil || len(next.Records) != 2 {
		t.Fatal(next, err)
	}
	for _, r := range next.Records {
		if r.Kind != "auto" {
			continue
		}
		prev, err := d.pcPreview(state.Selected, r.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if err = d.ApplyPCSave(prev.Token); err != nil {
			t.Fatal(err)
		}
	}
	restored, err := pcsaves.Read(filepath.Dir(filepath.Dir(live)))
	if err != nil || restored.Digest != state.Slots[0].Digest {
		t.Fatal("restored different content", err)
	}
	pcWrite(t, dir, pcManual, "1", "different")
	if _, err = d.pcPreview(state.Selected, id, ""); err == nil {
		t.Fatal("accepted stale editor copy")
	}
}

func TestPCMixedSearchAndCompanionGuards(t *testing.T) {
	d, _ := pcFixture(t)
	data := pcASAVSamples(t)
	root := t.TempDir()
	live := pcSampleSlot(t, root, data["manual.asav"])
	loose := filepath.Join(root, "另一份.asav")
	if err := os.WriteFile(loose, data["manual.asav"], 0600); err != nil {
		t.Fatal(err)
	}
	pcSeed(t, filepath.Join(root, "saves"), pcOther, "another")
	found, err := d.SearchPCSaves(context.Background(), root, "path")
	if err != nil || len(found.Hits) != 3 {
		t.Fatal("missed file next to a slot or nested profile", found, err)
	}
	state, err := d.SelectPCSaveFolder(root)
	if err != nil || len(state.Slots) != 1 || state.Slots[0].Name != pcManual {
		t.Fatal("redirected to unrelated nested saves", state.Slots, err)
	}
	for _, dir := range []string{root, filepath.Dir(live), state.Folder} {
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err = pcExportFolder(dir, state.Folder); err == nil {
			t.Fatal("allowed export into a managed folder")
		}
	}
	meta := filepath.Join(filepath.Dir(live), "manifest")
	m, err := os.ReadFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	m[len(m)-1] = 'X'
	if err = os.WriteFile(meta, m, 0600); err != nil {
		t.Fatal(err)
	}
	source, err := pcsaves.Read(filepath.Join(root, pcManual))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = source.WithStory(data["expected-manual.asav"]); err == nil {
		t.Fatal("accepted unknown manifest")
	}
	if err = os.Remove(meta); err != nil {
		t.Fatal(err)
	}
	canonicalLive, err := filepath.EvalSymlinks(live)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{live, filepath.Dir(live), filepath.Dir(filepath.Dir(live))} {
		found, err = d.SearchPCSaves(context.Background(), input, "path")
		if err != nil || len(found.Hits) != 1 || !found.Hits[0].File || !equalPS5Path(found.Hits[0].Path, canonicalLive) {
			t.Fatal("a lone v1/0 must only be editable as a file", found, err)
		}
	}
}

func TestPCStandaloneAutoASAV(t *testing.T) {
	d, _ := pcFixture(t)
	pcFakeEditor(t)
	data := pcASAVSamples(t)["auto.asav"]
	path := filepath.Join(t.TempDir(), "自动存档.asav")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	id, err := d.PreparePCASAV(path, pcGTA)
	if err != nil {
		t.Fatal(err)
	}
	w, err := d.pcWorkspace(id, pcGTA)
	if err != nil {
		t.Fatal(err)
	}
	copy, err := os.ReadFile(filepath.Join(w.WorkspaceDir, "image-000", "pc-save", "memory.dat"))
	if err != nil || !bytes.Equal(data, copy) {
		t.Fatal("standalone auto save was not preserved", err)
	}
}

func TestPCStandaloneASAV(t *testing.T) {
	d, _ := pcFixture(t)
	pcFakeEditor(t)
	file := filepath.Join(t.TempDir(), "test.asav")
	data := pcASAVSamples(t)["manual.asav"]
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	id, err := d.PreparePCASAV(file, pcGTA)
	if err != nil {
		t.Fatal(err)
	}
	state, err := d.PCSaveLibrary("", false)
	if err != nil || len(state.Standalone) != 1 || state.Standalone[0].ID != id || len(state.Profiles) > 0 {
		t.Fatal(state, err)
	}
	m, err := d.pcWorkspace(id, pcGTA)
	if err != nil || !m.LocalOnly || len(m.Images) != 1 {
		t.Fatal(m, err)
	}
	if _, err = d.pcWorkspace(id, "other"); err == nil {
		t.Fatal("wrong module")
	}
	if _, err = d.pcPreview(pcStandaloneID, id, ""); err == nil {
		t.Fatal("standalone has a write target")
	}
	out := filepath.Join(t.TempDir(), "out.asav")
	if err = pcSaveNewASAV(out, data); err != nil {
		t.Fatal(err)
	}
	if err = pcSaveNewASAV(file, []byte("changed")); err == nil {
		t.Fatal("overwrote original")
	}
	saved, _ := os.ReadFile(out)
	original, _ := os.ReadFile(file)
	if !bytes.Equal(data, saved) || !bytes.Equal(data, original) {
		t.Fatal("export differs")
	}
}
