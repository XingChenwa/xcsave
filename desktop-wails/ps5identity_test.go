package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"xcsavebeta/sfo"
)

func TestTargetSFOAccountPreservesOtherFields(t *testing.T) {
	raw := buildTestParamSFO(map[string][]byte{"TITLE": []byte("Target Game"), "TITLE_ID": []byte("PPSA09999"), "PRIVATE_DATA": {1, 2, 3, 0}})
	updated, err := sfoWithTargetAccount(raw, "fedcba9876543210")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := sfo.Parse(updated)
	original, _ := sfo.Parse(raw)
	if err != nil || parsed.String("TITLE") != "Target Game" || !bytes.Equal(parsed.Bytes("PRIVATE_DATA"), original.Bytes("PRIVATE_DATA")) || binary.LittleEndian.Uint64(parsed.Bytes("ACCOUNT_ID")) != 0xfedcba9876543210 {
		t.Fatal("target fields or account changed unexpectedly", err)
	}
	again, err := sfoWithTargetAccount(updated, "fedcba9876543210")
	if err != nil || !bytes.Equal(updated, again) {
		t.Fatal("unchanged identity rewrites the slot", err)
	}
	for _, invalid := range []string{"0000000000000000", "126a48d9", "not-a-psn-id"} {
		if _, err := sfoWithTargetAccount(raw, invalid); err == nil {
			t.Fatal("invalid target account accepted")
		}
	}
}

func TestReplacementTargetAccountDetectionAndManualFallback(t *testing.T) {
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
	info, err := d.PS5ReplacementIdentity(m.ID)
	if err != nil || info.Account != f.Account || info.Source != "PS5 用户目录" {
		t.Fatal(info, err)
	}
	before, _ := os.ReadFile(filepath.Join(f.WorkspaceDir, rawWorkspaceManifestName))
	if _, err = d.SetPS5ReplacementAccount(m.ID, "9999999999999999"); err == nil {
		t.Fatal("different target user accepted")
	}
	after, _ := os.ReadFile(filepath.Join(f.WorkspaceDir, rawWorkspaceManifestName))
	if !bytes.Equal(before, after) {
		t.Fatal("rejected identity modified the workspace")
	}
	db, err := sql.Open("sqlite", f.MetadataPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE user_info_tbl SET account_id=0"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	sfoPath := filepath.Join(f.WorkspaceDir, m.Images[0].Prefix, m.Images[0].Leaf, "sce_sys", "param.sfo")
	if err = os.WriteFile(sfoPath, buildTestParamSFO(map[string][]byte{"TITLE": []byte("Target Game"), "TITLE_ID": []byte(f.TitleID), "ACCOUNT_ID": make([]byte, 8)}), 0600); err != nil {
		t.Fatal(err)
	}
	info, err = d.PS5ReplacementIdentity(m.ID)
	if err != nil || info.Account != "" {
		t.Fatal("unknown user must require manual ID", info, err)
	}
	if _, err = d.SetPS5ReplacementAccount(m.ID, f.Account); err != nil {
		t.Fatal(err)
	}
	if _, err = d.SetPS5ReplacementAccount(m.ID, "9999999999999999"); err != nil {
		t.Fatal("manual input cannot be corrected", err)
	}
	if _, err = d.SetPS5ReplacementAccount(m.ID, f.Account); err != nil {
		t.Fatal(err)
	}
	link, err := loadPS5UploadLinkage(f.WorkspaceDir, f.DataDir)
	if err != nil || link.Account != f.Account || link.MetadataPath == f.MetadataPath {
		t.Fatal("manual fallback not used by real upload preparation", link.Account, err)
	}
	original, err := metadataAccount(f.MetadataPath, f.Owner)
	if err != nil || original != "" {
		t.Fatal("original console metadata was modified", original, err)
	}
	parsed, err := sfo.ReadFile(sfoPath)
	if err != nil || parsed.AccountID() == "" {
		t.Fatal("target SFO was not completed", err)
	}
	local := m
	local.LocalOnly = true
	if _, err = replacementRecord(local); err == nil {
		t.Fatal("an import can masquerade as its target console")
	}
}
