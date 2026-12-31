package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"xcsavebeta/ps5"
)

func TestRememberedPS5SurvivesRestartAndOfflineAndForgetKeepsBackups(t *testing.T) {
	dir := t.TempDir()
	id := "001122334455"
	fw := "01020304"
	m := &ps5PairingManager{dataDir: dir}
	if err := m.savePrefix(id, fw, bytes.Repeat([]byte{7}, 32)); err != nil {
		t.Fatal(err)
	}
	if err := m.rememberConsole(ps5.Console{HostID: id, Host: "192.168.1.5", Firmware: fw, Name: "Living room"}); err != nil {
		t.Fatal(err)
	}
	restarted := &ps5PairingManager{dataDir: dir}
	rows := restarted.mergeRemembered(nil)
	if len(rows) != 1 || !rows[0].Remembered || rows[0].Online || !restarted.available(id, fw) {
		t.Fatalf("lost offline pairing: %+v", rows)
	}
	rows[0].Host = "192.168.1.9"
	rows = restarted.mergeRemembered(rows)
	if !rows[0].Online {
		t.Fatal("discovered console must be online")
	}
	if got := restarted.mergeRemembered(nil)[0].Host; got != "192.168.1.9" {
		t.Fatal("address not updated", got)
	}
	backup := filepath.Join(ps5ConsoleDirectory(dir, id), "backup.zip")
	os.WriteFile(backup, []byte("backup"), 0600)
	desktop := &Desktop{ps5pair: restarted, ps5transfer: &ps5TransferManager{status: PS5TransferStatus{State: "ready"}}}
	if err := desktop.ForgetPS5Pairing(id); err != nil {
		t.Fatal(err)
	}
	if desktop.ps5transfer.currentStatus().State == "ready" {
		t.Fatal("forgotten console left a usable catalog")
	}
	if restarted.available(id, fw) || len(restarted.mergeRemembered(nil)) != 0 {
		t.Fatal("forgotten console retained")
	}
	if data, err := os.ReadFile(backup); err != nil || string(data) != "backup" {
		t.Fatal("backup removed")
	}
	if err := restarted.forgetConsole("../escape"); err == nil {
		t.Fatal("invalid host accepted")
	}
}
