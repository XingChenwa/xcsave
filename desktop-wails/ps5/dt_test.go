package ps5

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

var testDTKeys = []byte{
	0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07,
	0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
	0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17,
	0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
	0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27,
}

func testDerive(_ context.Context, _, _ []byte) ([]byte, error) {
	return append([]byte(nil), testDTKeys...), nil
}

func TestDTRecordCodecRoundTrip(t *testing.T) {
	codec, err := newDTRecordCodec(testDTKeys[:16], testDTKeys[32:36])
	if err != nil {
		t.Fatal(err)
	}
	plaintexts := [][]byte{
		{},
		{1},
		bytes.Repeat([]byte{0x7a}, 16),
		bytes.Repeat([]byte{0x3b}, 31),
		bytes.Repeat([]byte{0x5c}, 64),
	}
	for sequence, plain := range plaintexts {
		record, err := codec.encode(uint64(sequence), plain)
		if err != nil {
			t.Fatalf("sequence %d encode: %v", sequence, err)
		}
		header := record[:dtHeaderSize]
		encrypted := record[dtHeaderSize:]
		decoded, err := codec.decode(uint64(sequence), header, encrypted)
		if err != nil {
			t.Fatalf("sequence %d decode: %v", sequence, err)
		}
		if !bytes.Equal(decoded, plain) {
			t.Fatalf("sequence %d roundtrip mismatch", sequence)
		}
	}
	record, _ := codec.encode(0, []byte("tamper"))
	record[len(record)-1] ^= 0x80
	if _, err := codec.decode(0, record[:dtHeaderSize], record[dtHeaderSize:]); !errors.Is(err, errDTAuth) {
		t.Fatalf("tampered record error = %v, want authentication failure", err)
	}
}

func TestDTHandshakeAndRecords(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	serverResult := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverResult <- err
			return
		}
		channel, err := AcceptDT(ctx, conn, testDerive, true)
		if err != nil {
			serverResult <- err
			return
		}
		defer channel.Close()
		message, err := channel.Receive(ctx)
		if err != nil {
			serverResult <- err
			return
		}
		if string(message) != "hello from PS5" {
			serverResult <- errors.New("unexpected client message: " + string(message))
			return
		}
		serverResult <- channel.Send(ctx, []byte("hello from PC"))
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	channel, err := DialDT(ctx, "127.0.0.1", port, testDerive)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	if err := channel.Send(ctx, []byte("hello from PS5")); err != nil {
		t.Fatal(err)
	}
	reply, err := channel.Receive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(reply) != "hello from PC" {
		t.Fatalf("reply = %q", reply)
	}
	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}
}

func TestDTRequestResponseChunking(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	responseBody := bytes.Repeat([]byte{0x5a}, dtBodyChunkSize+123)
	requestBody := []byte{0x01, 0x02, 0x03}
	serverResult := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverResult <- err
			return
		}
		channel, err := AcceptDT(ctx, conn, testDerive, true)
		if err != nil {
			serverResult <- err
			return
		}
		defer channel.Close()
		message, err := channel.Next(ctx)
		if err != nil {
			serverResult <- err
			return
		}
		if message.Command != 0xb2 || message.Sub != 1 || message.Version != 0x140 ||
			message.Result != 0 || !bytes.Equal(message.Body, requestBody) {
			serverResult <- errors.New("unexpected DT request")
			return
		}
		serverResult <- channel.Respond(ctx, 0xb2, message.Sub, 0x140, 0, responseBody)
	}()

	port := listener.Addr().(*net.TCPAddr).Port
	channel, err := DialDTVersion(ctx, "127.0.0.1", port, testDerive, 0x140)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.Close()
	identity, err := channel.Request(ctx, 0xb2, requestBody)
	if err != nil {
		t.Fatal(err)
	}
	if identity != 1 {
		t.Fatalf("request identity = %d", identity)
	}
	response, err := channel.Response(ctx, 0xb2, identity)
	if err != nil {
		t.Fatal(err)
	}
	if response.Result != 0 || !bytes.Equal(response.Body, responseBody) {
		t.Fatal("chunked DT response mismatch")
	}
	if err := <-serverResult; err != nil {
		t.Fatal(err)
	}
}

func TestDTProtocolVersion(t *testing.T) {
	cases := map[string]uint16{
		"14220000": 0x140,
		"14400000": 0x140,
		"13600007": 0x130,
		"01000000": 0x010,
	}
	for firmware, want := range cases {
		got, err := ProtocolVersion(firmware)
		if err != nil || got != want {
			t.Fatalf("ProtocolVersion(%q) = %#x, %v; want %#x", firmware, got, err, want)
		}
	}
	if _, err := ProtocolVersion("not-firmware"); err == nil {
		t.Fatal("invalid firmware was accepted")
	}
}
