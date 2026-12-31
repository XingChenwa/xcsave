package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func librarySFO(id string) []byte {
	return buildTestParamSFO(map[string][]byte{"TITLE_ID": []byte(id + "\x00"), "TITLE": []byte("星海探险\x00")})
}
func writeLibraryFile(t *testing.T, name string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDecryptedLibraryShowsSFOProgress(t *testing.T) {
	m := testTransferManager(t, t.TempDir())
	m.moduleManifest = nil
	source := filepath.Join(t.TempDir(), "slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), buildTestParamSFO(map[string][]byte{
		"TITLE_ID": []byte("PPSA01547\x00"),
		"TITLE":    []byte("GTA VI\x00"),
		"SUBTITLE": []byte("(自动保存) 路的尽头\x00"),
	}))
	writeLibraryFile(t, filepath.Join(source, "memory.dat"), []byte("JSAVdata"))
	backup, err := m.importLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup.Slots) != 1 || backup.Slots[0].Progress != "(自动保存) 路的尽头" {
		t.Fatalf("progress slots %#v", backup.Slots)
	}
}

func TestDecryptedLibraryShowsStoryPercent(t *testing.T) {
	m := testTransferManager(t, t.TempDir())
	m.moduleManifest = nil
	source := filepath.Join(t.TempDir(), "slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), buildTestParamSFO(map[string][]byte{
		"TITLE_ID": []byte("PPSA01547\x00"),
		"TITLE":    []byte("GTA VI\x00"),
		"SUBTITLE": []byte("芝麻开门\x00"),
	}))
	writeLibraryFile(t, filepath.Join(source, "SARC0012"), testLibraryStorySave(56.43))
	backup, err := m.importLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup.Slots) != 1 || backup.Slots[0].Progress != "芝麻开门 (56%)" {
		t.Fatalf("progress slots %#v", backup.Slots)
	}
}

func TestLibraryOfflineImports(t *testing.T) {
	m := testTransferManager(t, t.TempDir())
	m.moduleManifest = nil
	m.garlic = nil // No account, console, service or installed editor.
	d := &Desktop{ps5transfer: m}
	source := filepath.Join(t.TempDir(), "自定义槽")
	files := map[string][]byte{
		"sce_sys/param.sfo": librarySFO("PPSA09999"), "sce_sys/icon0.png": {0, 1, 2},
		"自定义/slot.example": {9, 4}, "data.dat": {0xff, 12}, "empty": {},
	}
	for n, b := range files {
		writeLibraryFile(t, filepath.Join(source, n), b)
	}
	check := func(b PS5Backup, count int) {
		t.Helper()
		if !b.HasWorkspace || !b.HasImported || !b.LocalOnly || b.Images != count || b.HasRawBackup || b.TitleID != "PPSA09999" {
			t.Fatalf("offline backup %#v", b)
		}
		w, err := readRawWorkspaceManifest(b.WorkspacePath)
		if err != nil || len(w.Images) != count || !w.LocalOnly {
			t.Fatal(err, w)
		}
		for _, img := range w.Images {
			for n, want := range files {
				got, e := os.ReadFile(filepath.Join(b.WorkspacePath, img.Prefix, img.Leaf, n))
				if e != nil || !bytes.Equal(got, want) {
					t.Fatalf("lost %s: %v", n, e)
				}
			}
		}
		if _, err := loadPS5UploadLinkage(b.WorkspacePath, m.dataDir); err == nil || !strings.Contains(err.Error(), "没有关联主机") {
			t.Fatalf("unexpected return linkage: %v", err)
		}
	}
	b, err := d.ImportPS5Local(source)
	if err != nil {
		t.Fatal(err)
	}
	check(b, 1)
	r := readScopedRecord(t, b.ID)
	if imgs := rawImageInputs(r); len(imgs) != 1 || imgs[0].Leaf != filepath.Base(source) {
		t.Fatal("missing import layout")
	}
	w, e := d.PS5RawWorkspace(b.WorkspacePath)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = m.rawWorkspaceByID(w.ID); e != nil {
		t.Fatal(e)
	}
	history, e := recordVersion(w, "测试", true, nil)
	if e != nil || len(history) == 0 {
		t.Fatal(e)
	}
	restored, e := restoreCopy(w, history[0])
	if e != nil {
		t.Fatal(e)
	}
	restoredRow, ok := loadPS5Backup(restored, b.BackupRoot, nil)
	if !ok {
		t.Fatal("restored copy missing")
	}
	check(restoredRow, 1)
	archive := filepath.Join(t.TempDir(), "collection.zip")
	members := map[string][]byte{}
	for n, v := range files {
		members["slots/a/"+n] = v
		members["slots/b/"+n] = v
	}
	rawUploadWriteZip(t, archive, members)
	b2, err := d.ImportPS5Local(archive)
	if err != nil {
		t.Fatal(err)
	}
	check(b2, 2)
	check(b, 1)
	if rows, e := m.listBackups(); e != nil || len(rows) != 3 {
		t.Fatal(e, len(rows))
	}
}

