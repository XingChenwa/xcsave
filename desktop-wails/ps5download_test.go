package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"xcsavebeta/ps5"
)

type fakeDownloadSession struct {
	targetDir string
	entryID   int64
	entryPath string
	filePath  string
	finish    int
	metadata  []byte
	readError error
	blockRead bool
}

func (f *fakeDownloadSession) ReadMetadata(ctx context.Context) ([]byte, error) {
	if f.blockRead {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.readError != nil {
		return nil, f.readError
	}
	return f.metadata, nil
}

func (f *fakeDownloadSession) ReadRegistry(context.Context, uint32) ([]byte, error) {
	return []byte("fake-registry"), nil
}

func (f *fakeDownloadSession) DownloadEntry(_ context.Context, entryID int64, entryPath, targetDir string, _ func(int64, int64)) (ps5.EntryDownload, error) {
	f.entryID = entryID
	f.entryPath = entryPath
	f.targetDir = targetDir
	content := []byte("fake-save-image")
	name := "7-0-sdimg_fake"
	path := filepath.Join(targetDir, name)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return ps5.EntryDownload{}, err
	}
	hash := sha256.Sum256(content)
	header := make([]byte, 1304)
	f.filePath = path
	return ps5.EntryDownload{
		EntryID: entryID,
		Files: []ps5.DownloadedFile{{
			Path:      entryPath + "sdimg_fake",
			LocalName: name,
			LocalPath: path,
			Size:      int64(len(content)),
			SHA256:    hex.EncodeToString(hash[:]),
			Header:    header,
			Image:     true,
		}},
		FinalHeader: make([]byte, 1304),
	}, nil
}

func (f *fakeDownloadSession) Finish(context.Context) error {
	f.finish++
	return nil
}

func (f *fakeDownloadSession) Close() {}

