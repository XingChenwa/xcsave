package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"xcsave/modulehub/saveshare"
)

func vodkaTestZIP(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, data := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestVodkaVersionRejectsUnsafeAndIncomplete(t *testing.T) {
	base := map[string][]byte{"0": []byte("fake data"), "1": []byte("header"), "blobs": {2, 0, 0, 0}, "manifest": []byte("manifest")}
	for _, mode := range []string{"../manifest", "extra", "missing", "mixed root", "case duplicate"} {
		t.Run(mode, func(t *testing.T) {
			files := map[string][]byte{}
			for k, v := range base {
				files[k] = v
			}
			switch mode {
			case "../manifest":
				delete(files, "manifest")
				files[mode] = base["manifest"]
			case "extra":
				files["credentials.json"] = []byte("unrelated")
			case "missing":
				delete(files, "1")
			case "mixed root":
				delete(files, "0")
				files["v3/0"] = base["0"]
			case "case duplicate":
				files["Manifest"] = []byte("duplicate")
			}
			if _, err := vodkaVersionFiles(vodkaTestZIP(t, files)); err == nil {
				t.Fatal("unsafe version archive accepted")
			}
		})
	}
}

func TestVodkaPS5ImportIntoVersionAndLiveSlot(t *testing.T) {
	d, folder, _ := vodkaFixture(t)
	state, err := d.SelectVodkaFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	target := state.Saves[0]
	var versionDir string
	if err = filepath.WalkDir(folder, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() && e.Name() == "v3" {
			versionDir = p
			return fs.SkipDir
		}
		return nil
	}); err != nil || versionDir == "" {
		t.Fatal("fixture version missing", err)
	}
	files := map[string][]byte{}
	for _, name := range []string{"0", "1", "blobs", "manifest"} {
		files[name], err = os.ReadFile(filepath.Join(versionDir, name))
		if err != nil {
			t.Fatal(err)
		}
	}
	templateBytes := vodkaTestZIP(t, files)
	templatePath := filepath.Join(t.TempDir(), "v3.zip")
	if err = os.WriteFile(templatePath, templateBytes, 0600); err != nil {
		t.Fatal(err)
	}
	template, err := d.InspectVodkaTemplate(templatePath)
	if err != nil || template.Slot != target.Slot {
		t.Fatal(template, err)
	}
	plain, err := os.ReadFile(filepath.Join(folder, "edited.jsav"))
	if err != nil {
		t.Fatal(err)
	}
	ps5, err := os.ReadFile(filepath.Join(folder, "synthetic-ps5.asav"))
	if err != nil {
		t.Fatal(err)
	}
	source := d.shares.set(saveshare.Slot{Title: "Synthetic PS5", TitleID: "PPSA01547", Files: map[string][]byte{"SARC0001": ps5}})
	selection := VodkaImportSelection{SourceID: source.ID, File: "SARC0001", TemplateID: template.ID}
	selection.File = "sce_sys/param.sfo"
	if _, err = d.PrepareVodkaImport(selection); err == nil {
		t.Fatal("system metadata accepted")
	}
	selection.File = "SARC0001"
	id, err := d.PrepareVodkaImport(selection)
	if err != nil {
		t.Fatal(err)
	}
	if progress := d.VodkaOperationProgress(); progress.Kind != "import" || progress.Status != "done" || progress.Step != 5 || progress.Steps != 5 {
		t.Fatal("conversion progress did not finish", progress)
	}
	root, _ := d.pcStandaloneRoot()
	record, location, err := pcLoadRecord(root, id)
	if err != nil || record.Vodka.Folder != "" || record.Vodka.Slot != target.Slot || record.ImportedFrom == "" {
		t.Fatal("wrong imported origin", err)
	}
	copyPlain, err := os.ReadFile(filepath.Join(filepath.Dir(location), pcEditorFile(record)))
	if err != nil || !bytes.Equal(copyPlain, plain) {
		t.Fatal("story content changed", err)
	}
	for _, name := range []string{"keystone", "chives.json"} {
		if _, err = os.Stat(filepath.Join(filepath.Dir(location), "editor", "image-000", "pc-save", name)); !os.IsNotExist(err) {
			t.Fatal("PS5 system file copied")
		}
	}
	packed, version, err := d.vodkaVersionExport(id)
	if err != nil || version != 4 {
		t.Fatal("version export", version, err)
	}
	output, err := vodkaVersionFiles(packed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(files["manifest"], output["manifest"]) || !bytes.Equal(files["blobs"], output["blobs"]) || bytes.Equal(files["0"], output["0"]) {
		t.Fatal("companion files or source not preserved")
	}
	back, err := vodkaContainer("decode", output["0"], nil)
	if err != nil || !bytes.Equal(back, plain) {
		t.Fatal("export round trip", err)
	}
	unchanged, _ := os.ReadFile(templatePath)
	if !bytes.Equal(unchanged, templateBytes) {
		t.Fatal("template ZIP overwritten")
	}
	selection.TemplateID = ""
	// Community shares supply JSAV instead of ASAV; both enter the same
	// isolated copy and final confirmation flow.
	source = d.shares.set(saveshare.Slot{Title: "Synthetic community", TitleID: "PPSA01547", Files: map[string][]byte{"SARC0001": plain}})
	selection.SourceID = source.ID
	selection.Folder, selection.Provider, selection.Slot = folder, target.Provider, target.Slot
	liveID, err := d.PrepareVodkaImport(selection)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := d.PreviewVodkaSave(liveID)
	if err != nil || !plan.Changed || plan.Version != 3 {
		t.Fatal(plan, err)
	}
	// Preparing and previewing must not write a v4 folder.
	if _, err = os.Stat(filepath.Join(filepath.Dir(versionDir), "v4")); !os.IsNotExist(err) {
		t.Fatal("preview changed live slot")
	}
	if err = vodkaGameClosed(); err == nil {
		written, err := d.WriteVodkaSave(liveID)
		if err != nil || !written.Verified || written.Version != 4 || written.Backup == "" {
			t.Fatal(written, err)
		}
		if _, err = d.WriteVodkaSave(liveID); err == nil {
			t.Fatal("repeated import wrote twice")
		}
	}
	// A retained import is checked against its immutable converted seed.
	if err = os.WriteFile(filepath.Join(filepath.Dir(location), "vodka-import.asav"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = d.vodkaVersionExport(id); err == nil {
		t.Fatal("tampered import accepted")
	}
}

func TestVodkaUserProvidedZIPStructure(t *testing.T) {
	ps5, templateName := os.Getenv("XCSAVE_VODKA_PS5_ZIP"), os.Getenv("XCSAVE_VODKA_TEMPLATE_ZIP")
	if ps5 == "" || templateName == "" {
		t.Skip("optional read-only local archive check")
	}
	d, _ := pcFixture(t)
	source, err := d.InspectVodkaPS5Source(ps5)
	if err != nil || len(source.Files) != 1 {
		t.Fatal("PS5 source structure", err)
	}
	template, err := d.InspectVodkaTemplate(templateName)
	if err != nil || template.Slot != "SARC0015" || template.Version != 32 {
		t.Fatal("VODKA template structure", err)
	}
	id, err := d.PrepareVodkaImport(VodkaImportSelection{SourceID: source.ID, File: source.Files[0], TemplateID: template.ID})
	if err != nil {
		t.Fatal("native real archive conversion", err)
	}
	packed, version, err := d.vodkaVersionExport(id)
	if err != nil || version != 33 {
		t.Fatal("native real ZIP export", version, err)
	}
	if _, err = vodkaVersionFiles(packed); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(vodkaKeysPath()); !os.IsNotExist(err) {
		t.Fatal("native import unexpectedly required persisted keys")
	}
}
