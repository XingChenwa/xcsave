package ps5

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func uploadTestDerive(_ context.Context, _, _ []byte) ([]byte, error) {
	return bytes.Repeat([]byte{0x42}, 40), nil
}

func uploadTestPorts(t *testing.T) (int, int, int) {
	t.Helper()
	used := make(map[int]struct{})
	takeTCP := func() int {
		for attempt := 0; attempt < 100; attempt++ {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("allocate TCP port: %v", err)
			}
			port := listener.Addr().(*net.TCPAddr).Port
			_ = listener.Close()
			if _, exists := used[port]; !exists {
				used[port] = struct{}{}
				return port
			}
		}
		t.Fatal("could not allocate unique TCP port")
		return 0
	}
	command := takeTCP()
	data := takeTCP()
	for attempt := 0; attempt < 100; attempt++ {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
		if err != nil {
			t.Fatalf("allocate UDP port: %v", err)
		}
		port := conn.LocalAddr().(*net.UDPAddr).Port
		_ = conn.Close()
		if _, exists := used[port]; !exists {
			used[port] = struct{}{}
			return command, data, port
		}
	}
	t.Fatal("could not allocate unique UDP port")
	return 0, 0, 0
}

func uploadTestHeader(command, sub byte, version uint16, size uint64) []byte {
	header := make([]byte, 16)
	header[0] = command
	header[1] = sub
	binary.LittleEndian.PutUint16(header[2:4], version)
	binary.LittleEndian.PutUint64(header[8:16], size)
	return header
}

func uploadTestPowerBody(hostID string, hardware uint32) []byte {
	body := make([]byte, 88)
	hostIDBytes, _ := hex.DecodeString(hostID)
	copy(body[32:38], hostIDBytes)
	binary.LittleEndian.PutUint32(body[44:48], hardware)
	binary.LittleEndian.PutUint32(body[48:52], 0x12345678)
	copy(body[56:68], []byte("test-np-env!"))
	binary.LittleEndian.PutUint32(body[76:80], 0x11223344)
	binary.LittleEndian.PutUint32(body[84:88], 0x55667788)
	return body
}

// connectUploadCommandClient mirrors the PS5 command-channel handshake: the
// PC source sends its 64-byte server frame first and the console answers.
func connectUploadCommandClient(ctx context.Context, conn net.Conn, derive DeriveKeys) (*DTChannel, error) {
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	serverPacket := make([]byte, dtHandshakeSize)
	if _, err := io.ReadFull(conn, serverPacket); err != nil {
		return nil, err
	}
	clientValue, err := randomHandshakeNonce()
	if err != nil {
		return nil, err
	}
	if err := writeAll(conn, handshakePrefix(clientValue)); err != nil {
		return nil, err
	}
	keys, err := derive(ctx, clientValue, serverPacket[:16])
	if err != nil {
		return nil, err
	}
	sendCodec, receiveCodec, err := dtCodecs(keys, false)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	channel := newDTChannel(ctx, conn, sendCodec, receiveCodec, dtVersionPairing)
	if err := channel.Send(ctx, nil); err != nil {
		_ = channel.Close()
		return nil, err
	}
	return channel, nil
}

func readUploadTestFile(t *testing.T, ctx context.Context, channel *DTChannel, expectedContent []byte, expectedHeader []byte) {
	t.Helper()
	header, err := channel.Receive(ctx)
	if err != nil {
		t.Fatalf("read uploaded file header: %v", err)
	}
	if !bytes.Equal(header, expectedHeader) {
		t.Fatalf("uploaded file header mismatch: got %d bytes", len(header))
	}
	content := make([]byte, 0, len(expectedContent))
	for len(content) < len(expectedContent) {
		part, err := channel.Receive(ctx)
		if err != nil {
			t.Fatalf("read uploaded file content: %v", err)
		}
		if len(part) == 0 || len(content)+len(part) > len(expectedContent) {
			t.Fatalf("invalid uploaded file chunk: %d bytes after %d", len(part), len(content))
		}
		content = append(content, part...)
	}
	if !bytes.Equal(content, expectedContent) {
		t.Fatalf("uploaded file content mismatch")
	}
}

