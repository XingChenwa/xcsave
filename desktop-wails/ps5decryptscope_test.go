package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xcsavebeta/ps5"
)

func TestPS5DownloadEntriesAreOwnerScoped(t *testing.T) {
	saves := []PS5TransferSave{{ID: 1, Owner: "ab", TitleID: "A"}, {ID: 2, Owner: "ab", TitleID: "B"}, {ID: 3, Owner: "cd", TitleID: "B"}, {ID: 4, Owner: "cd", TitleID: "C"}}
	for _, test := range []struct {
		scope, title string
		count        int
	}{
		{decryptAll, "", 2}, {decryptGame, "b", 1}, {decryptSlot, "B", 1},
		{decryptAll, "A", 0}, {decryptGame, "", 0}, {decryptSlot, "", 0}, {decryptGame, "C", 0}, {decryptSlot, "C", 0}, {"invalid", "", 0},
	} {
		entries, err := ps5DownloadEntries(saves, "AB", test.scope, test.title)
		if (err != nil) != (test.count == 0) || len(entries) != test.count || (test.count == 1 && entries[0].ID != 2) {
			t.Errorf("scope=%s game=%s entries=%v error=%v", test.scope, test.title, entries, err)
		}
	}
}

type twoSlotSession struct {
	fakeDownloadSession
	closed     bool
	downloaded []int64
}

func (s *twoSlotSession) Close() { s.closed = true }
func (s *twoSlotSession) DownloadEntry(ctx context.Context, id int64, path, dir string, progress func(int64, int64)) (ps5.EntryDownload, error) {
	s.downloaded = append(s.downloaded, id)
	result, err := s.fakeDownloadSession.DownloadEntry(ctx, id, path, dir, progress)
	if err != nil {
		return result, err
	}
	first := result.Files[0]
	first.Path = path + "sdimg_keep"
	first.LocalName = "7-1-sdimg_keep"
	first.LocalPath = filepath.Join(dir, first.LocalName)
	content := []byte("unchanged-backup")
	first.Size = int64(len(content))
	first.SHA256 = rawUploadSHA(content)
	result.Files = append([]ps5.DownloadedFile{first}, result.Files...)
	return result, os.WriteFile(first.LocalPath, content, 0600)
}

func newScopedTransfer(t *testing.T) (*ps5TransferManager, *twoSlotSession) {
	t.Helper()
	root := t.TempDir()
	writeTestPairingPrefix(t, root)
	m := testTransferManager(t, root)
	m.moduleManifest = nil
	session := &twoSlotSession{fakeDownloadSession: fakeDownloadSession{metadata: testMetadataBytes(t)}}
	m.openSession = func(context.Context, ps5.TransferConfig, ps5.DeriveKeys, ps5.TransferStage) (ps5DownloadSession, error) {
		return session, nil
	}
	if _, err := m.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	if s := waitTransferState(t, m, transferStateReady, transferStateFailed); s.State != transferStateReady || len(s.Saves) < 2 {
		t.Fatal(s)
	}
	t.Cleanup(func() { m.cancel() })
	return m, session
}

