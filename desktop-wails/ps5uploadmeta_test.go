package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func changeTestUploadCatalog(t *testing.T, catalog, statement string) {
	t.Helper()
	db, err := sql.Open("sqlite", catalog)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func TestUploadCatalogSelectsSaveDirectoryForPreviewAndReturn(t *testing.T) {
	f := newRawUploadFixture(t)
	record := readScopedRecord(t, f.DownloadDir)
	// The catalogue's title can be an alias. Keep the row for this user's
	// downloaded directory, never the row whose display ID happens to match.
	changeTestUploadCatalog(t, f.MetadataPath, `
        UPDATE users_savedata_tbl SET title_id='PPSA00002', path_to_title_id=lower(path_to_title_id);
        INSERT INTO users_savedata_tbl SELECT user_id, upper(path_to_title_id), 'PPSA88888', 22, 0, 1, 1, 0, 1 FROM users_savedata_tbl;
        INSERT INTO users_savedata_tbl VALUES (99,'PPSA00002','PPSA01547',44,0,1,1,0,1);`)
	original, err := os.ReadFile(f.MetadataPath)
	if err != nil {
		t.Fatal(err)
	}
	manager := testTransferManager(t, f.DataDir)
	preview, err := manager.prepareUpload(f.WorkspaceDir)
	if err != nil || len(preview.ChangedImages) != 1 || !preview.BackupVerified {
		t.Fatalf("preview: %v", err)
	}
	filtered := filepath.Join(t.TempDir(), "metadata.db")
	totals := ps5UploadOriginalTotals(record)
	totals.EntrySizes[record.Entries[0].ID] += 1024
	totals.TitleSizes[f.TitleID] += 1024
	account, err := filterPS5UploadMetadata(f.MetadataPath, filtered, record, totals)
	if err != nil || account != f.Account {
		t.Fatalf("filtered metadata: %v", err)
	}
	db, err := sql.Open("sqlite", filtered)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	var title, key string
	var actual int64
	if err := db.QueryRow("SELECT COUNT(*), title_id, UPPER(path_to_title_id), size FROM users_savedata_tbl").Scan(&count, &title, &key, &actual); err != nil {
		t.Fatal(err)
	}
	if count != 1 || title != "PPSA00002" || key != f.TitleID || actual != totals.TitleSizes[f.TitleID] {
		t.Fatal("wrong save row or size in filtered copy")
	}
	if now, err := os.ReadFile(f.MetadataPath); err != nil || !bytes.Equal(now, original) {
		t.Fatal("original metadata modified")
	}
}

func TestUploadCatalogDiagnostics(t *testing.T) {
	for _, tt := range []struct{ name, statement, want string }{
		{"missing", "DELETE FROM users_savedata_tbl", "没有找到"},
		{"different-user", "UPDATE users_savedata_tbl SET user_id=1", "没有找到"},
		{"duplicate", "INSERT INTO users_savedata_tbl SELECT * FROM users_savedata_tbl", "2 条"},
		{"size", "UPDATE users_savedata_tbl SET size=1234", "1234 字节"},
		{"invalid-size", "UPDATE users_savedata_tbl SET size=NULL", "大小无效"},
		{"directory-size", "UPDATE dir_entry_info_tbl SET actual_size=123", "目录条目"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRawUploadFixture(t)
			changeTestUploadCatalog(t, f.MetadataPath, tt.statement)
			_, err := loadPS5UploadLinkage(f.WorkspaceDir, f.DataDir)
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), f.TitleID) {
				t.Fatalf("want title and %q, got %v", tt.want, err)
			}
			if tt.name == "size" && !strings.Contains(err.Error(), "4096 字节") {
				t.Fatal("missing byte total from backup")
			}
		})
	}
}

