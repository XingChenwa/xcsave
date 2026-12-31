package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xcsavebeta/ps5"
)

func freePairingTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func freePairingUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func TestPS5PairingManagerRequiresSaveService(t *testing.T) {
	manager := &ps5PairingManager{
		garlic:  &garlicClient{dataDir: t.TempDir()},
		dataDir: t.TempDir(),
		status:  PS5PairingStatus{State: pairingStateIdle},
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "Living Room PS5"); err == nil ||
		!strings.Contains(err.Error(), "存档服务") {
		t.Fatalf("start without save service = %v", err)
	}
	if status := manager.currentStatus(); status.State != pairingStateIdle {
		t.Fatalf("status after rejected start: %#v", status)
	}
}

func TestPS5PairingManagerPersistsPrefix(t *testing.T) {
	manager := &ps5PairingManager{
		dataDir: t.TempDir(),
		status:  PS5PairingStatus{State: pairingStateIdle},
	}
	prefix := bytes.Repeat([]byte{0x42}, 32)
	if err := manager.savePrefix("AABBCCDDEEFF", "14220000", prefix); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(manager.dataDir, "ps5", "consoles", "aabbccddeeff", "pairing-14220000.bin")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved prefix: %v", err)
	}
	if !bytes.Equal(raw, prefix) {
		t.Fatalf("saved prefix = %x", raw)
	}
	if !manager.available("aabbccddeeff", "14220000") {
		t.Fatal("saved prefix was not reported as available")
	}
	if manager.available("aabbccddeeff", "14400000") {
		t.Fatal("prefix for another firmware was reported as available")
	}
}

func TestPS5PairingManagerStartAndCancel(t *testing.T) {
	garlic := &garlicClient{
		dataDir:        t.TempDir(),
		workerKey:      strings.Repeat("w", 32),
		installationID: "install-test",
	}
	manager := &ps5PairingManager{
		garlic:        garlic,
		dataDir:       t.TempDir(),
		status:        PS5PairingStatus{State: pairingStateIdle},
		commandPort:   freePairingTCPPort(t),
		discoveryPort: freePairingUDPPort(t),
	}
	first, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "Living Room PS5")
	if err != nil {
		t.Fatalf("start pairing: %v", err)
	}
	if first.State != ps5.PairStagePreparing {
		t.Fatalf("initial state = %q", first.State)
	}
	deadline := time.Now().Add(3 * time.Second)
	for manager.currentStatus().State != ps5.PairStageWaiting {
		if time.Now().After(deadline) {
			t.Fatalf("pairing did not reach waiting: %#v", manager.currentStatus())
		}
		time.Sleep(30 * time.Millisecond)
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "Living Room PS5"); err == nil {
		t.Fatal("second concurrent pairing started")
	}
	manager.cancel()
	deadline = time.Now().Add(3 * time.Second)
	for {
		status := manager.currentStatus()
		if status.State == pairingStateCancelled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pairing did not cancel: %#v", status)
		}
		time.Sleep(30 * time.Millisecond)
	}
}