func TestPS5ScopedSlotDownload(t *testing.T) {
	for _, provider := range []string{"garlic", "moon"} {
		t.Run(provider, func(t *testing.T) {
			m, session := newScopedTransfer(t)
			m.logs = newClientLog(t.TempDir())
			if provider == "moon" {
				m.garlic.moon = &moonService{account: moonAccount{Token: "mock"}}
				m.garlic.moonEnabled.Store(true)
			}
			submitted := make(chan []garlicJobFile, 1)
			m.decryptJob = func(_ context.Context, files []garlicJobFile, out string, _ func(garlicFileJobProgress)) error {
				submitted <- files
				writeDecryptedBatchZip(t, out)
				return nil
			}
			if _, err := m.startDownload("00000002", decryptSlot, "PPSA00000"); err == nil {
				t.Fatal("unknown game accepted")
			}
			if _, err := m.startDownload("00000002", decryptSlot, "ppsa01547"); err != nil {
				t.Fatal(err)
			}
			s := waitTransferState(t, m, transferStateChooseDecrypt, transferStateFailed)
			if s.State != transferStateChooseDecrypt || !session.closed || len(session.downloaded) != 1 || session.downloaded[0] != 7 ||
				len(s.DecryptChoices) != 2 || s.DecryptChoices[1].Name != "sdimg_fake" || len(submitted) != 0 {
				t.Fatalf("wrong pending slot selection: %+v", s)
			}
			if _, err := m.chooseDecrypt("sdimg_fake"); err == nil {
				t.Fatal("accepted an arbitrary filename")
			}
			key := s.DecryptChoices[1].ID
			if _, err := m.chooseDecrypt(key); err != nil {
				t.Fatal(err)
			}
			if _, err := m.chooseDecrypt(key); err == nil {
				t.Fatal("double selection accepted")
			}
			done := waitTransferState(t, m, transferStateImported, transferStateFailed)
			if done.State != transferStateImported || done.DecryptSlot != "sdimg_fake" || done.TotalImages != 2 || len(done.DecryptChoices) != 0 || len(submitted) != 1 {
				t.Fatalf("slot import failed: %+v", done)
			}
			data, logErr := m.logs.export()
			if logErr != nil {
				t.Fatal(logErr)
			}
			for _, stage := range []string{"Save download requested", "scope=slot", "Decrypt save image completed", "Download and workspace import completed"} {
				if !strings.Contains(string(data), stage) {
					t.Fatal("missing scoped download log", stage)
				}
			}
			for _, secret := range []string{"sdimg_fake", "127.0.0.1", "aabbccddeeff"} {
				if strings.Contains(string(data), secret) {
					t.Fatal("private scoped download data in log", secret)
				}
			}
			files := <-submitted
			if len(files) != 1 {
				t.Fatalf("got %d job files", len(files))
			}
			{
				archive, err := zip.OpenReader(files[0].Path)
				if err != nil {
					t.Fatal(err)
				}
				defer archive.Close()
				if len(archive.File) != 1 || archive.File[0].Name != "sdimg_fake" {
					t.Fatalf("unexpected archive %v", archive.File)
				}
			}
			record := readScopedRecord(t, m.lastDownloadDir)
			inputs := rawImageInputs(record)
			if len(record.Files) != 2 || len(inputs) != 1 || inputs[0].Index != 0 || inputs[0].Leaf != "sdimg_fake" {
				t.Fatal(inputs)
			}
			backups, err := m.listBackups()
			if err != nil || len(backups) != 1 || backups[0].DecryptSlot != "sdimg_fake" || backups[0].Images != 2 {
				t.Fatal(backups, err)
			}
		})
	}
}

func readScopedRecord(t *testing.T, dir string) ps5DownloadRecord {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "download.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record ps5DownloadRecord
	if err = json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	return record
}

func TestPS5CancelSlotBeforeSubmission(t *testing.T) {
	m, session := newScopedTransfer(t)
	submitted := false
	m.decryptJob = func(_ context.Context, _ []garlicJobFile, _ string, _ func(garlicFileJobProgress)) error {
		submitted = true
		return fmt.Errorf("unexpected service call")
	}
	if _, err := m.startDownload("00000002", decryptSlot, "PPSA01547"); err != nil {
		t.Fatal(err)
	}
	s := waitTransferState(t, m, transferStateChooseDecrypt, transferStateFailed)
	if s.State != transferStateChooseDecrypt {
		t.Fatal(s)
	}
	m.cancel()
	done := waitTransferState(t, m, transferStateCancelled, transferStateFailed)
	if done.State != transferStateCancelled || len(done.DecryptChoices) != 0 || submitted {
		t.Fatal(done)
	}
	if _, err := m.chooseDecrypt(s.DecryptChoices[0].ID); err == nil {
		t.Fatal("stale selection accepted")
	}
	record := readScopedRecord(t, filepath.Dir(session.targetDir))
	if len(rawImageInputs(record)) != 0 || len(record.Files) != 2 {
		t.Fatal("cancelled backup includes editable images or lost originals")
	}
}

