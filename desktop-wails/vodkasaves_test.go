package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vodkaFixture(t *testing.T) (*Desktop, string, string) {
	t.Helper()
	d, _ := pcFixture(t)
	folder := t.TempDir()
	data, err := os.ReadFile(filepath.Join("vodka-runtime", "testdata", "native-template.asav"))
	if err != nil {
		t.Fatal(err)
	}
	header, err := vodkaGameHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	slot := "SARC0001"
	h := fnv.New64a()
	h.Write([]byte(slot))
	version := filepath.Join(folder, "7952987A", "saves", "0009000000000001", "00000000-0000-0000-0000-00007952987a", fmt.Sprintf("%s~%016x", slot, h.Sum64()), "v3")
	if err = os.MkdirAll(version, 0700); err != nil {
		t.Fatal(err)
	}
	var manifest bytes.Buffer
	for _, value := range []string{slot, slot, "Save Game Data", "Save Game Header"} {
		binary.Write(&manifest, binary.LittleEndian, uint32(len(value)))
		manifest.WriteString(value)
	}
	for name, content := range map[string][]byte{"0": data, "1": header, "blobs": {2, 0, 0, 0}, "manifest": manifest.Bytes()} {
		if err = os.WriteFile(filepath.Join(version, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	samples := pcASAVSamples(t)
	for name, content := range map[string][]byte{"edited.jsav": samples["shared.jsav"], "synthetic-ps5.asav": samples["expected-manual.asav"], "synthetic-keys.json": []byte(`{"invalid_test_only":true}`)} {
		if err = os.WriteFile(filepath.Join(folder, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const mod = "gta6-story-editor"
	writeTestExternalModule(t, os.Getenv("XCSAVE_MODULES_DIR"), mod, `{
   "schemaVersion":1,"apiVersion":2,"id":"gta6-story-editor","version":"1.0.13","name":"Save Garage",
   "platforms":["ps5"],"titleIds":["PPSA01547"],"ui":"web","workspaceMode":"required","minHostVersion":"1.0.47",
   "entry":{"type":"external","command":"cmd","args":[],"url":"http://127.0.0.1:{port}/","openMode":"embedded"}
 }`, nil)
	return d, folder, mod
}

func TestVodkaUpstreamClientRoundTrip(t *testing.T) {
	d, folder, mod := vodkaFixture(t)
	before, err := d.SelectVodkaFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Saves) != 1 || before.KeysReady {
		t.Fatalf("unexpected library %#v", before)
	}
	slot := before.Saves[0]
	var original vodkaRead
	if err = vodkaCall(folder, "", map[string]any{"action": "read", "provider": slot.Provider, "slot": slot.Slot}, &original); err != nil {
		t.Fatal(err)
	}
	id, err := d.PrepareVodkaSave(folder, slot.Provider, slot.Slot, mod)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := d.PreviewVodkaSave(id)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Changed {
		t.Fatal("an unchanged native container must remain byte-identical")
	}
	manifest, err := d.moduleWorkspace(id)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := os.ReadFile(filepath.Join(folder, "edited.jsav"))
	if err != nil {
		t.Fatal(err)
	}
	editPath := filepath.Join(manifest.WorkspaceDir, "image-000", "pc-save", slot.Slot)
	if err = os.WriteFile(editPath, edited, 0600); err != nil {
		t.Fatal(err)
	}
	plan, err = d.PreviewVodkaSave(id)
	if err != nil || !plan.Changed {
		t.Fatal(plan, err)
	}
	if err = vodkaGameClosed(); err != nil {
		t.Skip("write needs a supported host with the game closed:", err)
	}
	result, err := d.WriteVodkaSave(id)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Verified || result.Version != slot.Version+1 || result.Backup == "" {
		t.Fatal(result)
	}
	foundBackup := false
	if err = filepath.WalkDir(result.Backup, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Name() == "0" {
			data, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			foundBackup = foundBackup || bytes.Equal(data, original.Data)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !foundBackup {
		t.Fatal("upstream backup did not preserve the original container")
	}
	after, err := d.VodkaSaveLibrary()
	if err != nil || len(after.Saves) != 1 || after.Saves[0].Version != result.Version {
		t.Fatal(after, err)
	}
	if _, err = d.WriteVodkaSave(id); err == nil {
		t.Fatal("a stale/double write must be blocked")
	}
	if err = vodkaCall(folder, "", map[string]any{"action": "read", "provider": "../../", "slot": slot.Slot}, &original); err == nil {
		t.Fatal("provider traversal accepted")
	}
	if _, err = os.Stat(vodkaKeysPath()); !os.IsNotExist(err) {
		t.Fatal("native conversion should not create a key file")
	}

}

func TestVodkaFolderSelectionAndBadKeys(t *testing.T) {
	d, folder, _ := vodkaFixture(t)
	if _, err := d.SelectVodkaKeys(filepath.Join(folder, "synthetic-keys.json")); err == nil {
		t.Fatal("production must preserve upstream's real-key identity check")
	}
	nested := filepath.Join(folder, "7952987A", "saves")
	got, err := vodkaFolder(nested)
	canonicalFolder, canonErr := filepath.EvalSymlinks(folder)
	if err != nil || canonErr != nil || filepath.Clean(got) != filepath.Clean(canonicalFolder) {
		t.Fatal(got, err)
	}
	if _, err = vodkaFolder("relative"); err == nil {
		t.Fatal("relative folder accepted")
	}
	bad := filepath.Join(folder, "bad.json")
	os.WriteFile(bad, []byte(`{"not":"a key file"}`), 0600)
	if _, err = d.SelectVodkaKeys(bad); err == nil || strings.Contains(err.Error(), `"not"`) {
		t.Fatal("bad key contents must not leak", err)
	}
	if _, err = os.Stat(vodkaKeysPath()); !os.IsNotExist(err) {
		t.Fatal("bad keys were persisted")
	}
}