// testSingleSaveMetadataBytes creates a metadata.db with one user and one save
// (PPSA01547), so a Raw download has exactly one image to decrypt/import.
func testSingleSaveMetadataBytes(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE user_info_tbl(user_id INTEGER,user_name TEXT,login_id TEXT,online_id TEXT)`,
		`INSERT INTO user_info_tbl VALUES (2,'Transfer Tester','transfer','online')`,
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

// buildTestParamSFO builds a minimal valid PS5 param.sfo with string fields
// and an 8-byte ACCOUNT_ID for Raw workspace detection tests.
func buildTestParamSFO(fields map[string][]byte) []byte {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	count := len(keys)
	headerSize := 20 + count*16
	keyTable := make([]byte, 0)
	keyOffsets := make(map[string]int, count)
	for _, key := range keys {
		keyOffsets[key] = len(keyTable)
		keyTable = append(keyTable, []byte(key)...)
		keyTable = append(keyTable, 0)
	}
	for len(keyTable)%4 != 0 {
		keyTable = append(keyTable, 0)
	}
	dataTable := make([]byte, 0)
	dataOffsets := make(map[string]int, count)
	dataLengths := make(map[string]int, count)
	for _, key := range keys {
		value := fields[key]
		dataOffsets[key] = len(dataTable)
		dataLengths[key] = len(value)
		dataTable = append(dataTable, value...)
		if len(value) == 0 || value[len(value)-1] != 0 {
			dataTable = append(dataTable, 0)
		}
		for len(dataTable)%4 != 0 {
			dataTable = append(dataTable, 0)
		}
	}
	keyTableOffset := headerSize
	dataTableOffset := headerSize + len(keyTable)
	out := make([]byte, 0, dataTableOffset+len(dataTable))
	appendU32 := func(value uint32) {
		buffer := make([]byte, 4)
		binary.LittleEndian.PutUint32(buffer, value)
		out = append(out, buffer...)
	}
	appendU16 := func(value uint16) {
		buffer := make([]byte, 2)
		binary.LittleEndian.PutUint16(buffer, value)
		out = append(out, buffer...)
	}
	appendU32(0x46535000)
	appendU32(0x00000101)
	appendU32(uint32(keyTableOffset))
	appendU32(uint32(dataTableOffset))
	appendU32(uint32(count))
	for _, key := range keys {
		appendU16(uint16(keyOffsets[key]))
		appendU16(0x0204)
		appendU32(uint32(dataLengths[key]))
		appendU32(uint32(dataLengths[key] + 1))
		appendU32(uint32(dataOffsets[key]))
	}
	out = append(out, keyTable...)
	out = append(out, dataTable...)
	return out
}

func writeDecryptedBatchZip(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	sfo := buildTestParamSFO(map[string][]byte{
		"TITLE":              append([]byte("Grand Theft Auto VI"), 0),
		"TITLE_ID":           append([]byte("PPSA01547"), 0),
		"ACCOUNT_ID":         {0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77},
		"SAVEDATA_DIRECTORY": append([]byte("PPSA01547"), 0),
	})
	members := []struct {
		name string
		data []byte
	}{
		{"sdimg_fake/sce_sys/param.sfo", sfo},
		{"sdimg_fake/saves/SARC0000", []byte("raw-gta6-slot")},
	}
	for _, member := range members {
		entry, err := writer.Create(member.name)
		if err != nil {
			_ = writer.Close()
			_ = file.Close()
			t.Fatal(err)
		}
		if _, err := entry.Write(member.data); err != nil {
			_ = writer.Close()
			_ = file.Close()
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPS5TransferDownloadRawWorkspace(t *testing.T) {
	dataDir := t.TempDir()
	writeTestPairingPrefix(t, dataDir)
	manager := testTransferManager(t, dataDir)
	manager.moduleCatalog = nil
	manager.moduleManifest = nil
	metadata := testSingleSaveMetadataBytes(t)
	var fake *fakeDownloadSession
	openCalls := 0
	manager.openSession = func(_ context.Context, cfg ps5.TransferConfig, _ ps5.DeriveKeys, _ ps5.TransferStage) (ps5DownloadSession, error) {
		openCalls++
		if cfg.HostID != "aabbccddeeff" || cfg.Firmware != "14220000" {
			t.Fatalf("session config = %#v", cfg)
		}
		fake = &fakeDownloadSession{metadata: metadata}
		return fake, nil
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	if status := waitTransferState(t, manager, transferStateReady, transferStateFailed); status.State != transferStateReady {
		t.Fatalf("catalogue read failed: %#v", status)
	}
	if openCalls != 1 || fake == nil || fake.finish != 0 {
		t.Fatalf("catalogue session lifecycle: openCalls=%d fake=%#v", openCalls, fake)
	}
	// Sending 0x94 after a catalogue-only read would make the real PS5 reboot.
	// The catalogue session must stay usable and retained for the download.
	manager.mu.Lock()
	sessionRetained := manager.session == fake
	manager.mu.Unlock()
	if !sessionRetained {
		t.Fatal("catalogue session was not retained")
	}
	if _, err := manager.startDownload("ffffffff", decryptAll, ""); err == nil || !strings.Contains(err.Error(), "没有可下载") {
		t.Fatalf("unknown owner download = %v", err)
	}

	var decryptFiles []garlicJobFile
	manager.decryptJob = func(_ context.Context, files []garlicJobFile, resultPath string, progress func(garlicFileJobProgress)) error {
		decryptFiles = append([]garlicJobFile(nil), files...)
		if progress != nil {
			progress(garlicFileJobProgress{Phase: "uploading", FilesTotal: len(files), UploadTotalBytes: 100})
			progress(garlicFileJobProgress{
				Phase: "processing", FilesTotal: len(files), FilesDone: len(files),
				UploadedBytes: 100, UploadTotalBytes: 100,
			})
			progress(garlicFileJobProgress{
				Phase: "downloading", FilesTotal: len(files), FilesDone: len(files),
				UploadedBytes: 100, UploadTotalBytes: 100,
				DownloadedBytes: 60, DownloadTotalBytes: 100,
			})
		}
		writeDecryptedBatchZip(t, resultPath)
		return nil
	}
	initial, err := manager.startDownload("00000002", decryptAll, "")
	if err != nil {
		t.Fatal(err)
	}
	if initial.State != transferStateDownloadPreparing || initial.Owner != "00000002" ||
		initial.OwnerName != "Transfer Tester" || initial.DownloadEntries != 1 || !initial.Raw {
		t.Fatalf("initial download status = %#v", initial)
	}
	status := waitTransferState(t, manager, transferStateImported, transferStateFailed)
	if status.State != transferStateImported {
		t.Fatalf("download failed: %#v", status)
	}
	if status.Operation != "download" || status.Owner != "00000002" ||
		status.DownloadEntriesDone != 1 || status.DownloadBytes != int64(len("fake-save-image")) ||
		!status.DownloadComplete || status.LocalSavePath == "" || !status.Raw {
		t.Fatalf("download status = %#v", status)
	}
	if status.WorkspacePath != status.LocalSavePath || !strings.HasSuffix(status.LocalSavePath, filepath.Join("local", "workspace")) {
		t.Fatalf("workspace path = %q (local=%q)", status.WorkspacePath, status.LocalSavePath)
	}
	if !strings.Contains(status.Message, "Raw 工作区") {
		t.Fatalf("download message = %q", status.Message)
	}
	if len(status.DetectedTitles) != 1 || status.DetectedTitles[0].TitleID != "PPSA01547" ||
		status.DetectedTitles[0].Name != "Grand Theft Auto VI" || status.DetectedTitles[0].ModuleID != "" {
		t.Fatalf("detected titles = %#v", status.DetectedTitles)
	}
	if status.DecryptPhase != "downloading" || status.DecryptFiles != 1 || status.DecryptFilesDone != 1 ||
		status.DecryptBytes != 100 || status.DecryptTotalBytes != 100 ||
		status.DecryptResultBytes != 60 || status.DecryptResultTotalBytes != 100 {
		t.Fatalf("decrypt progress = %#v", status)
	}
	if fake.entryID != 7 || fake.entryPath != "/user/home/00000002/savedata_prospero/PPSA01547/" ||
		fake.finish != 1 || openCalls != 1 {
		t.Fatalf("fake session calls: %#v", fake)
	}
	if len(decryptFiles) != 1 || decryptFiles[0].Name != "encrypted-save.zip" ||
		filepath.Base(decryptFiles[0].Path) != "encrypted-save.zip" {
		t.Fatalf("decrypt files = %#v", decryptFiles)
	}
	archive, err := zip.OpenReader(decryptFiles[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	archiveContents := make(map[string]string)
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			_ = archive.Close()
			t.Fatal(err)
		}
		raw, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			_ = archive.Close()
			t.Fatal(err)
		}
		archiveContents[entry.Name] = string(raw)
	}
	_ = archive.Close()
	if archiveContents["sdimg_fake"] != "fake-save-image" || len(archiveContents) != 1 {
		t.Fatalf("decrypt archive contents = %#v", archiveContents)
	}
	workspaceDir := status.WorkspacePath
	for _, relative := range []string{
		"workspace.json",
		filepath.Join("image-000", "sdimg_fake", "sce_sys", "param.sfo"),
		filepath.Join("image-000", "sdimg_fake", "saves", "SARC0000"),
	} {
		if _, err := os.Stat(filepath.Join(workspaceDir, relative)); err != nil {
			t.Fatalf("raw workspace missing %s: %v", relative, err)
		}
	}
	if _, err := os.Stat(filepath.Join(workspaceDir, "..", "imported.zip")); err != nil {
		t.Fatalf("raw original pack missing: %v", err)
	}
	manifestRaw, err := os.ReadFile(filepath.Join(workspaceDir, "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest RawWorkspaceManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.ID == "" || manifest.Owner != "00000002" || len(manifest.Images) != 1 ||
		len(manifest.Titles) != 1 || manifest.Titles[0].TitleID != "PPSA01547" ||
		manifest.Images[0].Account != "0011223344556677" {
		t.Fatalf("workspace manifest = %#v", manifest)
	}
	manager.mu.Lock()
	sessionCleared := manager.session == nil
	manager.mu.Unlock()
	if !sessionCleared {
		t.Fatal("download session was not released after import")
	}
	manager.mu.Lock()
	downloadDir := manager.lastDownloadDir
	manager.mu.Unlock()
	if downloadDir == "" {
		t.Fatal("download directory was not retained")
	}
	relativeDownload, relErr := filepath.Rel(filepath.Join(dataDir, "ps5-backups"), downloadDir)
	if relErr != nil {
		t.Fatal(relErr)
	}
	downloadParts := strings.Split(filepath.ToSlash(relativeDownload), "/")
	if len(downloadParts) != 4 || downloadParts[0] != "ps5" || downloadParts[1] != "00000002" || downloadParts[2] != "PPSA01547" ||
		!regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`).MatchString(downloadParts[3]) {
		t.Fatalf("download backup layout = %q", relativeDownload)
	}
	raw, err := os.ReadFile(filepath.Join(downloadDir, "download.json"))
	if err != nil {
		t.Fatal(err)
	}
	var record ps5DownloadRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if record.Schema != 1 || record.Owner != "00000002" || len(record.Entries) != 1 ||
		len(record.Files) != 1 || len(record.FinalHeaders) != 1 ||
		!record.Raw || record.ModuleID != "" || record.ModuleName != "" ||
		record.Workspace != "local/workspace" || len(record.DetectedTitles) != 1 {
		t.Fatalf("download record = %#v", record)
	}
	if len(record.Registries) != 1 || record.Registries[0].UserID != "00000002" ||
		record.Registries[0].Hex != "66616b652d7265676973747279" {
		t.Fatalf("download registries = %#v", record.Registries)
	}
	if record.Files[0].EntryID != 7 || record.Files[0].Local != "files/7-0-sdimg_fake" ||
		!record.Files[0].Image || record.Files[0].SHA256 == "" {
		t.Fatalf("download file record = %#v", record.Files[0])
	}
	if _, err := os.Stat(filepath.Join(downloadDir, filepath.FromSlash(record.Files[0].Local))); err != nil {
		t.Fatalf("downloaded file missing: %v", err)
	}
}

func TestDownloadStageStateMapping(t *testing.T) {
	cases := map[string]string{
		ps5.TransferStageChecking:    transferStateDownloadChecking,
		ps5.TransferStageConnecting:  transferStateDownloadConnecting,
		ps5.TransferStageNeedPower:   transferStateDownloadNeedPower,
		ps5.TransferStageReadingList: "",
	}
	for stage, want := range cases {
		if got := downloadStageState(stage); got != want {
			t.Fatalf("downloadStageState(%q) = %q, want %q", stage, got, want)
		}
	}
}