func TestLibraryDecryptRawAndRejectInvalidSource(t *testing.T) {
	m := testTransferManager(t, t.TempDir())
	m.moduleManifest = nil
	dir := t.TempDir()
	writeLibraryFile(t, filepath.Join(dir, "sdimg_alpha"), []byte("alpha"))
	writeLibraryFile(t, filepath.Join(dir, "sdimg_beta"), []byte("beta"))
	original, err := m.importLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !original.LocalOnly || !original.HasRawBackup || original.HasImported || len(original.DecryptImages) != 2 {
		t.Fatal(original)
	}
	selected := original.DecryptImages[1]
	count := 0
	m.decryptJob = func(ctx context.Context, files []garlicJobFile, out string, _ func(garlicFileJobProgress)) error {
		count++
		got := rawUploadReadZip(t, files[0].Path)
		if len(got) != 1 || string(got["sdimg_beta"]) != "beta" {
			t.Fatal("wrong selection", got)
		}
		rawUploadWriteZip(t, out, map[string][]byte{"sdimg_beta/sce_sys/param.sfo": librarySFO("PPSA01234"), "sdimg_beta/sub/unusual.dat": []byte("opaque")})
		return nil
	}
	run := func(id, key string) (PS5Backup, error) {
		return m.decryptBackup(context.Background(), id, decryptSlot, selected.TitleID, key)
	}
	if _, err := run(dir, selected.ID); err == nil {
		t.Fatal("unknown backup allowed")
	}
	if _, err := run(original.ID, "../file"); err == nil {
		t.Fatal("unknown slot allowed")
	}
	if count != 0 {
		t.Fatal("invalid request sent")
	}
	b, e := run(original.ID, selected.ID)
	if e != nil {
		t.Fatal(e)
	}
	if !b.HasWorkspace || b.TitleID != "PPSA01234" || !b.LocalOnly || b.DecryptSlot != "sdimg_beta" || len(b.DecryptImages) != 2 || !b.DecryptImages[1].Selected || b.ID == original.ID {
		t.Fatal(b)
	}
	data, e := os.ReadFile(filepath.Join(b.WorkspacePath, "image-000", "sdimg_beta", "sub", "unusual.dat"))
	if e != nil || string(data) != "opaque" {
		t.Fatal(e)
	}
	writeLibraryFile(t, filepath.Join(original.DownloadDir, selected.ID), []byte("evil"))
	if _, err := run(original.ID, selected.ID); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatal("tamper accepted", err)
	}
	if count != 1 {
		t.Fatal("corrupt image sent")
	}
	rows, e := m.listBackups()
	if e != nil || len(rows) != 2 {
		t.Fatal("incomplete library entry", e, len(rows))
	}
}

