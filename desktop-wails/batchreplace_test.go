package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xcsave/modulehub/saveshare"
)

func TestBatchReplacesAllFilesInsideOneContainer(t *testing.T) {
	f := newRawUploadFixture(t)
	t.Setenv("XCSAVE_DATA_DIR", f.DataDir)
	t.Setenv("XCSAVE_MODULES_DIR", t.TempDir())
	d := NewDesktop()
	t.Cleanup(d.StopHostBridge)
	t.Cleanup(d.ShutdownExternalModules)
	d.ps5transfer.backupRootOverride = filepath.Join(f.DataDir, "ps5-backups")
	m, err := readRawWorkspaceManifest(f.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	image := m.Images[0]
	dir := filepath.Join(m.WorkspaceDir, image.Prefix, image.Leaf)
	sfoBefore, err := os.ReadFile(filepath.Join(dir, "sce_sys", "param.sfo"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "saves", "SARC0001"), []byte("second original slot"), 0600); err != nil {
		t.Fatal(err)
	}
	targets, err := d.SaveTargets(m.ID)
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	source := saveshare.Slot{TitleID: f.TitleID, Files: map[string][]byte{"saves/SARC0000": []byte("first shared slot"), "saves/SARC0001": []byte("second shared slot")}}
	key := d.shares.set(source).ID
	if _, err = d.ReplaceSaveBatch(m.ID, key, "", targets); err != nil {
		t.Fatal(err)
	}
	for name, want := range source.Files {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("container file not replaced", name, err)
		}
	}
	sfoAfter, _ := os.ReadFile(filepath.Join(dir, "sce_sys", "param.sfo"))
	if !bytes.Equal(sfoBefore, sfoAfter) {
		t.Fatal("share overwrote the target account metadata")
	}
}

func TestCollectionWorkspace(t *testing.T) {
	name := os.Getenv("XCSAVE_TEST_COLLECTION")
	if name == "" {
		t.Skip("optional local multi-slot example")
	}
	raw, e := os.ReadFile(name)
	if e != nil {
		t.Fatal(e)
	}
	s, e := saveshare.ReadZip(raw)
	if e != nil {
		t.Fatal(e)
	}
	m := RawWorkspaceManifest{WorkspaceDir: filepath.Join(t.TempDir(), "workspace")}
	for i, leaf := range s.Roots {
		im := RawWorkspaceImage{Index: i, Prefix: fmt.Sprintf("image-%03d", i), Leaf: leaf, TitleID: s.TitleID}
		m.Images = append(m.Images, im)
		dir := filepath.Join(m.WorkspaceDir, im.Prefix, leaf)
		if e = os.MkdirAll(filepath.Join(dir, "sce_sys"), 0700); e != nil {
			t.Fatal(e)
		}
		for n, v := range s.Files {
			if strings.HasPrefix(n, leaf+"/") {
				dst := filepath.Join(dir, strings.TrimPrefix(n, leaf+"/"))
				if e = os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(dst, append(bytes.Clone(v), 1), 0600); e != nil {
					t.Fatal(e)
				}
			}
		}
		if e = os.WriteFile(filepath.Join(dir, "sce_sys", "param.sfo"), testSFOFromZIP(t, raw, leaf), 0600); e != nil {
			t.Fatal(e)
		}
	}
	root, e := os.OpenRoot(m.WorkspaceDir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	targets, e := saveTargets(m, root)
	if e != nil || len(targets) != len(s.Files) {
		t.Fatal(e, len(targets))
	}
	whole, e := readLibraryCollection(m, root, s.TitleID)
	if e != nil || whole.Count() != s.Count() || len(whole.Files) != len(s.Files) {
		t.Fatal("from library", e)
	}
	single := s
	single.Files = map[string][]byte{}
	_, path, _ := strings.Cut(targets[0].Path, "/")
	single.Files[path] = s.Files[path]
	if _, e = applySaveBatch(m, single, targets[:1]); e != nil {
		t.Fatal("individual slot", e)
	}
	for i, tgt := range targets {
		b, err := root.ReadFile(tgt.Path)
		if err != nil || (saveshare.Digest(b) == tgt.Digest) != (i > 0) {
			t.Fatal("wrong single slot", i)
		}
	}
	if e = root.WriteFile(targets[0].Path, append(bytes.Clone(single.Files[path]), 1), 0600); e != nil {
		t.Fatal(e)
	}
	stale := append([]SaveTarget(nil), targets...)
	stale[len(stale)-1].Digest = "changed"
	if _, e = applySaveBatch(m, s, stale); e == nil {
		t.Fatal("accepted stale target")
	}
	backup, e := applySaveBatch(m, s, targets)
	if e != nil {
		t.Fatal(e)
	}
	for _, target := range targets {
		_, file, _ := strings.Cut(target.Path, "/")
		got, e := root.ReadFile(target.Path)
		if e != nil || !bytes.Equal(got, s.Files[file]) {
			t.Fatal("wrong mapping", target.Path)
		}
		orig, e := os.ReadFile(filepath.Join(backup, target.Path))
		if e != nil || saveshare.Digest(orig) != target.Digest {
			t.Fatal("missing backup")
		}
	}
	t.Logf("verified %d slots and their backups", len(s.Roots))
}
func testSFOFromZIP(t *testing.T, raw []byte, leaf string) []byte {
	zr, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	b, e := fs.ReadFile(zr, leaf+"/sce_sys/param.sfo")
	if e != nil {
		t.Fatal(e)
	}
	return b
}
