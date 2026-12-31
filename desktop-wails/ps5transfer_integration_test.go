package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"xcsavebeta/ps5"
)

func TestPS5TransferManagerWithFakeSaveServiceAndConsole(t *testing.T) {
	workerKey := strings.Repeat("w", 32)
	installationID := "transfer-e2e"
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
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"job_id":"transfer-e2e","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/transfer-e2e":
			_, _ = w.Write([]byte(`{"status":"done"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/transfer-e2e/result":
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

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	unexpected := errors.New("unexpected transfer request")
	controlPort := freePairingTCPPort(t)
	dataPort := freePairingTCPPort(t)
	discoveryPort := freePairingUDPPort(t)
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: discoveryPort})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buffer := make([]byte, 2048)
		for {
			n, remote, err := udp.ReadFromUDP(buffer)
			if err != nil {
				return
			}
			if n > 0 {
				_, _ = udp.WriteToUDP([]byte("HTTP/1.1 200 Ok\nhost-address:00000000000000000000ffff7f000001\n"), remote)
			}
		}
	}()
	control, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(controlPort))
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	data, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(dataPort))
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	fakeDerive := func(context.Context, []byte, []byte) ([]byte, error) {
		return append([]byte(nil), dtKeys...), nil
	}
	metadata := testMetadataBytes(t)
	handlerErrors := make(chan error, 2)
	go func() {
		conn, err := control.Accept()
		if err != nil {
			handlerErrors <- err
			return
		}
		channel, err := ps5.AcceptDT(ctx, conn, fakeDerive, true)
		if err != nil {
			handlerErrors <- err
			return
		}
		defer channel.Close()
		message, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if message.Command != 0x91 || message.Sub != 1 || len(message.Body) != 88 {
			handlerErrors <- unexpected
			return
		}
		if err := channel.Respond(ctx, 0x91, message.Sub, 0x140, 33, nil); err != nil {
			handlerErrors <- err
			return
		}
		time.Sleep(300 * time.Millisecond)
		if err := channel.Respond(ctx, 0x91, message.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		handlerErrors <- nil
	}()
	go func() {
		conn, err := data.Accept()
		if err != nil {
			handlerErrors <- err
			return
		}
		channel, err := ps5.AcceptDT(ctx, conn, fakeDerive, true)
		if err != nil {
			handlerErrors <- err
			return
		}
		defer channel.Close()
		init, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if init.Command != 0xa0 {
			handlerErrors <- unexpected
			return
		}
		if err := channel.Respond(ctx, 0xa0, init.Sub, 0x140, 0x23, nil); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Respond(ctx, 0xa0, init.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		request, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if request.Command != 0xb2 || !bytes.Equal(request.Body, []byte{1, 0, 0, 0, 1, 0, 0, 0}) {
			handlerErrors <- unexpected
			return
		}
		if err := channel.Respond(ctx, 0xb2, request.Sub, 0x140, 0, metadata); err != nil {
			handlerErrors <- err
			return
		}
		handlerErrors <- nil
	}()

	dataDir := t.TempDir()
	writeTestPairingPrefix(t, dataDir)
	garlic := &garlicClient{
		httpClient:     service.Client(),
		baseURL:        service.URL,
		dataDir:        t.TempDir(),
		version:        "test",
		workerKey:      workerKey,
		installationID: installationID,
	}
	manager := &ps5TransferManager{
		garlic:             garlic,
		dataDir:            dataDir,
		backupRootOverride: filepath.Join(dataDir, "ps5-backups"),
		status:             PS5TransferStatus{State: transferStateIdle},
		controlPort:        controlPort,
		dataPort:           dataPort,
		discoveryPort:      discoveryPort,
	}
	if _, err := manager.start("127.0.0.1", "aabbccddeeff", "14220000", "14.22", "PS5"); err != nil {
		t.Fatal(err)
	}
	sawPower := false
	deadline := time.Now().Add(10 * time.Second)
	var status PS5TransferStatus
	for {
		status = manager.currentStatus()
		if status.State == ps5.TransferStageNeedPower {
			sawPower = true
		}
		if status.State == transferStateReady || status.State == transferStateFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("transfer did not finish: %#v", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status.State != transferStateReady {
		t.Fatalf("transfer failed: %#v", status)
	}
	if !sawPower {
		t.Fatal("need_power stage was not observed")
	}
	if len(status.Users) != 1 || status.Users[0].Name != "Transfer Tester" ||
		len(status.Saves) != 4 || status.Saves[0].TitleName != "Grand Theft Auto VI" || !status.Raw {
		t.Fatalf("status = %#v", status)
	}
	for i := 0; i < 2; i++ {
		if err := <-handlerErrors; err != nil {
			t.Fatal(err)
		}
	}
}
