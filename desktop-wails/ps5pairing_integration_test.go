package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xcsavebeta/ps5"
)

func TestPS5PairingManagerWithFakeSaveServiceAndConsole(t *testing.T) {
	workerKey := strings.Repeat("w", 32)
	installationID := "install-e2e"
	dtKeys := append(append(
		bytes.Repeat([]byte{0xa1}, 16),
		bytes.Repeat([]byte{0xb2}, 16)...),
		append(bytes.Repeat([]byte{0xc3}, 4), bytes.Repeat([]byte{0xd4}, 4)...)...)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Worker-Key") != workerKey || r.Header.Get("X-Installation-Id") != installationID {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/jobs":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, `{"message":"bad multipart"}`, http.StatusBadRequest)
				return
			}
			if r.FormValue("operation") != "ppr_derive" || r.FormValue("platform") != "ps5" {
				http.Error(w, `{"message":"unexpected job"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"job_id":"pair-e2e","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/pair-e2e":
			_, _ = w.Write([]byte(`{"status":"done"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/pair-e2e/result":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"key1":   hex.EncodeToString(dtKeys[0:16]),
				"key2":   hex.EncodeToString(dtKeys[16:32]),
				"nonce1": hex.EncodeToString(dtKeys[32:36]),
				"nonce2": hex.EncodeToString(dtKeys[36:40]),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer service.Close()

	garlic := &garlicClient{
		httpClient:     service.Client(),
		baseURL:        service.URL,
		dataDir:        t.TempDir(),
		version:        "test",
		workerKey:      workerKey,
		installationID: installationID,
	}
	manager := &ps5PairingManager{
		garlic:        garlic,
		dataDir:       t.TempDir(),
		status:        PS5PairingStatus{State: pairingStateIdle},
		commandPort:   freePairingTCPPort(t),
		discoveryPort: freePairingUDPPort(t),
	}
	hostID := "aabbccddeeff"
	firmware := "14220000"
	if _, err := manager.start("127.0.0.1", hostID, firmware, "14.22", "PS5-385"); err != nil {
		t.Fatalf("start pairing: %v", err)
	}
	defer manager.cancel()
	deadline := time.Now().Add(5 * time.Second)
	for manager.currentStatus().State != ps5.PairStageWaiting {
		if time.Now().After(deadline) {
			t.Fatalf("pairing did not wait for console: %#v", manager.currentStatus())
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Exercise the desktop path with a named console. A direct Pair test
	// would not catch echoing the console name as the PC's source name.
	probe, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: manager.discoveryPort})
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err := probe.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := probe.Write([]byte("SRCH * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	n, err := probe.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	waiting := manager.currentStatus()
	if waiting.Name != "PS5-385" || waiting.SourceName != "xcsaveps5 Pairing" || !strings.Contains(waiting.Message, waiting.SourceName) {
		t.Fatalf("pairing instructions do not match the source: %+v", waiting)
	}
	reply := string(buf[:n])
	if !strings.Contains(reply, "\nhost-name:"+waiting.SourceName+"\n") || strings.Contains(reply, "PS5-385") {
		t.Fatalf("incorrect name in discovery response: %q", reply)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client, err := ps5.DialDT(ctx, "127.0.0.1", manager.commandPort, func(context.Context, []byte, []byte) ([]byte, error) {
		return append([]byte(nil), dtKeys...), nil
	})
	if err != nil {
		t.Fatalf("dial fake PS5 DT: %v", err)
	}
	defer client.Close()
	prefix := bytes.Repeat([]byte{0x6c}, 32)
	hostIDBytes, _ := hex.DecodeString(hostID)
	body := make([]byte, 88)
	copy(body[:32], prefix)
	copy(body[32:38], hostIDBytes)
	header := make([]byte, 16)
	header[0] = 0x91
	header[1] = 1
	binary.LittleEndian.PutUint16(header[2:4], 0x130)
	binary.LittleEndian.PutUint64(header[8:16], 88)
	if err := client.Send(ctx, header); err != nil {
		t.Fatal(err)
	}
	if err := client.Send(ctx, body); err != nil {
		t.Fatal(err)
	}

	deadline = time.Now().Add(8 * time.Second)
	for {
		status := manager.currentStatus()
		if status.State == ps5.PairStagePaired {
			if !status.PrefixSaved {
				t.Fatalf("paired without prefixSaved: %#v", status)
			}
			break
		}
		if status.State == pairingStateFailed {
			t.Fatalf("pairing failed: %#v", status)
		}
		if time.Now().After(deadline) {
			t.Fatalf("pairing did not complete: %#v", status)
		}
		time.Sleep(30 * time.Millisecond)
	}
	path := filepath.Join(manager.dataDir, "ps5", "consoles", hostID, "pairing-"+firmware+".bin")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved pairing prefix: %v", err)
	}
	if !bytes.Equal(saved, prefix) {
		t.Fatalf("saved prefix = %x, want %x", saved, prefix)
	}
}