func TestUploadCatalogLegacyTitleKey(t *testing.T) {
	for _, sqlText := range []string{
		"ALTER TABLE users_savedata_tbl DROP COLUMN path_to_title_id",
		"UPDATE users_savedata_tbl SET path_to_title_id='',title_id=lower(title_id)",
	} {
		f := newRawUploadFixture(t)
		changeTestUploadCatalog(t, f.MetadataPath, sqlText)
		record := readScopedRecord(t, f.DownloadDir)
		if _, err := filterPS5UploadMetadata(f.MetadataPath, filepath.Join(t.TempDir(), "metadata.db"), record, ps5UploadOriginalTotals(record)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReturnDiagnosticIsSafeAndBoundToFailure(t *testing.T) {
	f := newRawUploadFixture(t)
	changeTestUploadCatalog(t, f.MetadataPath, "UPDATE users_savedata_tbl SET size=1234")
	record := readScopedRecord(t, f.DownloadDir)
	record.DecryptScope = decryptGame
	if err := record.writeManifest(f.DownloadDir); err != nil {
		t.Fatal(err)
	}
	d := &Desktop{ps5transfer: testTransferManager(t, f.DataDir), logs: newClientLog(f.DataDir)}
	d.ps5transfer.logs = d.logs
	if err := d.SetSaveLogs(true); err != nil {
		t.Fatal(err)
	}
	_, err := d.ps5transfer.prepareUpload(f.WorkspaceDir)
	if err == nil || !strings.Contains(err.Error(), "诊断编号") {
		t.Fatalf("no report: %v", err)
	}
	entries := newClientLog(f.DataDir).snapshot(0).Entries
	if len(entries) == 0 || entries[len(entries)-1].Source != "return" {
		t.Fatalf("missing saved diagnostic: %v", entries)
	}
	log := []byte(entries[len(entries)-1].Detail)
	var diag returnDiagnostic
	if err = json.Unmarshal(log, &diag); err != nil {
		t.Fatal(err)
	}
	if diag.Rows != 1 || diag.Files != 1 || diag.Stage != "preview" || diag.Scope != decryptGame || diag.Reason != "title_size" || diag.Actual != 1234 || diag.Expected != 4096 || diag.Title != f.TitleID {
		t.Fatal(diag)
	}
	if diag.TitleImages != 1 || diag.SelectedImages != 1 || diag.SelectedBytes != 4096 || diag.ImageBytes != 4096 || diag.IDRows == nil || *diag.IDRows != 1 || diag.DirectoryRows == nil || *diag.DirectoryRows != 1 {
		t.Fatal("incomplete diagnostic", diag)
	}
	for _, secret := range []string{f.Account, f.Owner, f.Leaf, "127.0.0.1", "aabbccddeeff", "Target User", f.DataDir, "@example.com"} {
		if strings.Contains(string(log), secret) {
			t.Fatal("sensitive value in diagnostic")
		}
	}
	if _, err = d.PS5ReturnDiagnostic("wrong"); err == nil {
		t.Fatal("unrelated report returned")
	}
	copied, err := d.PS5ReturnDiagnostic(diag.ID)
	if err != nil || copied != strings.TrimSpace(string(log)) {
		t.Fatal("copied report did not match")
	}
	if err := d.ClearClientLogs(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PS5ReturnDiagnostic(diag.ID); err == nil {
		t.Fatal("clear kept old report")
	}
	if err := d.SetSaveLogs(false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ps5transfer.prepareUpload(f.WorkspaceDir); err == nil {
		t.Fatal("bad metadata accepted")
	}
	if _, err := os.Stat(filepath.Join(f.DataDir, "logs", logFilename)); !os.IsNotExist(err) {
		t.Fatal("return bypassed opt-out", err)
	}
	if _, err := os.Stat(filepath.Join(f.DataDir, "logs", "ps5-return.jsonl")); !os.IsNotExist(err) {
		t.Fatal("legacy diagnostic file written", err)
	}
}

func TestReturnReportUsesWholeGameAndKeepsSlotSeparate(t *testing.T) {
	r := ps5DownloadRecord{DecryptScope: decryptSlot, SelectedImage: "selected", Entries: []PS5TransferSave{
		{ID: 1, TitleID: "PPSA22222"}, {ID: 2, TitleID: "PPSA11111"},
	}, Files: []ps5DownloadFileRecord{
		{EntryID: 1, Image: true, Size: 100, Local: "other"},
		{EntryID: 2, Image: true, Size: 20, Local: "selected"},
		{EntryID: 2, Image: true, Size: 30, Local: "sibling"},
		{EntryID: 2, Image: false, Size: 5, Local: "sidecar"},
	}}
	d := returnDiagnostic{Title: "PPSA11111"}
	d.countImages(r)
	if d.SelectedBytes != 20 || d.ImageBytes != 50 || d.TitleImages != 2 || d.SelectedImages != 1 || ps5UploadOriginalTotals(r).TitleSizes[d.Title] != 55 {
		t.Fatal(d)
	}
}
