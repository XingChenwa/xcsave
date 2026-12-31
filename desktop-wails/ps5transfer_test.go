package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xcsavebeta/gamemodule"
	"xcsavebeta/ps5"
)

func testTransferManifest() gamemodule.Manifest {
	return gamemodule.Manifest{
		ID:            "testgame",
		Name:          gamemodule.Localized{Zh: "测试游戏", En: "Test Game"},
		Platforms:     []gamemodule.Platform{gamemodule.PlatformPS5},
		TitleIDs:      []string{"PPSA01547", "PPSA38500", "PPSA29660"},
		SlotPattern:   `^(SARC\d{4}|memory\.dat)$`,
		SlotLabels:    map[string]gamemodule.Localized{"memory.dat": {Zh: "自动保存", En: "Autosave"}},
		AutosaveSlots: []string{"memory.dat"},
	}
}

func testTransferManager(t *testing.T, dataDir string) *ps5TransferManager {
	t.Helper()
	return &ps5TransferManager{
		garlic: &garlicClient{
			dataDir:        t.TempDir(),
			workerKey:      strings.Repeat("w", 32),
			installationID: "transfer-test",
		},
		dataDir:            dataDir,
		backupRootOverride: filepath.Join(dataDir, "ps5-backups"),
		status:             PS5TransferStatus{State: transferStateIdle},
		moduleManifest:     func() (gamemodule.Manifest, error) { return testTransferManifest(), nil },
	}
}

func writeTestPairingPrefix(t *testing.T, dataDir string) [32]byte {
	t.Helper()
	var prefix [32]byte
	copy(prefix[:], []byte("test-pairing-prefix-0123456789ab"))
	path := ps5PairingPrefixPath(dataDir, "aabbccddeeff", "14220000")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, prefix[:], 0o600); err != nil {
		t.Fatal(err)
	}
	return prefix
}