func TestServeUploadSourcePowerMetadataAndFiles(t *testing.T) {
	directory := t.TempDir()
	contentA := bytes.Repeat([]byte("A"), 1024)
	contentB := bytes.Repeat([]byte("B"), 2*dtBodyChunkSize+257)
	pathA := filepath.Join(directory, "file-a.bin")
	pathB := filepath.Join(directory, "file-b.bin")
	if err := os.WriteFile(pathA, contentA, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pathB, contentB, 0o600); err != nil {
		t.Fatal(err)
	}
	const entryID = 7
	headerA := makeTransferFileHeader(entryID, false, "savedata/file-a.bin", int64(len(contentA)))
	headerB := makeTransferFileHeader(entryID, false, "savedata/file-b.bin", int64(len(contentB)))
	finalHeader := makeTransferFileHeader(entryID, true, "", 0)
	metadata := []byte("SQLite format 3\x00upload-source-test-metadata")
	payload := UploadSourcePayload{
		Metadata: metadata,
		Entries: map[uint32]UploadSourceEntry{
			entryID: {
				Files: []UploadSourceFile{
					{Name: "savedata/file-a.bin", Header: headerA, Path: pathA, Size: int64(len(contentA))},
					{Name: "savedata/file-b.bin", Header: headerB, Path: pathB, Size: int64(len(contentB))},
				},
				FinalHeader: finalHeader,
			},
		},
		Registries: map[uint32][]byte{0x12345678: {1, 2, 3}},
		Logins:     map[uint32]string{0x12345678: "tester@example.com"},
	}
	commandPort, dataPort, discoveryPort := uploadTestPorts(t)
	cfg := UploadSourceConfig{
		Host:          "127.0.0.1",
		HostID:        "b41f4d90bcc3",
		Firmware:      "14220000",
		Name:          "xcsaveps5",
		DeviceID:      defaultUploadSourceDeviceID,
		CommandPort:   commandPort,
		DataPort:      dataPort,
		DiscoveryPort: discoveryPort,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var progressMu sync.Mutex
	var progressEvents []UploadSourceProgress
	waiting := make(chan struct{})
	var waitingOnce sync.Once
	onProgress := func(progress UploadSourceProgress) {
		progressMu.Lock()
		progressEvents = append(progressEvents, progress)
		progressMu.Unlock()
		if progress.Stage == "waiting" {
			waitingOnce.Do(func() { close(waiting) })
		}
	}
	sourceResult := make(chan error, 1)
	go func() {
		sourceResult <- ServeUploadSource(ctx, cfg, uploadTestDerive, payload, onProgress)
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatalf("upload source never became ready: %v", ctx.Err())
	}

	// Discovery advertises xcsaveps5 and the PC's data address.
	udpClient, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen discovery client: %v", err)
	}
	defer udpClient.Close()
	_ = udpClient.SetDeadline(time.Now().Add(3 * time.Second))
	discoveryTarget := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: discoveryPort}
	if _, err := udpClient.WriteToUDP([]byte("SRCH * HTTP/1.1\r\n"), discoveryTarget); err != nil {
		t.Fatalf("send SRCH: %v", err)
	}
	buffer := make([]byte, 2048)
	n, _, err := udpClient.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read discovery response: %v", err)
	}
	searchResponse := string(buffer[:n])
	for _, expected := range []string{
		"host-id:020000000001",
		"host-request-port:" + strconv.Itoa(commandPort),
		"host-name:xcsaveps5",
		"host-type:PS5",
		"system-version:14220000",
	} {
		if !strings.Contains(searchResponse, expected) {
			t.Fatalf("discovery response missing %q: %q", expected, searchResponse)
		}
	}
	if _, err := udpClient.WriteToUDP([]byte("LAUNCH4 * HTTP/1.1\r\n"), discoveryTarget); err != nil {
		t.Fatalf("send LAUNCH4: %v", err)
	}
	n, _, err = udpClient.ReadFromUDP(buffer)
	if err != nil {
		t.Fatalf("read LAUNCH4 response: %v", err)
	}
	if !strings.Contains(string(buffer[:n]), "host-address:00000000000000000000ffff7f000001") {
		t.Fatalf("LAUNCH4 did not advertise loopback IPv4: %q", string(buffer[:n]))
	}

	commandConn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(commandPort)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial command port: %v", err)
	}
	command, err := connectUploadCommandClient(ctx, commandConn, uploadTestDerive)
	if err != nil {
		t.Fatalf("command handshake: %v", err)
	}
	defer command.Close()

	// 0x91 power request: interim result 33, then the source device info.
	powerBody := uploadTestPowerBody(cfg.HostID, 2)
	if err := command.Send(ctx, uploadTestHeader(0x91, 1, 0x140, uint64(len(powerBody)))); err != nil {
		t.Fatalf("send power header: %v", err)
	}
	if err := command.Send(ctx, powerBody); err != nil {
		t.Fatalf("send power body: %v", err)
	}
	interim, err := command.Next(ctx)
	if err != nil {
		t.Fatalf("read power interim: %v", err)
	}
	if interim.Command != 0x91 || interim.Result != 33 || len(interim.Body) != 0 {
		t.Fatalf("unexpected power interim: command=0x%x result=%d body=%d", interim.Command, interim.Result, len(interim.Body))
	}
	finalPower, err := command.Next(ctx)
	if err != nil {
		t.Fatalf("read power final: %v", err)
	}
	if finalPower.Command != 0x91 || finalPower.Result != 0 || len(finalPower.Body) != 72 {
		t.Fatalf("unexpected power final: command=0x%x result=%d body=%d", finalPower.Command, finalPower.Result, len(finalPower.Body))
	}
	if !bytes.Equal(finalPower.Body[0:6], []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}) {
		t.Fatalf("power response has wrong device id: %x", finalPower.Body[0:6])
	}
	if binary.LittleEndian.Uint32(finalPower.Body[8:12]) != 2 ||
		binary.LittleEndian.Uint32(finalPower.Body[12:16]) != 0x12345678 ||
		!bytes.Equal(finalPower.Body[20:32], []byte("test-np-env!")) ||
		binary.LittleEndian.Uint32(finalPower.Body[32:36]) != 0x11223344 ||
		binary.LittleEndian.Uint32(finalPower.Body[44:48]) != 0x55667788 {
		t.Fatalf("power response did not echo console info: %x", finalPower.Body)
	}
	if !bytes.Equal(finalPower.Body[60:64], []byte{127, 0, 0, 1}) {
		t.Fatalf("power response has wrong data address: %x", finalPower.Body[48:64])
	}

	dataConn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(dataPort)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial data port: %v", err)
	}
	data, err := ConnectDT(ctx, dataConn, uploadTestDerive, dtVersionPairing)
	if err != nil {
		t.Fatalf("data handshake: %v", err)
	}
	defer data.Close()

	// Data init.
	if err := data.Send(ctx, uploadTestHeader(0xA0, 1, 0x140, 8)); err != nil {
		t.Fatalf("send data init header: %v", err)
	}
	if err := data.Send(ctx, []byte{1, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatalf("send data init body: %v", err)
	}
	for step := 0; step <= 6; step++ {
		initResponse, err := data.Next(ctx)
		want := uint32(0x23)
		if step == 6 {
			want = 0
		}
		if err != nil || initResponse.Command != 0xA0 || initResponse.Result != want {
			t.Fatalf("data init step %d failed: response=%+v err=%v", step, initResponse, err)
		}
	}

	// Metadata catalogue request.
	if err := data.Send(ctx, uploadTestHeader(0xB2, 2, 0x140, 8)); err != nil {
		t.Fatalf("send metadata header: %v", err)
	}
	if err := data.Send(ctx, []byte{1, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatalf("send metadata body: %v", err)
	}
	metadataResponse, err := data.Next(ctx)
	if err != nil || metadataResponse.Command != 0xB2 || metadataResponse.Result != 0 {
		t.Fatalf("metadata request failed: response=%+v err=%v", metadataResponse, err)
	}
	if !bytes.Equal(metadataResponse.Body, metadata) {
		t.Fatalf("metadata response mismatch: %q", metadataResponse.Body)
	}

	// File transfer: two files, one larger than a DT body chunk.
	fileRequest := make([]byte, 8)
	binary.LittleEndian.PutUint32(fileRequest[0:4], 2)
	binary.LittleEndian.PutUint32(fileRequest[4:8], entryID)
	if err := data.Send(ctx, uploadTestHeader(0xB2, 3, 0x140, 8)); err != nil {
		t.Fatalf("send file request header: %v", err)
	}
	if err := data.Send(ctx, fileRequest); err != nil {
		t.Fatalf("send file request body: %v", err)
	}
	fileResponse, err := data.Next(ctx)
	if err != nil || fileResponse.Command != 0xB2 || fileResponse.Result != 0 || len(fileResponse.Body) != 0 {
		t.Fatalf("file request failed: response=%+v err=%v", fileResponse, err)
	}
	readUploadTestFile(t, ctx, data, contentA, headerA)
	readUploadTestFile(t, ctx, data, contentB, headerB)
	entryFinal, err := data.Receive(ctx)
	if err != nil || !bytes.Equal(entryFinal, finalHeader) {
		t.Fatalf("uploaded entry final header mismatch: %d bytes err=%v", len(entryFinal), err)
	}

	// Registry request uses the retained 0x8c0 blob.
	registryRequest := make([]byte, 24)
	binary.LittleEndian.PutUint32(registryRequest[0:4], 0x12345678)
	binary.LittleEndian.PutUint32(registryRequest[4:8], 0x8c0)
	binary.LittleEndian.PutUint32(registryRequest[8:12], 1)
	binary.LittleEndian.PutUint64(registryRequest[16:24], 3)
	if err := data.Send(ctx, uploadTestHeader(0xB5, 4, 0x140, uint64(len(registryRequest)))); err != nil {
		t.Fatalf("send registry header: %v", err)
	}
	if err := data.Send(ctx, registryRequest); err != nil {
		t.Fatalf("send registry body: %v", err)
	}
	registryResponse, err := data.Next(ctx)
	if err != nil || registryResponse.Command != 0xB5 || registryResponse.Result != 0 {
		t.Fatalf("registry response failed: %+v err=%v", registryResponse, err)
	}
	registryDescriptor, err := data.Receive(ctx)
	if err != nil || len(registryDescriptor) != 24 ||
		binary.LittleEndian.Uint32(registryDescriptor[0:4]) != uploadSourceRegistryMagic ||
		binary.LittleEndian.Uint64(registryDescriptor[16:24]) != 3 {
		t.Fatalf("registry descriptor invalid: %x err=%v", registryDescriptor, err)
	}
	registryValue, err := data.Receive(ctx)
	if err != nil || !bytes.Equal(registryValue, []byte{1, 2, 3}) {
		t.Fatalf("registry value mismatch: %x err=%v", registryValue, err)
	}
	loginRequest := make([]byte, 24)
	binary.LittleEndian.PutUint32(loginRequest[0:4], 0x12345678)
	binary.LittleEndian.PutUint32(loginRequest[4:8], 0x101)
	binary.LittleEndian.PutUint32(loginRequest[8:12], 1)
	binary.LittleEndian.PutUint64(loginRequest[16:24], 32)
	if err := data.Send(ctx, uploadTestHeader(0xB5, 5, 0x140, uint64(len(loginRequest)))); err != nil {
		t.Fatalf("send login registry header: %v", err)
	}
	if err := data.Send(ctx, loginRequest); err != nil {
		t.Fatalf("send login registry body: %v", err)
	}
	loginResponse, err := data.Next(ctx)
	if err != nil || loginResponse.Command != 0xB5 || loginResponse.Result != 0 {
		t.Fatalf("login registry response failed: %+v err=%v", loginResponse, err)
	}
	loginDescriptor, err := data.Receive(ctx)
	if err != nil || len(loginDescriptor) != 24 || binary.LittleEndian.Uint64(loginDescriptor[16:24]) != 32 {
		t.Fatalf("login registry descriptor invalid: %x err=%v", loginDescriptor, err)
	}
	loginValue, err := data.Receive(ctx)
	if err != nil || len(loginValue) != 32 || !bytes.HasPrefix(loginValue, append([]byte("tester@example.com"), 0)) {
		t.Fatalf("login registry value mismatch: %q err=%v", loginValue, err)
	}

	// Data B3 finishes the data side; command 0x94 finishes the session.
	if err := data.Send(ctx, uploadTestHeader(0xB3, 6, 0x140, 0)); err != nil {
		t.Fatalf("send data finish: %v", err)
	}
	finishData, err := data.Next(ctx)
	if err != nil || finishData.Command != 0xB3 || finishData.Result != 0 {
		t.Fatalf("data finish failed: %+v err=%v", finishData, err)
	}
	if err := command.Send(ctx, uploadTestHeader(0x94, 2, 0x140, 0)); err != nil {
		t.Fatalf("send command finish: %v", err)
	}
	finishCommand, err := command.Next(ctx)
	if err != nil || finishCommand.Command != 0x94 || finishCommand.Result != 0 {
		t.Fatalf("command finish failed: %+v err=%v", finishCommand, err)
	}
	select {
	case err := <-sourceResult:
		if err != nil {
			t.Fatalf("upload source failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("upload source did not finish")
	}

	progressMu.Lock()
	defer progressMu.Unlock()
	if len(progressEvents) == 0 || progressEvents[0].Stage != "waiting" {
		t.Fatalf("missing waiting progress: %+v", progressEvents)
	}
	last := progressEvents[len(progressEvents)-1]
	if last.Stage != "complete" || last.FilesDone != 2 || last.BytesDone != int64(len(contentA)+len(contentB)) {
		t.Fatalf("unexpected final progress: %+v", last)
	}
	sawTransferring := false
	for _, event := range progressEvents {
		if event.Stage == "transferring" {
			sawTransferring = true
			if event.FilesTotal != 2 || event.BytesTotal != int64(len(contentA)+len(contentB)) {
				t.Fatalf("unexpected transfer totals: %+v", event)
			}
		}
	}
	if !sawTransferring {
		t.Fatal("missing transferring progress")
	}
}

func TestServeUploadSourceRejectsInvalidPayload(t *testing.T) {
	commandPort, dataPort, discoveryPort := uploadTestPorts(t)
	cfg := UploadSourceConfig{
		Host:          "127.0.0.1",
		HostID:        "aabbccddeeff",
		Firmware:      "14220000",
		Name:          "xcsaveps5",
		CommandPort:   commandPort,
		DataPort:      dataPort,
		DiscoveryPort: discoveryPort,
	}
	validFile := makeTransferFileHeader(1, false, "savedata/a.bin", 1)
	validFinal := makeTransferFileHeader(1, true, "", 0)
	payload := UploadSourcePayload{
		Metadata: []byte("metadata"),
		Entries: map[uint32]UploadSourceEntry{
			1: {
				Files:       []UploadSourceFile{{Name: "savedata/a.bin", Header: validFile, Path: filepath.Join(t.TempDir(), "missing.bin"), Size: 1}},
				FinalHeader: validFinal,
			},
		},
	}
	if err := ServeUploadSource(context.Background(), cfg, uploadTestDerive, payload, nil); err == nil {
		t.Fatal("expected missing upload file to be rejected")
	}
	payload.Entries[1] = UploadSourceEntry{
		Files:       []UploadSourceFile{{Name: "savedata/a.bin", Header: validFinal, Path: filepath.Join(t.TempDir(), "unused.bin"), Size: 1}},
		FinalHeader: validFinal,
	}
	if err := ServeUploadSource(context.Background(), cfg, uploadTestDerive, payload, nil); err == nil {
		t.Fatal("expected final-flag file header to be rejected")
	}
}

func TestUploadSourceConsoleInfoHardware3AndFallback(t *testing.T) {
	deviceID, _ := hex.DecodeString(defaultUploadSourceDeviceID)
	hostID, _ := hex.DecodeString("aabbccddeeff")
	source := &uploadSource{
		deviceID: deviceID,
		hostID:   hostID,
		ipv6Addr: net.ParseIP("fe80::1234"),
	}
	body := uploadTestPowerBody("aabbccddeeff", 3)
	for index := 0; index < 17; index++ {
		body[56+index] = byte(0x40 + index)
	}
	localIP := net.ParseIP("192.168.1.50").To4()
	info, err := source.consoleInfo(body, localIP)
	if err != nil {
		t.Fatalf("extended console info: %v", err)
	}
	if binary.LittleEndian.Uint32(info[8:12]) != 3 ||
		binary.LittleEndian.Uint16(info[16:18]) != 0 ||
		binary.LittleEndian.Uint16(info[18:20]) != 1 {
		t.Fatalf("extended header fields wrong: %x", info[:20])
	}
	if !bytes.Equal(info[20:32], body[56:68]) ||
		binary.LittleEndian.Uint32(info[32:36]) != 0x11223344 ||
		info[36] != body[72] {
		t.Fatalf("extended np environment fields wrong: %x", info[20:40])
	}
	if binary.LittleEndian.Uint32(info[40:44]) != 0x11223344 ||
		binary.LittleEndian.Uint32(info[48:52]) != 1 ||
		binary.LittleEndian.Uint32(info[52:56]) != 0x55667788 ||
		!bytes.Equal(info[56:72], source.ipv6Addr.To16()) {
		t.Fatalf("extended source address/version fields wrong: %x", info[40:72])
	}

	// Hardware 3 without a link-local IPv6 address falls back to the plain
	// IPv4-mapped response instead of rejecting the console.
	source.ipv6Addr = nil
	plain, err := source.consoleInfo(body, localIP)
	if err != nil {
		t.Fatalf("fallback console info: %v", err)
	}
	if binary.LittleEndian.Uint32(plain[8:12]) != 3 ||
		binary.LittleEndian.Uint16(plain[16:18]) != 1 ||
		binary.LittleEndian.Uint32(plain[40:44]) != 1 ||
		binary.LittleEndian.Uint32(plain[44:48]) != 0x55667788 ||
		!bytes.Equal(plain[48:64], []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 192, 168, 1, 50}) {
		t.Fatalf("fallback console info unexpected: %x", plain[8:64])
	}

	badHost := uploadTestPowerBody("aabbccddeeff", 2)
	badHost[32] ^= 0xff
	if _, err := source.consoleInfo(badHost, localIP); err == nil {
		t.Fatal("expected mismatched console host id to be rejected")
	}
}
