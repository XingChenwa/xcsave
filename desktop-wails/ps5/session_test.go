package ps5

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func makeTransferFileHeader(entryID int64, final bool, name string, size int64) []byte {
	header := make([]byte, transferFileHeaderSize)
	binary.LittleEndian.PutUint32(header[0:4], transferFileHeaderMagic)
	binary.LittleEndian.PutUint32(header[4:8], uint32(entryID))
	if final {
		header[transferFileFinalFlagOff] = 1
		return header
	}
	binary.LittleEndian.PutUint64(header[transferFileHeaderSizeOff:transferFileHeaderSizeOff+8], uint64(size))
	copy(header[transferFilePathOff:transferFilePathEnd], []byte(name))
	return header
}

func TestTransferSessionRegistryAndFileDownload(t *testing.T) {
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
				_, _ = udp.WriteToUDP([]byte("HTTP/1.1 200 Ok\n"), remote)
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
	handlerErrors := make(chan error, 2)
	registryValue := []byte("registry-value")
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
		power, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if power.Command != 0x91 || len(power.Body) != 88 {
			handlerErrors <- errDTInvalidRecord
			return
		}
		if err := channel.Respond(ctx, 0x91, power.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		finish, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if finish.Command != 0x94 || !bytes.Equal(finish.Body, make([]byte, 8)) {
			handlerErrors <- errDTInvalidRecord
			return
		}
		if err := channel.Respond(ctx, 0x94, finish.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		handlerErrors <- nil
	}()
	entryPath := "/user/home/00000002/savedata_prospero/PPSA01547/"
	firstContent := []byte("sfo-bytes")
	secondContent := bytes.Repeat([]byte{0x5a}, 5000)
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
		if err := channel.Respond(ctx, 0xa0, init.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		registryRequest, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if registryRequest.Command != 0xb5 || len(registryRequest.Body) != 24 ||
			binary.LittleEndian.Uint32(registryRequest.Body[0:4]) != 2 {
			handlerErrors <- errDTInvalidRecord
			return
		}
		if err := channel.Respond(ctx, 0xb5, registryRequest.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		descriptor := make([]byte, transferRegistryDescSize)
		binary.LittleEndian.PutUint32(descriptor[0:4], transferRegistryMagic)
		binary.LittleEndian.PutUint32(descriptor[4:8], 2)
		binary.LittleEndian.PutUint64(descriptor[16:24], uint64(len(registryValue)))
		if err := channel.Send(ctx, descriptor); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, registryValue); err != nil {
			handlerErrors <- err
			return
		}
		downloadRequest, err := channel.Next(ctx)
		if err != nil {
			handlerErrors <- err
			return
		}
		if downloadRequest.Command != 0xb2 || len(downloadRequest.Body) != 8 ||
			binary.LittleEndian.Uint32(downloadRequest.Body[0:4]) != 2 ||
			binary.LittleEndian.Uint32(downloadRequest.Body[4:8]) != 137 {
			handlerErrors <- errDTInvalidRecord
			return
		}
		if err := channel.Respond(ctx, 0xb2, downloadRequest.Sub, 0x140, 0, nil); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, makeTransferFileHeader(137, false, entryPath+"sce_sys/param.sfo", int64(len(firstContent)))); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, firstContent); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, makeTransferFileHeader(137, false, entryPath+"sdimg_save", int64(len(secondContent)))); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, secondContent[:2000]); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, secondContent[2000:]); err != nil {
			handlerErrors <- err
			return
		}
		if err := channel.Send(ctx, makeTransferFileHeader(137, true, "", 0)); err != nil {
			handlerErrors <- err
			return
		}
		handlerErrors <- nil
	}()

	session, err := OpenTransferSession(ctx, TransferConfig{
		Host:          "127.0.0.1",
		HostID:        "aabbccddeeff",
		Firmware:      "14220000",
		Prefix:        [32]byte{1, 2, 3},
		ControlPort:   controlPort,
		DataPort:      dataPort,
		DiscoveryPort: discoveryPort,
	}, testDerive, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	registry, err := session.ReadRegistry(ctx, 2)
	if err != nil || !bytes.Equal(registry, registryValue) {
		t.Fatalf("registry = %q, %v", registry, err)
	}
	target := t.TempDir()
	entry, err := session.DownloadEntry(ctx, 137, entryPath, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entry.Files) != 2 || len(entry.FinalHeader) != transferFileHeaderSize {
		t.Fatalf("download = %#v", entry)
	}
	want := []struct {
		name    string
		content []byte
	}{
		{"137-0-param.sfo", firstContent},
		{"137-1-sdimg_save", secondContent},
	}
	for i, item := range want {
		file := entry.Files[i]
		if file.LocalName != item.name || file.Size != int64(len(item.content)) {
			t.Fatalf("file[%d] = %#v", i, file)
		}
		raw, err := os.ReadFile(filepath.Join(target, item.name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, item.content) || file.LocalPath != filepath.Join(target, item.name) {
			t.Fatalf("file[%d] content mismatch", i)
		}
		hash := sha256.Sum256(item.content)
		if file.SHA256 != hex.EncodeToString(hash[:]) {
			t.Fatalf("file[%d] hash = %s", i, file.SHA256)
		}
	}
	if err := session.Finish(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := <-handlerErrors; err != nil {
			t.Fatal(err)
		}
	}
}