func testMetadataBytes(t *testing.T) []byte {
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
			(7,'/user/home/00000002/savedata_prospero/PPSA01547/',12345,3),
			(8,'/user/home/00000002/savedata_prospero/PPSA01284/',2048,3),
			(9,'/user/home/00000002/savedata_prospero/CUSA00001/',1024,3),
			(10,'/user/home/00000002/savedata_prospero/PPSA99999/',512,3)`,
		`CREATE TABLE users_savedata_tbl(user_id INTEGER,title_id TEXT,title_name TEXT)`,
		`INSERT INTO users_savedata_tbl VALUES (2,'PPSA01547','PPSA01547')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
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

func waitTransferState(t *testing.T, manager *ps5TransferManager, states ...string) PS5TransferStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		status := manager.currentStatus()
		for _, state := range states {
			if status.State == state {
				return status
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("transfer did not reach %v: %#v", states, status)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestPS5TransferRequiresPairingAndService(t *testing.T) {
	manager := testTransferManager(t, t.TempDir())
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err == nil ||
		!strings.Contains(err.Error(), "配对") {
		t.Fatalf("start without pairing = %v", err)
	}
	managerWithoutService := &ps5TransferManager{
		garlic:         &garlicClient{dataDir: t.TempDir()},
		dataDir:        t.TempDir(),
		status:         PS5TransferStatus{State: transferStateIdle},
		moduleManifest: func() (gamemodule.Manifest, error) { return testTransferManifest(), nil },
	}
	if _, err := managerWithoutService.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err == nil ||
		!strings.Contains(err.Error(), "存档服务") {
		t.Fatalf("start without save service = %v", err)
	}
}

func TestPS5TransferReadsAndParsesMetadata(t *testing.T) {
	dataDir := t.TempDir()
	prefix := writeTestPairingPrefix(t, dataDir)
	manager := testTransferManager(t, dataDir)
	metadata := testMetadataBytes(t)
	configs := make(chan ps5.TransferConfig, 1)
	fake := &fakeDownloadSession{metadata: metadata}
	manager.openSession = func(ctx context.Context, cfg ps5.TransferConfig, derive ps5.DeriveKeys, onStage ps5.TransferStage) (ps5DownloadSession, error) {
		if derive == nil {
			t.Error("derive callback missing")
		}
		configs <- cfg
		onStage(ps5.TransferStageNeedPower, "press power")
		return fake, nil
	}
	initial, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5")
	if err != nil {
		t.Fatal(err)
	}
	if initial.State != "preparing" {
		t.Fatalf("initial state = %q", initial.State)
	}
	status := waitTransferState(t, manager, transferStateReady, transferStateFailed)
	if status.State != transferStateReady {
		t.Fatalf("transfer failed: %#v", status)
	}
	if !status.MetadataSaved || len(status.Users) != 1 || len(status.Saves) != 4 {
		t.Fatalf("status = %#v", status)
	}
	if !status.Raw || status.ModuleID != "" || status.ModuleName != "" {
		t.Fatalf("raw/module fields = %#v", status)
	}
	if status.Users[0].ID != "00000002" || status.Users[0].SaveCount != 4 ||
		status.Users[0].Name != "Transfer Tester" {
		t.Fatalf("users = %#v", status.Users)
	}
	if status.Saves[0].TitleID != "PPSA01547" || status.Saves[0].TitleName != "Grand Theft Auto VI" ||
		status.Saves[0].Size != 12345 {
		t.Fatalf("saves = %#v", status.Saves)
	}
	seenTitles := make(map[string]bool)
	for _, save := range status.Saves {
		seenTitles[save.TitleID] = true
	}
	for _, titleID := range []string{"PPSA01547", "PPSA01284", "CUSA00001", "PPSA99999"} {
		if !seenTitles[titleID] {
			t.Fatalf("catalogue missing title %s: %#v", titleID, status.Saves)
		}
	}
	if len(status.OtherTitles) != 0 {
		t.Fatalf("raw catalogue should not put titles into otherTitles: %#v", status.OtherTitles)
	}
	if !strings.Contains(status.Message, "4 个存档（全部游戏）") {
		t.Fatalf("message = %q", status.Message)
	}
	select {
	case cfg := <-configs:
		if cfg.Prefix != prefix || cfg.HostID != "aabbccddeeff" || cfg.Firmware != "14220000" {
			t.Fatalf("transfer config = %#v", cfg)
		}
	case <-time.After(time.Second):
		t.Fatal("transfer config was not passed")
	}
}

func TestPS5TransferCatalogueWorksWithoutModule(t *testing.T) {
	dataDir := t.TempDir()
	writeTestPairingPrefix(t, dataDir)
	metadata := testMetadataBytes(t)

	manager := testTransferManager(t, dataDir)
	manager.moduleManifest = nil
	manager.moduleCatalog = nil
	manager.openSession = func(context.Context, ps5.TransferConfig, ps5.DeriveKeys, ps5.TransferStage) (ps5DownloadSession, error) {
		return &fakeDownloadSession{metadata: metadata}, nil
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	status := waitTransferState(t, manager, transferStateReady, transferStateFailed)
	if status.State != transferStateReady {
		t.Fatalf("transfer failed: %#v", status)
	}
	if !status.Raw || status.ModuleID != "" || status.ModuleName != "" {
		t.Fatalf("raw fields = %#v", status)
	}
	if len(status.Saves) != 4 {
		t.Fatalf("all saves should be listed without a module: %#v", status.Saves)
	}
	if len(status.Users) != 1 || status.Users[0].SaveCount != 4 {
		t.Fatalf("users = %#v", status.Users)
	}
}

func TestPS5TransferCancelAndFailure(t *testing.T) {
	dataDir := t.TempDir()
	writeTestPairingPrefix(t, dataDir)
	blocking := testTransferManager(t, dataDir)
	blocking.openSession = func(context.Context, ps5.TransferConfig, ps5.DeriveKeys, ps5.TransferStage) (ps5DownloadSession, error) {
		return &fakeDownloadSession{blockRead: true}, nil
	}
	if _, err := blocking.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	waitTransferState(t, blocking, ps5.TransferStageReadingList)
	blocking.cancel()
	waitTransferState(t, blocking, transferStateCancelled)

	failing := testTransferManager(t, dataDir)
	failing.openSession = func(context.Context, ps5.TransferConfig, ps5.DeriveKeys, ps5.TransferStage) (ps5DownloadSession, error) {
		return &fakeDownloadSession{readError: errors.New("pairing rejected by PS5")}, nil
	}
	if _, err := failing.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	status := waitTransferState(t, failing, transferStateFailed)
	if !strings.Contains(status.Error, "pairing rejected") {
		t.Fatalf("failure status = %#v", status)
	}
}

func TestMetadataFixtureRoundTrip(t *testing.T) {
	// The test helper writes a real SQLite file; this guards the parser-facing
	// fixture used by the manager test.
	metadata := testMetadataBytes(t)
	if !bytes.HasPrefix(metadata, []byte("SQLite format 3")) {
		t.Fatalf("metadata fixture is not SQLite: %x", metadata[:16])
	}
}
