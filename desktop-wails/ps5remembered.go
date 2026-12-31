package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"xcsavebeta/ps5"
)

// Device metadata is separate from credentials and backups. Offline discovery
// never expires a pairing or removes the saved console.
func (m *ps5PairingManager) rememberConsole(console ps5.Console) error {
	console.HostID = strings.ToLower(console.HostID)
	if !pairingManagerHostIDPattern.MatchString(console.HostID) {
		return fmt.Errorf("PS5 身份无效")
	}
	dir := ps5ConsoleDirectory(m.dataDir, console.HostID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	console.Remembered = true
	console.Online = false
	data, err := json.Marshal(console)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "remembered.json")
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (m *ps5PairingManager) mergeRemembered(found []ps5.Console) []ps5.Console {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := append([]ps5.Console(nil), found...)
	seen := map[string]bool{}
	for i := range result {
		console := &result[i]
		console.HostID = strings.ToLower(console.HostID)
		console.Online = true
		seen[console.HostID] = true
		if m.available(console.HostID, console.Firmware) {
			console.Remembered = true
			if err := m.rememberConsole(*console); err != nil {
				m.logs.failure("pair", "记住主机信息", err)
			}
		}
	}
	paths, _ := filepath.Glob(filepath.Join(m.dataDir, "ps5", "consoles", "*", "remembered.json"))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var console ps5.Console
		if json.Unmarshal(data, &console) != nil || !pairingManagerHostIDPattern.MatchString(console.HostID) || seen[console.HostID] {
			continue
		}
		console.Remembered = true
		console.Online = false
		result = append(result, console)
	}
	return result
}

func (m *ps5PairingManager) forgetConsole(hostID string) error {
	hostID = strings.ToLower(strings.TrimSpace(hostID))
	if !pairingManagerHostIDPattern.MatchString(hostID) {
		return fmt.Errorf("PS5 身份无效")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run != nil {
		return fmt.Errorf("请先完成或取消当前配对")
	}
	dir := ps5ConsoleDirectory(m.dataDir, hostID)
	paths, err := filepath.Glob(filepath.Join(dir, "pairing-*.bin"))
	if err != nil {
		return err
	}
	paths = append(paths, filepath.Join(dir, "remembered.json"))
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if m.status.HostID == hostID {
		m.status = PS5PairingStatus{State: pairingStateIdle, SourceName: ps5.PairingSourceName}
	}
	return nil
}

// ForgetPS5Pairing removes only local pairing credentials and remembered-device
// metadata after an explicit user action. Existing backups are retained.
func (d *Desktop) ForgetPS5Pairing(hostID string) error {
	d.ps5transfer.mu.Lock()
	if d.ps5transfer.run != nil || d.ps5transfer.uploadRun != nil || d.ps5transfer.libraryBusy {
		d.ps5transfer.mu.Unlock()
		return fmt.Errorf("请先完成或取消当前传输")
	}
	if err := d.ps5pair.forgetConsole(hostID); err != nil {
		d.ps5transfer.mu.Unlock()
		return err
	}
	session, cancel := d.ps5transfer.clearSessionLocked()
	d.ps5transfer.status = PS5TransferStatus{State: transferStateIdle}
	d.ps5transfer.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if session != nil {
		session.Close()
	}
	return nil
}
