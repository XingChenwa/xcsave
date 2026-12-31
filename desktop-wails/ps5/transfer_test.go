package ps5

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestReadConsoleMetadataWithPowerApproval(t *testing.T) {
	controlPort := freeTCPPort(t)
	dataPort := freeTCPPort(t)
	discoveryPort := freeUDPPort(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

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
	metadata := bytes.Repeat([]byte{0x33}, 120)
	handlerErrors := make(chan error, 2)

	go func() {
		conn, err := control.Accept()
		if err != nil {
			handlerErrors <- err
			return
		}
		channel, err := AcceptDT(ctx, conn, testDerive, true)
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
		if message.Command != 0x91 || message.Sub != 1 || message.Version != 0x140 || len(message.Body) != 88 {
			handlerErrors <- errDTInvalidRecord
			return
		}
		if err := channel.Respond(ctx, 0x91, message.Sub, 0x140, 33, nil); err != nil {
			handlerErrors <- err
			return
		}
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
		channel, err := AcceptDT(ctx, conn, testDerive, true)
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
		if init.Command != 0xa0 || binary.LittleEndian.Uint64(init.Body) != 11 {
			handlerErrors <- errDTInvalidRecord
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
		if request.Command != 0xb2 || request.Sub != 2 || !bytes.Equal(request.Body, []byte{1, 0, 0, 0, 1, 0, 0, 0}) {
			handlerErrors <- errDTInvalidRecord
			return
		}
		if err := channel.Respond(ctx, 0xb2, request.Sub, 0x140, 0, metadata); err != nil {
			handlerErrors <- err
			return
		}
		handlerErrors <- nil
	}()

	var stagesMu sync.Mutex
	var stages []string
	body, err := ReadConsoleMetadata(ctx, TransferConfig{
		Host:          "127.0.0.1",
		HostID:        "aabbccddeeff",
		Firmware:      "14220000",
		Prefix:        [32]byte{1, 2, 3},
		ControlPort:   controlPort,
		DataPort:      dataPort,
		DiscoveryPort: discoveryPort,
	}, testDerive, func(stage, _ string) {
		stagesMu.Lock()
		stages = append(stages, stage)
		stagesMu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, metadata) {
		t.Fatal("metadata bytes mismatch")
	}
	for i := 0; i < 2; i++ {
		if err := <-handlerErrors; err != nil {
			t.Fatal(err)
		}
	}
	stagesMu.Lock()
	defer stagesMu.Unlock()
	hasPower := false
	hasReading := false
	for _, stage := range stages {
		switch stage {
		case TransferStageNeedPower:
			hasPower = true
		case TransferStageReadingList:
			hasReading = true
		}
	}
	if !hasPower || !hasReading {
		t.Fatalf("stages = %v", stages)
	}
}
