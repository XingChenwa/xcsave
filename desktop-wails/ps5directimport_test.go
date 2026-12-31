package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xcsavebeta/ps5"
	"xcsavebeta/sfo"
)

type headerOnlySession struct {
	fakeDownloadSession
	listed int
}

func (s *headerOnlySession) ListEntryHeaders(_ context.Context, entryID int64, entryPath string) (ps5.EntryDownload, error) {
	s.listed++
	leaf := "sdimg_slot"
	header := rawUploadHeader(entryID, entryPath+leaf, 4096, false)
	return ps5.EntryDownload{
		EntryID: entryID,
		Files: []ps5.DownloadedFile{{
			Path:   entryPath + leaf,
			Size:   4096,
			Header: header,
			Image:  true,
		}},
		FinalHeader: rawUploadHeader(entryID, "", 0, true),
	}, nil
}

func TestMatchDirectImportImagesUsesSlotNames(t *testing.T) {
	dir := t.TempDir()
	writeLibraryFile(t, filepath.Join(dir, "image-000", "sdimg_slot", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(dir, "image-000", "sdimg_slot", "memory.dat"), []byte("save"))
	matches, err := matchDirectImportImages(RawWorkspaceManifest{
		WorkspaceDir: dir,
		Images:       []RawWorkspaceImage{{Index: 0, Prefix: "image-000", Leaf: "sdimg_slot", TitleID: "PPSA01547"}},
	}, []ps5DownloadFileRecord{
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_other", Image: true, Local: "files/other"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_slot", Image: true, Local: "files/slot"},
	})
	if err != nil || len(matches) != 1 || matches[0].Console.Local != "files/slot" {
		t.Fatalf("matches=%#v err=%v", matches, err)
	}
}