func TestPS5SingleGameIncludesAllItsSlots(t *testing.T) {
	m, session := newScopedTransfer(t)
	var names []string
	m.decryptJob = func(_ context.Context, files []garlicJobFile, _ string, _ func(garlicFileJobProgress)) error {
		archive, err := zip.OpenReader(files[0].Path)
		if err != nil {
			return err
		}
		defer archive.Close()
		for _, file := range archive.File {
			names = append(names, file.Name)
		}
		return fmt.Errorf("mock end")
	}
	if _, err := m.startDownload("00000002", decryptGame, "PPSA01547"); err != nil {
		t.Fatal(err)
	}
	s := waitTransferState(t, m, transferStateFailed, transferStateChooseDecrypt)
	if s.Error != "mock end" || len(session.downloaded) != 1 || session.downloaded[0] != 7 || len(names) != 2 || names[0] != "sdimg_keep" || names[1] != "sdimg_fake" {
		t.Fatal(s, names)
	}
}

// A second-slot edit must never replace the first original on its way back.
func TestPS5ScopedUploadPreservesFirstImage(t *testing.T) {
	f := newRawUploadFixture(t)
	r := readScopedRecord(t, f.DownloadDir)
	r.DecryptScope = decryptSlot
	r.SelectedImage = r.Files[0].Local
	other := r.Files[0]
	other.RemotePath = f.EntryPath + "sdimg_other"
	other.Local = "files/7-1-sdimg_other"
	data := []byte("retained encrypted image")
	other.Size = int64(len(data))
	other.SHA256 = rawUploadSHA(data)
	other.Header = hex.EncodeToString(rawUploadHeader(other.EntryID, other.RemotePath, other.Size, false))
	path := filepath.Join(f.DownloadDir, other.Local)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	r.Files = append([]ps5DownloadFileRecord{other}, r.Files...)
	r.Entries[0].Size += other.Size
	// The console catalogue accounts for both images, including the one kept encrypted.
	if err := os.Remove(f.MetadataPath); err != nil {
		t.Fatal(err)
	}
	rawUploadMetadataDB(t, f.MetadataPath, f.Account, f.Owner, f.TitleID, f.EntryPath, r.Entries[0].Size)
	if err := r.writeManifest(f.DownloadDir); err != nil {
		t.Fatal(err)
	}
	link, err := loadPS5UploadLinkage(f.PackPath, f.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(link.Images) != 1 || link.Images[0].File.Local != r.SelectedImage {
		t.Fatal("wrong editable image")
	}
	edited := filepath.Join(t.TempDir(), "edited")
	if err := os.WriteFile(edited, f.EditedData, 0600); err != nil {
		t.Fatal(err)
	}
	prepared, totals, err := preparePS5UploadFiles(link, map[int]ps5UploadChangedImage{0: {}},
		map[int]ps5UploadEncryptedImage{0: {Path: edited, Size: int64(len(f.EditedData)), SHA256: rawUploadSHA(f.EditedData)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared) != 2 || prepared[0].ImageIndex != -1 || prepared[0].Path != path || prepared[1].ImageIndex != 0 || prepared[1].Path != edited || totals.EntrySizes[7] != other.Size+int64(len(f.EditedData)) {
		t.Fatal("wrong pass-through or replacement")
	}
}

func TestPS5SlotMissingSFOKeepsOriginals(t *testing.T) {
	m, session := newScopedTransfer(t)
	m.decryptJob = func(_ context.Context, _ []garlicJobFile, out string, _ func(garlicFileJobProgress)) error {
		rawUploadWriteZip(t, out, map[string][]byte{"sdimg_fake/memory.dat": []byte("opaque")})
		return nil
	}
	if _, err := m.startDownload("00000002", decryptSlot, "PPSA01547"); err != nil {
		t.Fatal(err)
	}
	s := waitTransferState(t, m, transferStateChooseDecrypt, transferStateFailed)
	if s.State != transferStateChooseDecrypt || len(s.DecryptChoices) != 2 {
		t.Fatal(s)
	}
	if _, err := m.chooseDecrypt(s.DecryptChoices[1].ID); err != nil {
		t.Fatal(err)
	}
	done := waitTransferState(t, m, transferStateFailed, transferStateImported)
	if done.State != transferStateFailed || !strings.Contains(done.Error, "sce_sys/param.sfo") {
		t.Fatalf("expected missing SFO error: %+v", done)
	}
	backups, err := m.listBackups()
	if err != nil || len(backups) != 1 || !backups[0].HasRawBackup || backups[0].HasImported || backups[0].HasWorkspace {
		t.Fatal(backups, err)
	}
	dir := filepath.Dir(session.targetDir)
	record := readScopedRecord(t, dir)
	if len(record.Files) != 2 {
		t.Fatal("lost original slot mapping")
	}
	for _, file := range record.Files {
		data, err := os.ReadFile(filepath.Join(dir, file.Local))
		if err != nil || rawUploadSHA(data) != file.SHA256 {
			t.Fatalf("original file changed: %s: %v", file.Local, err)
		}
	}
}

func TestPS5SlotReimportRequiresSFO(t *testing.T) {
	dir := t.TempDir()
	pack := filepath.Join(dir, "local", "imported.zip")
	rawUploadWriteZip(t, pack, map[string][]byte{"image-000/sdimg_slot/memory.dat": []byte("opaque")})
	_, err := buildRawWorkspace(dir, pack, ps5DownloadRecord{DecryptScope: decryptSlot}, []rawImageInput{{Leaf: "sdimg_slot"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "sce_sys/param.sfo") {
		t.Fatalf("incomplete workspace accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "local", "workspace")); !os.IsNotExist(err) {
		t.Fatal("incomplete workspace was published")
	}
}

func TestPS5SlotEditorGetsCompleteImage(t *testing.T) {
	for _, kind := range []string{"ASAV", "JSAV", "unknown"} {
		t.Run(kind, func(t *testing.T) {
			metadata := buildTestParamSFO(map[string][]byte{"TITLE_ID": []byte("PPSA00001\x00")})
			if kind == "unknown" {
				metadata = []byte("metadata only understood by the module")
			}
			checkSlotEditorFiles(t, "sdimg_sce_sdmemory", map[string][]byte{
				"sce_sys/param.sfo":  metadata,
				"sce_sys/keystone":   {0, 1, 2, 3},
				"memory.dat":         []byte(kind + "\x01\x02"),
				"chives.dat":         []byte("unchanged"),
				"chives.json":        []byte("{}"),
				"nested/unknown.bin": {5, 4, 3, 2, 1},
			})
		})
	}
}

func checkSlotEditorFiles(t *testing.T, leaf string, files map[string][]byte) {
	t.Helper()
	t.Setenv("XCSAVE_MODULES_DIR", t.TempDir())
	m := testTransferManager(t, t.TempDir())
	dir := filepath.Join(m.backupRootOverride, "selected")
	batch := filepath.Join(dir, "decrypted", "batch-v1.zip")
	members := make(map[string][]byte)
	for rel, data := range files {
		members[leaf+"/"+rel] = data
	}
	rawUploadWriteZip(t, batch, members)
	pack := filepath.Join(dir, "local", "imported.zip")
	record := ps5DownloadRecord{
		Schema:        1,
		Raw:           true,
		DecryptScope:  decryptSlot,
		SelectedImage: "files/selected",
		Entries:       []PS5TransferSave{{ID: 1, TitleID: "PPSA00001"}},
		Files: []ps5DownloadFileRecord{
			{EntryID: 1, RemotePath: "sdimg_skip", Local: "files/other", Image: true},
			{EntryID: 1, RemotePath: leaf, Local: "files/selected", Image: true},
		},
	}
	if err := record.writeManifest(dir); err != nil {
		t.Fatal(err)
	}
	ws, err := m.importRawDownload(dir, pack, batch, []string{leaf}, []string{leaf}, record)
	if err != nil {
		t.Fatal(err)
	}
	desktop := &Desktop{ps5transfer: m}
	if len(ws.Images) != 1 {
		t.Fatal("expected one selected image")
	}
	module := externalModuleManifest{Platforms: []string{"ps5"}, TitleIDs: []string{"PPSA00001"}}
	module.WorkspaceMode = "required"
	bound, err := desktop.selectExternalWorkspace(module, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bound.DecryptScope != decryptSlot || len(bound.Images) != 1 || bound.Images[0].Leaf != leaf || bound.Images[0].Prefix != "image-000" {
		t.Fatal("editor did not receive the selected image")
	}
	for rel, want := range files {
		got, err := os.ReadFile(filepath.Join(bound.WorkspaceDir, bound.Images[0].Prefix, bound.Images[0].Leaf, filepath.FromSlash(rel)))
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("editor file missing or changed: %s, %v", rel, err)
		}
	}
}
