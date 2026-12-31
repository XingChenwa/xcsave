package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"xcsavebeta/ps5"
	"xcsavebeta/rawps5"
)

func rawUploadHeader(entryID int64, remotePath string, size int64, final bool) []byte {
	header := make([]byte, ps5UploadFileHeaderSize)
	binary.LittleEndian.PutUint32(header[0:4], 0x35504647)
	binary.LittleEndian.PutUint32(header[4:8], uint32(entryID))
	if final {
		header[274] = 1
		return header
	}
	binary.LittleEndian.PutUint64(header[240:248], uint64(size))
	copy(header[276:1300], []byte(remotePath))
	return header
}

func rawUploadSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func rawUploadWriteZip(t *testing.T, path string, members map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(members))
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(members[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rawUploadReadZip(t *testing.T, path string) map[string][]byte {
	t.Helper()
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	result := make(map[string][]byte)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		stream, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(stream)
		_ = stream.Close()
		if err != nil {
			t.Fatal(err)
		}
		result[entry.Name] = data
	}
	return result
}

func writeZipWithOneLargeMember(t *testing.T, path, memberName string, data []byte) error {
	t.Helper()
	rawUploadWriteZip(t, path, map[string][]byte{memberName: data})
	return nil
}

func rawUploadMetadataDB(t *testing.T, path, account, owner, title, entryPath string, totalSize int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	accountValue, err := strconv.ParseUint(account, 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	ownerValue, err := strconv.ParseUint(owner, 16, 32)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE user_info_tbl(user_id INTEGER, user_name TEXT, trophy_sync INTEGER, account_id INTEGER, login_id TEXT, online_id TEXT, avatar TEXT, npenv TEXT, online_user INTEGER, target_owner INTEGER, target_user_id INTEGER, uuid TEXT, savedata_auto_upload INTEGER, savedata_auto_sync INTEGER)`,
		`CREATE TABLE dir_entry_info_tbl(id INTEGER, path TEXT, partition INTEGER, target_type INTEGER, target_subtype INTEGER, title_id TEXT, content_id TEXT, actual_size INTEGER, transfer_size INTEGER, required_size INTEGER, required_zone_size INTEGER)`,
		`CREATE TABLE users_savedata_tbl(user_id INTEGER, title_id TEXT, path_to_title_id TEXT, size INTEGER, bu_size INTEGER, format_type INTEGER, upload_setting INTEGER, already_exists INTEGER, last_modified_time INTEGER)`,
		`CREATE TABLE app_info_tbl(title_id TEXT, title_name TEXT)`,
		`CREATE TABLE app_service_ac_tbl(id INTEGER)`,
		`CREATE TABLE app_service_fgc_tbl(id INTEGER)`,
		`CREATE TABLE capture_info_tbl(id INTEGER)`,
		`CREATE TABLE device_info_tbl(id INTEGER)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(
		`INSERT INTO user_info_tbl VALUES (?, 'Target User', 0, ?, 'target@example.com', 'TargetUser', '/avatar', 'old', 0, 0, 7, 'target-uuid', 0, 0)`,
		int64(ownerValue), int64(accountValue),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO dir_entry_info_tbl VALUES (7, ?, 1, 3, 0, '', '', ?, ?, ?, 0)`,
		entryPath, totalSize, totalSize, totalSize,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO users_savedata_tbl VALUES (?, ?, ?, ?, 0, 1, 1, 0, 1)`,
		int64(ownerValue), title, title, totalSize,
	); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO app_info_tbl VALUES ('PPSA01547', 'Grand Theft Auto VI')`,
		`INSERT INTO app_service_ac_tbl VALUES (1)`,
		`INSERT INTO app_service_fgc_tbl VALUES (1)`,
		`INSERT INTO capture_info_tbl VALUES (1)`,
		`INSERT INTO device_info_tbl VALUES (1)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

type rawUploadFixture struct {
	DataDir      string
	DownloadDir  string
	PackPath     string
	WorkspaceDir string
	MetadataPath string
	Account      string
	Owner        string
	TitleID      string
	EntryPath    string
	Leaf         string
	OriginalData []byte
	EditedData   []byte
}

func newRawUploadFixture(t *testing.T) rawUploadFixture {
	t.Helper()
	const (
		hostID    = "aabbccddeeff"
		owner     = "126a48d9"
		titleID   = "PPSA01547"
		entryPath = "/user/home/126a48d9/savedata_prospero/PPSA01547/"
		account   = "1122334455667788"
		entryID   = int64(7)
		leaf      = "sdimg_SAVEDATASARC0000"
	)
	dataDir := filepath.Join(t.TempDir(), "appdata")
	writeTestPairingPrefix(t, dataDir)
	downloadDir := filepath.Join(dataDir, "ps5-backups", "ps5", owner, titleID, "20260101-000000")
	packPath := filepath.Join(downloadDir, "local", "imported.zip")
	workspaceDir := filepath.Join(downloadDir, "local", "workspace")
	metadataPath := filepath.Join(downloadDir, "metadata.db")
	rawContent := bytes.Repeat([]byte{0x11}, 4096)
	originalData := []byte("raw-original-slot")
	editedData := []byte("raw-edited-slot")

	relative := "files/7-0-" + leaf
	rawPath := filepath.Join(downloadDir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(rawPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rawPath, rawContent, 0o600); err != nil {
		t.Fatal(err)
	}
	header := rawUploadHeader(entryID, entryPath+leaf, int64(len(rawContent)), false)
	finalHeader := rawUploadHeader(entryID, "", 0, true)
	record := ps5DownloadRecord{
		Schema:    1,
		CreatedAt: 1,
		Host:      "127.0.0.1",
		HostID:    hostID,
		Name:      "Test PS5",
		Firmware:  "14220000",
		Version:   "14.22",
		Raw:       true,
		Workspace: "local/workspace",
		Owner:     owner,
		OwnerName: "Target User",
		Entries: []PS5TransferSave{{
			ID: entryID, Path: entryPath, TitleID: titleID, TitleName: "Grand Theft Auto VI", Owner: owner, Size: int64(len(rawContent)),
		}},
		Files: []ps5DownloadFileRecord{{
			EntryID: entryID, RemotePath: entryPath + leaf, Local: relative, Size: int64(len(rawContent)),
			SHA256: rawUploadSHA(rawContent), Header: hex.EncodeToString(header), Image: true,
		}},
		FinalHeaders: []ps5DownloadFinalHeader{{EntryID: entryID, Header: hex.EncodeToString(finalHeader)}},
		Registries:   []ps5DownloadRegistry{{UserID: owner, Hex: "010203"}},
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadDir, "download.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	rawUploadMetadataDB(t, metadataPath, account, owner, titleID, entryPath, int64(len(rawContent)))
	sfo := buildTestParamSFO(map[string][]byte{
		"TITLE":              append([]byte("Grand Theft Auto VI"), 0),
		"TITLE_ID":           append([]byte(titleID), 0),
		"ACCOUNT_ID":         {0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88},
		"SAVEDATA_DIRECTORY": append([]byte("PPSA01547"), 0),
	})
	rawUploadWriteZip(t, packPath, map[string][]byte{
		"image-000/" + leaf + "/sce_sys/param.sfo": sfo,
		"image-000/" + leaf + "/saves/SARC0000":    originalData,
	})
	if err := os.MkdirAll(workspaceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := rawps5.ExtractPack(packPath, workspaceDir); err != nil {
		t.Fatal(err)
	}
	manifest := RawWorkspaceManifest{
		Schema: 1, ID: "ws-upload-test", CreatedAt: 1, Host: "127.0.0.1", HostID: hostID,
		Firmware: "14220000", Owner: owner, OwnerName: "Target User",
		DownloadDir: downloadDir, WorkspaceDir: workspaceDir, PackPath: packPath,
		Images: []RawWorkspaceImage{{
			Index: 0, Prefix: "image-000", Leaf: leaf, EntryID: entryID,
			TitleID: titleID, Title: "Grand Theft Auto VI", Account: account,
		}},
		Titles: []RawWorkspaceTitle{{TitleID: titleID, Name: "Grand Theft Auto VI", SaveCount: 1, ImageCount: 1}},
	}
	if err := writeRawWorkspaceManifest(workspaceDir, manifest); err != nil {
		t.Fatal(err)
	}
	editedPath := filepath.Join(workspaceDir, "image-000", leaf, "saves", "SARC0000")
	if err := os.WriteFile(editedPath, editedData, 0o600); err != nil {
		t.Fatal(err)
	}
	return rawUploadFixture{
		DataDir: dataDir, DownloadDir: downloadDir, PackPath: packPath, WorkspaceDir: workspaceDir,
		MetadataPath: metadataPath, Account: account, Owner: owner, TitleID: titleID,
		EntryPath: entryPath, Leaf: leaf, OriginalData: originalData, EditedData: editedData,
	}
}

func TestRawPS5UploadPreviewAndReturn(t *testing.T) {
	for _, verify := range []bool{false, true} {
		name := "without-extra-verification"
		if verify {
			name = "with-extra-verification"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newRawUploadFixture(t)
			manager := testTransferManager(t, fixture.DataDir)
			manager.moduleCatalog = nil
			manager.moduleManifest = nil
			manager.garlic = &garlicClient{
				dataDir:        t.TempDir(),
				workerKey:      strings.Repeat("w", 32),
				installationID: "upload-test",
			}
			var encryptedInput []byte
			manager.encryptImage = func(_ context.Context, workspacePath, resultPath, account string, _ func(garlicFileJobProgress)) error {
				if account != fixture.Account {
					t.Fatalf("encrypt account = %q, want %q", account, fixture.Account)
				}
				members := rawUploadReadZip(t, workspacePath)
				encryptedInput = append([]byte(nil), members[fixture.Leaf+"/saves/SARC0000"]...)
				return writeZipWithOneLargeMember(t, resultPath, fixture.Leaf, bytes.Repeat([]byte{0x5a}, 4096))
			}
			verified := 0
			manager.verifyUploadJob = func(context.Context, string, string, string, string) error {
				verified++
				return nil
			}
			uploaded := false
			manager.uploadSource = func(_ context.Context, _ ps5.UploadSourceConfig, _ ps5.DeriveKeys, payload ps5.UploadSourcePayload, report ps5.UploadSourceProgressFunc) error {
				uploaded = true
				if len(payload.Metadata) == 0 || len(payload.Entries) == 0 {
					t.Fatalf("empty upload payload: %#v", payload)
				}
				if report != nil {
					report(ps5.UploadSourceProgress{Stage: "complete", FilesDone: 1, FilesTotal: 1, BytesDone: 1, BytesTotal: 1})
				}
				return nil
			}

			preview, err := manager.prepareUpload(fixture.WorkspaceDir)
			if err != nil {
				t.Fatalf("prepare upload: %v", err)
			}
			if len(preview.ChangedImages) != 1 || preview.ChangedImages[0].Prefix != "image-000" ||
				preview.ChangedImages[0].Name != fixture.Leaf || preview.TotalImages != 1 ||
				!preview.BackupVerified || preview.ModuleID != "" || preview.ConfirmationToken == "" {
				t.Fatalf("preview = %#v", preview)
			}
			status, err := manager.startUpload(fixture.WorkspaceDir, preview.ConfirmationToken, verify)
			if err != nil {
				t.Fatalf("start upload: %v", err)
			}
			if status.State == "" {
				t.Fatalf("initial upload status = %#v", status)
			}
			deadline := time.Now().Add(15 * time.Second)
			for {
				current := manager.currentUploadStatus()
				if current.State == transferStateUploadComplete || current.State == transferStateFailed {
					if current.State != transferStateUploadComplete {
						t.Fatalf("upload failed: %#v", current)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("upload did not complete: %#v", current)
				}
				time.Sleep(20 * time.Millisecond)
			}
			if !uploaded {
				t.Fatal("upload source was not served")
			}
			if string(encryptedInput) != string(fixture.EditedData) {
				t.Fatalf("upload workspace content = %q, want %q", encryptedInput, fixture.EditedData)
			}
			expected := 0
			if verify {
				expected = 1
			}
			if verified != expected {
				t.Fatal("optional verification calls", verified, expected)
			}
		})
	}
}