func TestMatchDirectImportImagesMapsCommunityGTAStory(t *testing.T) {
	dir := t.TempDir()
	writeLibraryFile(t, filepath.Join(dir, "image-000", "PPSA01547-save", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(dir, "image-000", "PPSA01547-save", "SARC0000"), []byte("JSAVstory"))
	manifest := RawWorkspaceManifest{
		WorkspaceDir: dir,
		Titles:       []RawWorkspaceTitle{{TitleID: "PPSA01547"}},
		Images:       []RawWorkspaceImage{{Index: 0, Prefix: "image-000", Leaf: "PPSA01547-save", TitleID: "PPSA01547"}},
	}
	matches, err := matchDirectImportImages(manifest, []ps5DownloadFileRecord{
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_sce_sdmemory", Image: true, Local: "files/auto"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATAPlayer", Image: true, Local: "files/player"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATASARC0000", Image: true, Local: "files/sarc"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATASettingsProfileSettings", Image: true, Local: "files/settings"},
	})
	if err != nil || len(matches) != 1 || matches[0].Console.Local != "files/sarc" {
		t.Fatalf("named slot matches=%#v err=%v", matches, err)
	}
	_, err = matchDirectImportImages(manifest, []ps5DownloadFileRecord{
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_sce_sdmemory", Image: true, Local: "files/auto"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATAPlayer", Image: true, Local: "files/player"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATASettingsProfileSettings", Image: true, Local: "files/settings"},
	})
	if err == nil || !strings.Contains(err.Error(), "自动存档和手动存档不能互相替换") || !strings.Contains(err.Error(), "手动存档 SARC0000") {
		t.Fatalf("expected autosave refusal, err=%v", err)
	}
	writeLibraryFile(t, filepath.Join(dir, "image-001", "PPSA01547-auto", "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(dir, "image-001", "PPSA01547-auto", "memory.dat"), []byte("JSAVauto"))
	autoManifest := manifest
	autoManifest.Images = []RawWorkspaceImage{{Index: 1, Prefix: "image-001", Leaf: "PPSA01547-auto", TitleID: "PPSA01547"}}
	_, err = matchDirectImportImages(autoManifest, []ps5DownloadFileRecord{
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATASARC0000", Image: true, Local: "files/sarc"},
	})
	if err == nil || !strings.Contains(err.Error(), "这份是自动存档") {
		t.Fatalf("expected manual refusal, err=%v", err)
	}
	if _, err = matchDirectImportImages(manifest, []ps5DownloadFileRecord{
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATAPlayer", Image: true, Local: "files/player"},
		{RemotePath: "/user/home/00000002/savedata_prospero/PPSA01547/sdimg_SAVEDATASettingsProfileSettings", Image: true, Local: "files/settings"},
	}); err == nil {
		t.Fatal("mapped a story save onto a non-story slot")
	}
}

func TestDirectImportRecordFilesKeepsUnchangedSlots(t *testing.T) {
	matches := []directImportMatch{{
		Console: ps5DownloadFileRecord{Local: "files/auto", RemotePath: "/save/sdimg_sce_sdmemory"},
	}}
	files, err := directImportRecordFiles([]ps5DownloadFileRecord{
		{Local: "files/auto", RemotePath: "/save/sdimg_sce_sdmemory", Size: 20, Image: true},
		{Local: "files/player", RemotePath: "/save/sdimg_SAVEDATAPlayer", Size: 6, Image: true},
		{Local: "files/settings", RemotePath: "/save/sdimg_SAVEDATASettingsProfileSettings", Size: 6, Image: true},
	}, []ps5DownloadFileRecord{
		{Local: "files/player-body", RemotePath: "/save/sdimg_SAVEDATAPlayer", Size: 6, SHA256: strings.Repeat("a", 64), Image: true},
		{Local: "files/settings-body", RemotePath: "/save/sdimg_SAVEDATASettingsProfileSettings", Size: 6, SHA256: strings.Repeat("b", 64), Image: true},
	}, matches)
	if err != nil || len(files) != 3 || !files[0].Replace || files[0].SHA256 != "" || files[1].Replace || files[1].Local != "files/player-body" {
		t.Fatalf("files=%#v err=%v", files, err)
	}
	var total int64
	for _, file := range files {
		total += file.Size
	}
	if total != 32 {
		t.Fatal(total)
	}
}

func TestPS5DirectImportWritesConsoleWorkspaceWithoutBackup(t *testing.T) {
	dataDir := t.TempDir()
	writeTestPairingPrefix(t, dataDir)
	manager := testTransferManager(t, dataDir)
	manager.moduleCatalog = nil
	manager.moduleManifest = nil
	source := filepath.Join(t.TempDir(), "sdimg_slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(source, "memory.dat"), []byte("imported-slot"))
	backup, err := manager.importLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	session := &headerOnlySession{fakeDownloadSession: fakeDownloadSession{metadata: testSingleSaveMetadataBytes(t)}}
	manager.openSession = func(context.Context, ps5.TransferConfig, ps5.DeriveKeys, ps5.TransferStage) (ps5DownloadSession, error) {
		return session, nil
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	if status := waitTransferState(t, manager, transferStateReady, transferStateFailed); status.State != transferStateReady {
		t.Fatalf("catalogue read failed: %#v", status)
	}
	if _, err := manager.startDirectImport(backup.DownloadDir, "00000002"); err != nil {
		t.Fatal(err)
	}
	status := waitTransferState(t, manager, transferStateImported, transferStateFailed)
	if status.State != transferStateImported {
		t.Fatalf("direct import failed: %#v", status)
	}
	if session.listed != 1 || session.filePath != "" {
		t.Fatalf("direct import downloaded save bodies: listed=%d file=%s", session.listed, session.filePath)
	}
	manifest, err := readRawWorkspaceManifest(status.WorkspacePath)
	if err != nil || manifest.LocalOnly || manifest.Owner != "00000002" || len(manifest.Images) != 1 || manifest.Images[0].Leaf != "sdimg_slot" {
		t.Fatalf("workspace %#v err=%v", manifest, err)
	}
	if _, err := os.Stat(filepath.Join(manifest.DownloadDir, "files")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(manifest.DownloadDir, "files"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("direct import kept console save bodies: %v %#v", err, entries)
	}
	parsed, err := sfo.ReadFile(filepath.Join(manifest.WorkspaceDir, "image-000", "sdimg_slot", "sce_sys", "param.sfo"))
	if err != nil || parsed.TitleID() != "PPSA01547" {
		t.Fatal(parsed, err)
	}
	recordRaw, err := os.ReadFile(filepath.Join(manifest.DownloadDir, "download.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record ps5DownloadRecord
	if err := json.Unmarshal(recordRaw, &record); err != nil || !record.DirectImport {
		t.Fatalf("download record %#v err=%v", record, err)
	}
}

func TestDirectImportUploadLinkageSkipsOriginalBodies(t *testing.T) {
	fixture := newRawUploadFixture(t)
	raw, err := os.ReadFile(filepath.Join(fixture.DownloadDir, "download.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record ps5DownloadRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	record.DirectImport = true
	for i := range record.Files {
		if record.Files[i].Image {
			record.Files[i].Replace = true
		}
	}
	updated, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture.DownloadDir, "download.json"), updated, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(fixture.DownloadDir, "files")); err != nil {
		t.Fatal(err)
	}
	linkage, err := loadPS5UploadLinkage(fixture.WorkspaceDir, fixture.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !linkage.Record.DirectImport || len(linkage.Images) != 1 {
		t.Fatalf("linkage %#v", linkage.Record)
	}
}

func TestDirectImportAccountUsesConsoleMetadata(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metadata.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE user_info_tbl(user_id INTEGER, account_id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO user_info_tbl VALUES (2, ?)`, int64(0x1122334455667788)); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	account, err := directImportAccount(dir, "00000002", "")
	if err != nil || account != "1122334455667788" {
		t.Fatalf("account=%q err=%v", account, err)
	}
	if _, err = directImportAccount(dir, "00000002", "8877665544332211"); err == nil {
		t.Fatal("accepted a mismatched account")
	}
}

func TestPS5DirectImportRewritesAccountFromConsole(t *testing.T) {
	dataDir := t.TempDir()
	writeTestPairingPrefix(t, dataDir)
	manager := testTransferManager(t, dataDir)
	manager.moduleCatalog = nil
	manager.moduleManifest = nil
	source := filepath.Join(t.TempDir(), "sdimg_slot")
	writeLibraryFile(t, filepath.Join(source, "sce_sys", "param.sfo"), librarySFO("PPSA01547"))
	writeLibraryFile(t, filepath.Join(source, "memory.dat"), []byte("imported-slot"))
	backup, err := manager.importLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	session := &headerOnlySession{fakeDownloadSession: fakeDownloadSession{metadata: testAccountMetadataBytes(t)}}
	manager.openSession = func(context.Context, ps5.TransferConfig, ps5.DeriveKeys, ps5.TransferStage) (ps5DownloadSession, error) {
		return session, nil
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	if status := waitTransferState(t, manager, transferStateReady, transferStateFailed); status.State != transferStateReady {
		t.Fatalf("catalogue read failed: %#v", status)
	}
	if _, err := manager.startDirectImport(backup.DownloadDir, "00000002"); err != nil {
		t.Fatal(err)
	}
	status := waitTransferState(t, manager, transferStateImported, transferStateFailed)
	if status.State != transferStateImported {
		t.Fatalf("direct import failed: %#v", status)
	}
	manifest, err := readRawWorkspaceManifest(status.WorkspacePath)
	if err != nil || manifest.TargetAccount != "1122334455667788" {
		t.Fatalf("workspace %#v err=%v", manifest, err)
	}
	parsed, err := sfo.ReadFile(filepath.Join(manifest.WorkspaceDir, "image-000", "sdimg_slot", "sce_sys", "param.sfo"))
	if err != nil || binary.LittleEndian.Uint64(parsed.Bytes("ACCOUNT_ID")) != 0x1122334455667788 {
		t.Fatal(parsed, err)
	}
}

func testAccountMetadataBytes(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE user_info_tbl(user_id INTEGER,user_name TEXT,login_id TEXT,online_id TEXT,account_id INTEGER)`,
		`INSERT INTO user_info_tbl VALUES (2,'Transfer Tester','transfer','online',1234605616436508552)`,
		`CREATE TABLE dir_entry_info_tbl(id INTEGER,path TEXT,actual_size INTEGER,target_type INTEGER)`,
		`INSERT INTO dir_entry_info_tbl VALUES
			(7,'/user/home/00000002/savedata_prospero/PPSA01547/',12345,3)`,
		`CREATE TABLE users_savedata_tbl(user_id INTEGER,title_id TEXT,title_name TEXT)`,
		`INSERT INTO users_savedata_tbl VALUES (2,'PPSA01547','PPSA01547')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
