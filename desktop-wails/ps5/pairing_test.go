package ps5

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func freeTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func TestPairAdvertisementHandshakeAndRequest(t *testing.T) {
	hostID := "aabbccddeeff"
	firmware := "14220000"
	commandPort := freeTCPPort(t)
	discoveryPort := freeUDPPort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var stagesMu sync.Mutex
	var stages []string
	waiting := make(chan struct{})
	var waitingOnce sync.Once
	onStage := func(stage, _ string) {
		stagesMu.Lock()
		stages = append(stages, stage)
		stagesMu.Unlock()
		if stage == PairStageWaiting {
			waitingOnce.Do(func() { close(waiting) })
		}
	}
	resultCh := make(chan struct {
		result PairingResult
		err    error
	}, 1)
	go func() {
		result, err := Pair(ctx, PairingConfig{
			Host:          "127.0.0.1",
			HostID:        hostID,
			Firmware:      firmware,
			CommandPort:   commandPort,
			DiscoveryPort: discoveryPort,
		}, testDerive, onStage)
		resultCh <- struct {
			result PairingResult
			err    error
		}{result, err}
	}()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("pairing did not start advertising")
	}

	probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if _, err := probe.WriteToUDP([]byte(discoveryProbe), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: discoveryPort}); err != nil {
		t.Fatal(err)
	}
	_ = probe.SetReadDeadline(time.Now().Add(2 * time.Second))
	buffer := make([]byte, 2048)
	n, _, err := probe.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read SRCH reply: %v", err)
	}
	searchReply := string(buffer[:n])
	for _, want := range []string{
		"host-id:020000000001",
		"host-request-port:" + strconv.Itoa(commandPort),
		"host-name:xcsaveps5 Pairing",
		"system-version:" + firmware,
	} {
		if !strings.Contains(searchReply, want) {
			t.Fatalf("SRCH reply missing %q: %s", want, searchReply)
		}
	}
	if _, err := probe.WriteToUDP([]byte("LAUNCH4 * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: discoveryPort}); err != nil {
		t.Fatal(err)
	}
	_ = probe.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err = probe.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read LAUNCH4 reply: %v", err)
	}
	launchReply := string(buffer[:n])
	if !strings.Contains(launchReply, "host-address:00000000000000000000ffff7f000001") {
		t.Fatalf("LAUNCH4 reply has no local IPv4 address: %s", launchReply)
	}

	client, err := DialDT(ctx, "127.0.0.1", commandPort, testDerive)
	if err != nil {
		t.Fatalf("dial DT: %v", err)
	}
	defer client.Close()
	prefix := bytes.Repeat([]byte{0x5a}, 32)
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
		t.Fatalf("send pairing header: %v", err)
	}
	if err := client.Send(ctx, body); err != nil {
		t.Fatalf("send pairing body: %v", err)
	}

	select {
	case outcome := <-resultCh:
		if outcome.err != nil {
			t.Fatalf("Pair: %v", outcome.err)
		}
		if !bytes.Equal(outcome.result.Prefix[:], prefix) {
			t.Fatalf("prefix = %x, want %x", outcome.result.Prefix, prefix)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Pair did not complete")
	}
	stagesMu.Lock()
	gotStages := append([]string(nil), stages...)
	stagesMu.Unlock()
	for _, want := range []string{PairStageWaiting, PairStageReading, PairStagePaired} {
		found := false
		for _, stage := range gotStages {
			if stage == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("stages = %v, missing %q", gotStages, want)
		}
	}
}

func TestPairRejectsWrongHostID(t *testing.T) {
	commandPort := freeTCPPort(t)
	discoveryPort := freeUDPPort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	waiting := make(chan struct{})
	var once sync.Once
	resultCh := make(chan error, 1)
	go func() {
		_, err := Pair(ctx, PairingConfig{
			Host:          "127.0.0.1",
			HostID:        "aabbccddeeff",
			Firmware:      "14220000",
			CommandPort:   commandPort,
			DiscoveryPort: discoveryPort,
		}, testDerive, func(stage, _ string) {
			if stage == PairStageWaiting {
				once.Do(func() { close(waiting) })
			}
		})
		resultCh <- err
	}()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("pairing did not start advertising")
	}
	client, err := DialDT(ctx, "127.0.0.1", commandPort, testDerive)
	if err != nil {
		t.Fatalf("dial DT: %v", err)
	}
	defer client.Close()
	body := make([]byte, 88)
	body[32] = 0xff
	header := make([]byte, 16)
	header[0] = 0x91
	binary.LittleEndian.PutUint64(header[8:16], 88)
	if err := client.Send(ctx, header); err != nil {
		t.Fatal(err)
	}
	if err := client.Send(ctx, body); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-resultCh:
		if err == nil || !strings.Contains(err.Error(), "不匹配") {
			t.Fatalf("Pair error = %v, want host mismatch", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Pair did not reject mismatched host id")
	}
}