func TestLibraryPreservesExistingReturnLink(t *testing.T) {
	f := newRawUploadFixture(t)
	m := testTransferManager(t, f.DataDir)
	before, err := os.ReadFile(filepath.Join(f.DownloadDir, "download.json"))
	if err != nil {
		t.Fatal(err)
	}
	m.decryptJob = func(ctx context.Context, files []garlicJobFile, out string, _ func(garlicFileJobProgress)) error {
		rawUploadWriteZip(t, out, map[string][]byte{f.Leaf + "/sce_sys/param.sfo": librarySFO(f.TitleID), f.Leaf + "/data": {1, 2}})
		return nil
	}
	b, e := m.decryptBackup(context.Background(), f.DownloadDir, decryptGame, f.TitleID, "")
	if e != nil {
		t.Fatal(e)
	}
	if b.ID == f.DownloadDir || b.LocalOnly || !b.HasWorkspace {
		t.Fatal(b)
	}
	link, e := loadPS5UploadLinkage(b.WorkspacePath, m.dataDir)
	if e != nil || link.Account != f.Account || link.MetadataPath != filepath.Join(b.ID, "metadata.db") {
		t.Fatalf("lost return link: %v", e)
	}
	now, e := os.ReadFile(filepath.Join(f.DownloadDir, "download.json"))
	if e != nil || !bytes.Equal(now, before) {
		t.Fatal("modified original")
	}
	imported, e := m.importLocal(filepath.Join(f.DownloadDir, "download.json"))
	if e != nil || !imported.LocalOnly || !imported.HasRawBackup || imported.HostID != "" || fileExists(filepath.Join(imported.ID, "metadata.db")) {
		t.Fatal("unbound import", imported, e)
	}
	r := readScopedRecord(t, imported.ID)
	if len(r.Registries) > 0 || len(r.FinalHeaders) > 0 || r.Files[0].Header != "" {
		t.Fatal("copied private linkage into import")
	}
}
func TestLibraryImportFailuresAndCancel(t *testing.T) {
	m := testTransferManager(t, t.TempDir())
	root := t.TempDir()
	zip := filepath.Join(root, "bad.zip")
	for _, files := range []map[string][]byte{
		{"../escape": {1}, "sce_sys/param.sfo": librarySFO("PPSA00000")},
		{"x/slot": {1}}, {"slot/sce_sys/param.sfo": {1}}, {"sdimg_empty": {}},
		{"folder/sce_sys/param.sfo": librarySFO("PPSA00000"), "secret.txt": {9}},
	} {
		rawUploadWriteZip(t, zip, files)
		if _, err := m.importLocal(zip); err == nil {
			t.Fatal("unsafe or incomplete import accepted")
		}
	}
	source := filepath.Join(root, "sdimg_a")
	writeLibraryFile(t, source, []byte("encrypted"))
	raw, e := m.importLocal(source)
	if e != nil {
		t.Fatal(e)
	}
	m.decryptJob = func(context.Context, []garlicJobFile, string, func(garlicFileJobProgress)) error {
		return context.Canceled
	}
	if _, err := m.decryptBackup(context.Background(), raw.ID, decryptAll, "", ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if rows, e := m.listBackups(); e != nil || len(rows) != 1 || rows[0].ID != raw.ID {
		t.Fatal(e, len(rows))
	}
	rawUploadWriteZip(t, zip, map[string][]byte{"PPSA00321/4-2-sdimg_a": {0, 1}})
	if b, err := m.importLocal(zip); err != nil || !b.HasRawBackup || b.TitleID != "PPSA00321" || b.DecryptImages[0].Name != "sdimg_a" {
		t.Fatal("encrypted ZIP", err)
	}
}
func TestLibraryGameAndSlotSelection(t *testing.T) {
	r := ps5DownloadRecord{Owner: "a", Entries: []PS5TransferSave{{ID: 1, TitleID: "A", Owner: "a"}, {ID: 2, TitleID: "B", Owner: "a"}}, Files: []ps5DownloadFileRecord{
		{EntryID: 1, Image: true, RemotePath: "sdimg_a", Local: "1"}, {EntryID: 2, Image: true, RemotePath: "sdimg_a", Local: "2"}, {EntryID: 2, Image: true, RemotePath: "sdimg_b", Local: "3"},
		{EntryID: 2, Image: false, Local: "4"},
	}, FinalHeaders: []ps5DownloadFinalHeader{{EntryID: 1}, {EntryID: 2}}}
	for _, tt := range []struct {
		scope, title, image string
		send, keep, headers int
	}{
		{decryptAll, "", "", 3, 4, 2}, {decryptGame, "B", "", 2, 3, 1}, {decryptSlot, "B", "3", 1, 3, 1},
		{decryptSlot, "B", "1", 0, 0, 0}, {decryptGame, "A", "2", 0, 0, 0}, {decryptSlot, "B", "4", 0, 0, 0},
	} {
		record, selected, err := selectLibraryRecord(r, tt.scope, tt.title, tt.image)
		if (err == nil) != (tt.send > 0) || err == nil && (len(selected) != tt.send || len(record.Files) != tt.keep || len(record.FinalHeaders) != tt.headers) {
			t.Fatal(tt, err)
		}
	}
}

func testLibraryStorySave(percent float64) []byte {
	section, _ := json.Marshal(map[string]any{
		"$0x7a47cb05": map[string]any{
			"$0x0635cbd9": map[string]any{
				"$0x50983a95": map[string]any{"$data": []uint32{0xd3526971}},
				"$0x592f1d24": map[string]any{"$data": []uint32{0xae6e9c22}},
				"$0xe93457ea": map[string]any{"$data": []uint32{0x5b5eeffe}},
				"$0x0d49085d": map[string]any{
					"$0x92f37a48": map[string]any{"$data": []int{0}},
					"$0x4d20ff5b": map[string]any{"$data": []int{0}},
					"$0x46be9d78": map[string]any{"$data": []int{0}},
					"$0x450ce2f0": map[string]any{"$data": []float64{percent}},
				},
			},
		},
	})
	offset := 36
	out := make([]byte, offset+len(section))
	copy(out, "JSAV")
	binary.LittleEndian.PutUint32(out[4:], 3)
	binary.LittleEndian.PutUint32(out[8:], 1)
	binary.LittleEndian.PutUint32(out[16:], 0x0635cbd9)
	binary.LittleEndian.PutUint32(out[28:], uint32(offset))
	binary.LittleEndian.PutUint32(out[32:], uint32(len(section)))
	copy(out[offset:], section)
	return out
}
