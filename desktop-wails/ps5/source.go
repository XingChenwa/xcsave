package ps5

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	defaultUploadSourceName     = "xcsaveps5"
	defaultUploadSourceDeviceID = defaultPairingDeviceID
	uploadSourceFileHeaderSize  = 1304
	uploadSourceHeaderSize      = 16
	uploadSourceGRP5Magic       = 0x35505247
	uploadSourceRegistryMagic   = 0x35525547
	uploadSourceFinishDelay     = time.Second
)

// UploadSourceConfig describes the PC side of a PS5 Data Transfer upload.
// The console connects to CommandPort/DataPort after the user selects Name in
// the console's Data Transfer screen. Host is the selected console's IPv4.
type UploadSourceConfig struct {
	Network       NetworkProfile
	Host          string
	HostID        string
	Firmware      string
	Name          string
	DeviceID      string
	CommandPort   int
	DataPort      int
	DiscoveryPort int
	Announce      bool
}

type UploadSourceFile struct {
	Name   string
	Header []byte
	Path   string
	Size   int64
}

type UploadSourceEntry struct {
	Files       []UploadSourceFile
	FinalHeader []byte
}

type UploadSourcePayload struct {
	Metadata   []byte
	Entries    map[uint32]UploadSourceEntry
	Registries map[uint32][]byte
	Logins     map[uint32]string
}

type UploadSourceProgress struct {
	Stage      string
	FilesDone  int
	FilesTotal int
	BytesDone  int64
	BytesTotal int64
	EntryID    uint32
	File       string
	FileBytes  int64
	FileTotal  int64
}

type UploadSourceProgressFunc func(UploadSourceProgress)

type uploadSourceFileKey struct {
	EntryID uint32
	Name    string
}

type uploadSource struct {
	cfg      UploadSourceConfig
	hostIP   net.IP
	hostID   []byte
	deviceID []byte
	ipv6Addr net.IP
	derive   DeriveKeys
	payload  UploadSourcePayload
	progress UploadSourceProgressFunc

	runCtx context.Context
	cancel context.CancelFunc
	result chan error
	stop   chan struct{}

	finishOnce   sync.Once
	completeOnce sync.Once
	progressMu   sync.Mutex
	wg           sync.WaitGroup

	mu               sync.Mutex
	expectedFiles    map[uploadSourceFileKey]struct{}
	completedFiles   map[uploadSourceFileKey]struct{}
	expectedEntries  map[uint32]struct{}
	finalizedEntries map[uint32]struct{}
	filesDone        int
	bytesDone        int64
	totalFiles       int
	totalBytes       int64
	filesReady       bool
	dataFinished     bool
	normalFinish     bool
	commandClosed    bool
	rebootRequested  bool
	rebootSession    *DTChannel
	rebootClosed     bool
	dataClosed       bool
	announcer        *discoveryAnnouncer
}

type uploadSourceHeader struct {
	Command byte
	Sub     byte
	Version uint16
	Flags   uint32
	Size    uint64
}

// ServeUploadSource advertises the PC as the xcsaveps5 Data Transfer source and
// serves the prepared upload files to the selected PS5. It returns when the
// console has finished the transfer according to the DT completion sequence.
// Every uploaded image must still be present in payload; the caller is
// responsible for keeping the original backups and for verifying candidates.
func ServeUploadSource(ctx context.Context, cfg UploadSourceConfig, derive DeriveKeys, payload UploadSourcePayload, onProgress UploadSourceProgressFunc) error {
	if derive == nil {
		return fmt.Errorf("缺少存档服务密钥回调")
	}
	cfg, hostIP, deviceID, err := validateUploadSourceConfig(cfg)
	if err != nil {
		return err
	}
	hostIDBytes, err := decodeHexFixed(cfg.HostID, 6)
	if err != nil {
		return fmt.Errorf("PS5 身份无效")
	}
	expectedFiles, totalFiles, totalBytes, err := validateUploadSourcePayload(payload)
	if err != nil {
		return err
	}
	localIP, err := localAddressForNetwork(ctx, cfg.Network, hostIP, cfg.DiscoveryPort)
	if err != nil {
		return err
	}
	commandListener, err := cfg.Network.listenTCP(ctx, "tcp4", fmt.Sprintf("0.0.0.0:%d", cfg.CommandPort))
	if err != nil {
		return fmt.Errorf("无法监听上传控制端口 %d：%v", cfg.CommandPort, err)
	}
	dataListener, err := cfg.Network.listenTCP(ctx, "tcp4", fmt.Sprintf("0.0.0.0:%d", cfg.DataPort))
	if err != nil {
		_ = commandListener.Close()
		return fmt.Errorf("无法监听上传数据端口 %d：%v", cfg.DataPort, err)
	}
	var ipv6Listener net.Listener
	ipv6Addr := cfg.Network.linkLocalIPv6()
	if !cfg.Network.Configured() {
		ipv6Addr = sourceLinkLocalIPv6(localIP)
	}
	if ipv6Addr != nil {
		listener, listenErr := cfg.Network.listenTCP(ctx, "tcp6", fmt.Sprintf("[::]:%d", cfg.DataPort))
		if listenErr == nil {
			ipv6Listener = listener
		} else {
			ipv6Addr = nil
		}
	}
	udpConn, err := cfg.Network.listenUDP(ctx, &net.UDPAddr{IP: net.IPv4zero, Port: cfg.DiscoveryPort})
	if err != nil {
		_ = commandListener.Close()
		_ = dataListener.Close()
		if ipv6Listener != nil {
			_ = ipv6Listener.Close()
		}
		return fmt.Errorf("无法监听上传发现端口 %d：%v", cfg.DiscoveryPort, err)
	}
	searchResponse, launchResponse := pairingAdvertisement(cfg.DeviceID, cfg.CommandPort, cfg.Name, cfg.Firmware, localIP)

	runCtx, cancel := context.WithCancel(ctx)
	source := &uploadSource{
		cfg:              cfg,
		hostIP:           hostIP,
		hostID:           hostIDBytes,
		deviceID:         deviceID,
		ipv6Addr:         ipv6Addr,
		derive:           derive,
		payload:          payload,
		progress:         onProgress,
		runCtx:           runCtx,
		cancel:           cancel,
		result:           make(chan error, 1),
		stop:             make(chan struct{}),
		expectedFiles:    expectedFiles,
		completedFiles:   make(map[uploadSourceFileKey]struct{}),
		expectedEntries:  make(map[uint32]struct{}),
		finalizedEntries: make(map[uint32]struct{}),
		totalFiles:       totalFiles,
		totalBytes:       totalBytes,
	}
	for entryID := range payload.Entries {
		source.expectedEntries[entryID] = struct{}{}
	}

	source.wg.Add(1)
	if cfg.Announce {
		source.announcer = startDiscoveryAnnouncements(runCtx, udpConn, hostIP, searchResponse, true, func(err error) { source.fail(fmt.Errorf("发送 PS5 上传公告失败：%v", err)) })
		source.wg.Add(1)
		go func() { defer source.wg.Done(); source.announcer.waitStopped() }()
	}
	go func() {
		defer source.wg.Done()
		<-runCtx.Done()
		_ = commandListener.Close()
		_ = dataListener.Close()
		if ipv6Listener != nil {
			_ = ipv6Listener.Close()
		}
		_ = udpConn.Close()
	}()
	source.wg.Add(1)
	go func() {
		defer source.wg.Done()
		source.serveDiscovery(udpConn, hostIP, searchResponse, launchResponse)
	}()
	source.wg.Add(1)
	go func() {
		defer source.wg.Done()
		source.acceptLoop(commandListener, true, false)
	}()
	source.wg.Add(1)
	go func() {
		defer source.wg.Done()
		source.acceptLoop(dataListener, false, false)
	}()
	if ipv6Listener != nil {
		source.wg.Add(1)
		go func() {
			defer source.wg.Done()
			source.acceptLoop(ipv6Listener, false, true)
		}()
	}
	source.emitProgress(UploadSourceProgress{
		Stage:      "waiting",
		FilesTotal: totalFiles,
		BytesTotal: totalBytes,
	})

	var resultErr error
	select {
	case resultErr = <-source.result:
		source.cancel()
	case <-ctx.Done():
		source.cancel()
		resultErr = ctx.Err()
	}
	source.wg.Wait()
	return resultErr
}

func validateUploadSourceConfig(cfg UploadSourceConfig) (UploadSourceConfig, net.IP, []byte, error) {
	hostIP := net.ParseIP(strings.TrimSpace(cfg.Host))
	if hostIP == nil || hostIP.To4() == nil {
		return cfg, nil, nil, fmt.Errorf("上传目标 PS5 地址无效")
	}
	hostIP = hostIP.To4()
	if cfg.Announce && !validAnnouncementPeer(hostIP) {
		return cfg, nil, nil, fmt.Errorf("公告目标必须是选定 PS5 的单播 IPv4 地址")
	}
	cfg.Host = hostIP.String()
	cfg.Firmware = strings.ToLower(strings.TrimSpace(cfg.Firmware))
	if !firmwarePattern.MatchString(cfg.Firmware) {
		return cfg, nil, nil, fmt.Errorf("PS5 系统版本无效")
	}
	cfg.HostID = strings.ToLower(strings.TrimSpace(cfg.HostID))
	if !hostIDPattern.MatchString(cfg.HostID) {
		return cfg, nil, nil, fmt.Errorf("PS5 身份无效")
	}
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		cfg.Name = defaultUploadSourceName
	}
	if len(cfg.Name) > 32 {
		return cfg, nil, nil, fmt.Errorf("上传源名称过长")
	}
	for index := 0; index < len(cfg.Name); index++ {
		if cfg.Name[index] < 0x20 || cfg.Name[index] >= 0x7f {
			return cfg, nil, nil, fmt.Errorf("上传源名称只能包含可打印 ASCII 字符")
		}
	}
	cfg.DeviceID = strings.ToLower(strings.TrimSpace(cfg.DeviceID))
	if cfg.DeviceID == "" {
		cfg.DeviceID = defaultUploadSourceDeviceID
	}
	if !pairingDeviceIDPattern.MatchString(cfg.DeviceID) {
		return cfg, nil, nil, fmt.Errorf("上传源设备 ID 无效")
	}
	deviceID, err := decodeHexFixed(cfg.DeviceID, 6)
	if err != nil {
		return cfg, nil, nil, fmt.Errorf("上传源设备 ID 无效")
	}
	if cfg.CommandPort == 0 {
		cfg.CommandPort = defaultPairingCommandPort
	}
	if cfg.DataPort == 0 {
		cfg.DataPort = cfg.CommandPort + 1
	}
	if cfg.DiscoveryPort == 0 {
		cfg.DiscoveryPort = cfg.CommandPort + 2
	}
	for _, port := range []int{cfg.CommandPort, cfg.DataPort, cfg.DiscoveryPort} {
		if port < 1 || port > 65535 {
			return cfg, nil, nil, fmt.Errorf("上传端口无效")
		}
	}
	if cfg.CommandPort == cfg.DataPort || cfg.CommandPort == cfg.DiscoveryPort || cfg.DataPort == cfg.DiscoveryPort {
		return cfg, nil, nil, fmt.Errorf("上传端口不能重复")
	}
	return cfg, hostIP, deviceID, nil
}

func decodeHexFixed(value string, size int) ([]byte, error) {
	if len(value) != size*2 {
		return nil, fmt.Errorf("invalid hex length")
	}
	result := make([]byte, size)
	for index := range result {
		high, okHigh := hexNibble(value[index*2])
		low, okLow := hexNibble(value[index*2+1])
		if !okHigh || !okLow {
			return nil, fmt.Errorf("invalid hex")
		}
		result[index] = high<<4 | low
	}
	return result, nil
}

func hexNibble(value byte) (byte, bool) {
	switch {
	case value >= '0' && value <= '9':
		return value - '0', true
	case value >= 'a' && value <= 'f':
		return value - 'a' + 10, true
	case value >= 'A' && value <= 'F':
		return value - 'A' + 10, true
	default:
		return 0, false
	}
}

func validateUploadSourcePayload(payload UploadSourcePayload) (map[uploadSourceFileKey]struct{}, int, int64, error) {
	if len(payload.Metadata) == 0 {
		return nil, 0, 0, fmt.Errorf("上传缺少 metadata.db")
	}
	if len(payload.Entries) == 0 {
		return nil, 0, 0, fmt.Errorf("上传没有存档条目")
	}
	expected := make(map[uploadSourceFileKey]struct{})
	totalFiles := 0
	var totalBytes int64
	for entryID, entry := range payload.Entries {
		if len(entry.FinalHeader) != uploadSourceFileHeaderSize ||
			binary.LittleEndian.Uint32(entry.FinalHeader[0:4]) != 0x35504647 ||
			binary.LittleEndian.Uint32(entry.FinalHeader[4:8]) != entryID ||
			entry.FinalHeader[274] == 0 {
			return nil, 0, 0, fmt.Errorf("上传条目 %d 的结束文件头无效", entryID)
		}
		if len(entry.Files) == 0 {
			return nil, 0, 0, fmt.Errorf("上传条目 %d 没有文件", entryID)
		}
		seen := make(map[string]struct{}, len(entry.Files))
		for _, file := range entry.Files {
			if file.Name == "" {
				return nil, 0, 0, fmt.Errorf("上传文件缺少名称")
			}
			if _, exists := seen[file.Name]; exists {
				return nil, 0, 0, fmt.Errorf("上传条目 %d 包含重复文件：%s", entryID, file.Name)
			}
			seen[file.Name] = struct{}{}
			if len(file.Header) != uploadSourceFileHeaderSize ||
				binary.LittleEndian.Uint32(file.Header[0:4]) != 0x35504647 ||
				binary.LittleEndian.Uint32(file.Header[4:8]) != entryID ||
				file.Header[274] != 0 ||
				binary.LittleEndian.Uint64(file.Header[240:248]) != uint64(file.Size) {
				return nil, 0, 0, fmt.Errorf("上传文件头无效：%s", file.Name)
			}
			info, err := os.Stat(file.Path)
			if err != nil || info.IsDir() || info.Size() != file.Size {
				return nil, 0, 0, fmt.Errorf("上传文件缺失或大小已变化：%s", file.Name)
			}
			expected[uploadSourceFileKey{EntryID: entryID, Name: file.Name}] = struct{}{}
			totalFiles++
			totalBytes += file.Size
		}
	}
	return expected, totalFiles, totalBytes, nil
}

func (s *uploadSource) serveDiscovery(conn *net.UDPConn, hostIP net.IP, searchResponse, launchResponse string) {
	buffer := make([]byte, 2048)
	for {
		n, remote, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if s.cfg.Announce && isUDPConnectionReset(err) {
				continue
			}
			if s.cancelled() || errors.Is(err, net.ErrClosed) {
				return
			}
			s.fail(fmt.Errorf("等待 PS5 发现请求失败：%v", err))
			return
		}
		remoteIP := remote.IP.To4()
		if remoteIP == nil || !remoteIP.Equal(hostIP) {
			continue
		}
		fields := strings.Fields(string(buffer[:n]))
		if len(fields) == 0 {
			continue
		}
		var response string
		switch fields[0] {
		case "SRCH":
			s.announcer.noteSearch(remote)
			response = searchResponse
		case "LAUNCH4":
			response = launchResponse
		default:
			continue
		}
		_, _ = conn.WriteToUDP([]byte(response), remote)
	}
}

// sourceLinkLocalIPv6 returns a link-local IPv6 address on the adapter that
// carries the selected console's IPv4 traffic. Hardware ID 3 consoles use an
// extended source-info body whose data address is this link-local address.
func sourceLinkLocalIPv6(localIP net.IP) net.IP {
	local4 := localIP.To4()
	if local4 == nil {
		return nil
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		hasLocal := false
		var linkLocal net.IP
		for _, address := range addresses {
			var ip net.IP
			switch value := address.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if ip == nil {
				continue
			}
			if ipv4 := ip.To4(); ipv4 != nil {
				if ipv4.Equal(local4) {
					hasLocal = true
				}
			} else if linkLocal == nil && ip.IsLinkLocalUnicast() {
				linkLocal = append(net.IP(nil), ip.To16()...)
			}
		}
		if hasLocal && linkLocal != nil {
			return linkLocal
		}
	}
	return nil
}

func (s *uploadSource) acceptLoop(listener net.Listener, command bool, ipv6Data bool) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if s.cancelled() || errors.Is(err, net.ErrClosed) {
				return
			}
			s.fail(fmt.Errorf("等待 PS5 上传连接失败：%v", err))
			return
		}
		if s.runCtx.Err() != nil {
			_ = conn.Close()
			return
		}
		remote, ok := conn.RemoteAddr().(*net.TCPAddr)
		allowed := false
		if ok {
			if ipv4 := remote.IP.To4(); ipv4 != nil {
				allowed = ipv4.Equal(s.hostIP)
			} else if ipv6Data && remote.IP.IsLinkLocalUnicast() {
				allowed = true
			}
		}
		if !allowed {
			_ = conn.Close()
			continue
		}
		// The console has selected this source; stop dynamic announcements
		// before any DT/service work. The transfer itself keeps its context.
		s.announcer.stopSending()
		s.wg.Add(1)
		go func(conn net.Conn) {
			defer s.wg.Done()
			if command {
				s.handleCommandConnection(conn)
			} else {
				s.handleDataConnection(conn)
			}
		}(conn)
	}
}

func (s *uploadSource) handleCommandConnection(conn net.Conn) {
	localIP := connLocalIPv4(conn)
	channel, err := AcceptDT(s.runCtx, conn, s.derive, true)
	if err != nil {
		if !s.cancelled() {
			s.fail(fmt.Errorf("PS5 上传控制通道握手失败：%v", err))
		}
		return
	}
	defer channel.Close()
	serveErr := s.serveCommand(channel, localIP)
	isReboot := s.isRebootSession(channel)
	if serveErr != nil && !s.cancelled() {
		s.fail(fmt.Errorf("PS5 上传控制通道失败：%v", serveErr))
	} else if isReboot {
		s.noteRebootSessionClosed(channel)
	} else {
		s.noteCommandClosed()
	}
}

func (s *uploadSource) handleDataConnection(conn net.Conn) {
	channel, err := AcceptDT(s.runCtx, conn, s.derive, false)
	if err != nil {
		if !s.cancelled() {
			s.fail(fmt.Errorf("PS5 上传数据通道握手失败：%v", err))
		}
		return
	}
	defer channel.Close()
	if err := s.serveData(channel); err != nil && !s.cancelled() {
		s.fail(fmt.Errorf("PS5 上传数据通道失败：%v", err))
	}
}

func connLocalIPv4(conn net.Conn) net.IP {
	if address, ok := conn.LocalAddr().(*net.TCPAddr); ok && address.IP.To4() != nil {
		return address.IP.To4()
	}
	return nil
}

func (s *uploadSource) serveCommand(channel *DTChannel, localIP net.IP) error {
	for {
		header, err := readUploadSourceHeader(s.runCtx, channel)
		if err != nil {
			if isUploadConnectionClosed(err) {
				return nil
			}
			return err
		}
		if header.Command == 0x92 && header.Size == 4_000_000 {
			if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, nil); err != nil {
				return err
			}
			s.noteCommandReply(header.Command, channel)
			return nil
		}
		body, err := readUploadSourceBody(s.runCtx, channel, header.Size)
		if err != nil {
			return err
		}
		if header.Command == 0x91 || header.Command == 0x93 {
			if len(body) != 88 {
				return fmt.Errorf("PS5 上传授权请求长度无效")
			}
			info, err := s.consoleInfo(body, localIP)
			if err != nil {
				return err
			}
			if header.Command == 0x91 {
				if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 33, nil); err != nil {
					return err
				}
				if err := waitUploadSource(s.runCtx, uploadSourceFinishDelay); err != nil {
					return err
				}
			}
			if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, info); err != nil {
				return err
			}
			s.noteCommandReply(header.Command, channel)
			continue
		}
		result := uint32(0)
		responseBody := []byte(nil)
		switch header.Command {
		case 0xA1, 0x94, 0xB0, 0xB1, 0xB3, 0xB4:
		case 0x92:
			responseBody = body
		default:
			result = 2
		}
		if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, result, responseBody); err != nil {
			return err
		}
		if header.Command == 0xA1 {
			value := make([]byte, 4)
			binary.LittleEndian.PutUint32(value, 1000)
			if err := channel.Send(s.runCtx, value); err != nil {
				return err
			}
		}
		s.noteCommandReply(header.Command, channel)
		switch header.Command {
		case 0x91, 0x93, 0xA1, 0xB3:
			continue
		default:
			return nil
		}
	}
}

func (s *uploadSource) consoleInfo(request []byte, localIP net.IP) ([]byte, error) {
	if len(request) != 88 {
		return nil, fmt.Errorf("PS5 上传授权请求长度无效")
	}
	if len(s.hostID) != 6 || !bytes.Equal(request[32:38], s.hostID) {
		return nil, fmt.Errorf("PS5 上传授权与所选主机不匹配")
	}
	hardware := binary.LittleEndian.Uint32(request[44:48])
	if hardware < 1 || hardware > 3 {
		return nil, fmt.Errorf("PS5 上传授权中的硬件标识不受支持")
	}
	if localIP == nil || localIP.To4() == nil {
		return nil, fmt.Errorf("无法确定上传数据地址")
	}
	extended := hardware == 3 && s.ipv6Addr != nil && s.ipv6Addr.To16() != nil
	info := make([]byte, 72)
	copy(info[0:6], s.deviceID)
	info[6] = 1
	binary.LittleEndian.PutUint32(info[8:12], hardware)
	binary.LittleEndian.PutUint32(info[12:16], binary.LittleEndian.Uint32(request[48:52]))
	if extended {
		binary.LittleEndian.PutUint16(info[16:18], 0)
	} else {
		binary.LittleEndian.PutUint16(info[16:18], 1)
	}
	binary.LittleEndian.PutUint16(info[18:20], 1)
	copy(info[20:37], request[56:73])
	versionA := binary.LittleEndian.Uint32(request[76:80])
	versionB := binary.LittleEndian.Uint32(request[84:88])
	binary.LittleEndian.PutUint32(info[32:36], versionA)
	if extended {
		binary.LittleEndian.PutUint32(info[40:44], versionA)
		binary.LittleEndian.PutUint32(info[48:52], 1)
		binary.LittleEndian.PutUint32(info[52:56], versionB)
		copy(info[56:72], s.ipv6Addr.To16())
	} else {
		binary.LittleEndian.PutUint32(info[40:44], 1)
		binary.LittleEndian.PutUint32(info[44:48], versionB)
		address := make([]byte, 16)
		copy(address[10:12], []byte{0xff, 0xff})
		copy(address[12:16], localIP.To4())
		copy(info[48:64], address)
	}
	return info, nil
}

func (s *uploadSource) serveData(channel *DTChannel) error {
	for {
		header, err := readUploadSourceHeader(s.runCtx, channel)
		if err != nil {
			if isUploadConnectionClosed(err) {
				if s.areFilesReady() {
					s.noteDataClosed()
					return nil
				}
				return err
			}
			return err
		}
		if header.Command == 0x92 {
			if header.Size > dtMaxBodySize {
				return fmt.Errorf("PS5 上传测速请求过大")
			}
			responseHeader := make([]byte, uploadSourceHeaderSize)
			responseHeader[0] = header.Command
			responseHeader[1] = header.Sub
			binary.LittleEndian.PutUint16(responseHeader[2:4], header.Version)
			binary.LittleEndian.PutUint64(responseHeader[8:16], header.Size)
			if err := channel.Send(s.runCtx, responseHeader); err != nil {
				return err
			}
			remaining := header.Size
			for remaining > 0 {
				part, err := channel.Receive(s.runCtx)
				if err != nil {
					return err
				}
				if len(part) == 0 || uint64(len(part)) > remaining {
					return fmt.Errorf("PS5 上传测速数据无效")
				}
				if err := channel.Send(s.runCtx, part); err != nil {
					return err
				}
				remaining -= uint64(len(part))
			}
			return nil
		}
		body, err := readUploadSourceBody(s.runCtx, channel, header.Size)
		if err != nil {
			return err
		}
		switch header.Command {
		case 0xA0:
			// The console source emulation acknowledges preparation with
			// several 0x23 busy results before the final success result.
			for step := 0; step <= 6; step++ {
				result := uint32(0x23)
				if step == 6 {
					result = 0
				}
				response := make([]byte, uploadSourceHeaderSize)
				response[0] = header.Command
				response[1] = header.Sub
				binary.LittleEndian.PutUint16(response[2:4], header.Version)
				binary.LittleEndian.PutUint32(response[4:8], result)
				if err := channel.Send(s.runCtx, response); err != nil {
					return err
				}
			}
		case 0xB2:
			if err := s.serveB2(channel, header, body); err != nil {
				return err
			}
		case 0xB4:
			if err := s.serveB4(channel, header, body); err != nil {
				return err
			}
		case 0xB5:
			if err := s.serveB5(channel, header, body); err != nil {
				return err
			}
		case 0xB1, 0xB3:
			if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, nil); err != nil {
				return err
			}
			if header.Command == 0xB3 {
				s.noteDataFinished()
				return nil
			}
		default:
			_ = channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 2, nil)
			return fmt.Errorf("PS5 上传数据命令不受支持：0x%02x", header.Command)
		}
	}
}

func (s *uploadSource) serveB2(channel *DTChannel, header uploadSourceHeader, body []byte) error {
	if len(body) < 4 {
		return fmt.Errorf("PS5 上传目录请求过短")
	}
	requestType := binary.LittleEndian.Uint32(body[0:4])
	if requestType == 1 {
		if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, s.payload.Metadata); err != nil {
			return err
		}
		return nil
	}
	if requestType != 2 && requestType != 3 {
		return fmt.Errorf("PS5 上传目录请求类型不受支持：%d", requestType)
	}
	if len(body) < 8 {
		return fmt.Errorf("PS5 上传文件请求过短")
	}
	entryID := binary.LittleEndian.Uint32(body[4:8])
	entry, ok := s.payload.Entries[entryID]
	if !ok {
		return channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 2, nil)
	}
	if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, nil); err != nil {
		return err
	}
	for _, file := range entry.Files {
		if requestType == 3 {
			if err := channel.Send(s.runCtx, file.Header); err != nil {
				return err
			}
			continue
		}
		if err := channel.Send(s.runCtx, file.Header); err != nil {
			return err
		}
		source, err := os.Open(file.Path)
		if err != nil {
			return fmt.Errorf("无法读取上传文件：%s", file.Name)
		}
		info, statErr := source.Stat()
		if statErr != nil || info.IsDir() || info.Size() != file.Size {
			_ = source.Close()
			return fmt.Errorf("上传文件大小已变化：%s", file.Name)
		}
		buffer := make([]byte, dtBodyChunkSize)
		sent := int64(0)
		for sent < file.Size {
			count := int64(len(buffer))
			if remaining := file.Size - sent; remaining < count {
				count = remaining
			}
			if _, err := io.ReadFull(source, buffer[:count]); err != nil {
				_ = source.Close()
				return fmt.Errorf("读取上传文件失败：%s", file.Name)
			}
			if err := channel.Send(s.runCtx, buffer[:count]); err != nil {
				_ = source.Close()
				return err
			}
			sent += count
			s.emitPartialProgress(entryID, file.Name, sent, file.Size)
		}
		_ = source.Close()
		s.noteFileCompleted(uploadSourceFileKey{EntryID: entryID, Name: file.Name}, file.Size)
	}
	if err := channel.Send(s.runCtx, entry.FinalHeader); err != nil {
		return err
	}
	if requestType == 2 {
		s.noteEntryFinalized(entryID)
	}
	return nil
}

func (s *uploadSource) serveB4(channel *DTChannel, header uploadSourceHeader, body []byte) error {
	if len(body) < 16 || binary.LittleEndian.Uint64(body[8:16]) > 4096 {
		return fmt.Errorf("PS5 上传 GRP5 请求无效")
	}
	key := binary.LittleEndian.Uint32(body[0:4])
	size := binary.LittleEndian.Uint64(body[8:16])
	if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, nil); err != nil {
		return err
	}
	descriptor := make([]byte, 24)
	binary.LittleEndian.PutUint32(descriptor[0:4], uploadSourceGRP5Magic)
	copy(descriptor[4:8], body[0:4])
	binary.LittleEndian.PutUint64(descriptor[8:16], uint64(body[4]))
	copy(descriptor[16:24], body[8:16])
	if err := channel.Send(s.runCtx, descriptor); err != nil {
		return err
	}
	value := make([]byte, size)
	if key == 0x02020000 && size >= 4 {
		binary.LittleEndian.PutUint32(value[0:4], 1)
	}
	return channel.Send(s.runCtx, value)
}

func (s *uploadSource) serveB5(channel *DTChannel, header uploadSourceHeader, body []byte) error {
	if len(body) != 24 {
		return fmt.Errorf("PS5 上传用户注册表请求无效")
	}
	userID := binary.LittleEndian.Uint32(body[0:4])
	key := binary.LittleEndian.Uint32(body[4:8])
	valueType := binary.LittleEndian.Uint32(body[8:12])
	size := binary.LittleEndian.Uint64(body[16:24])
	if size > 4096 {
		return fmt.Errorf("PS5 上传用户注册表请求过大")
	}
	var value []byte
	if key == 0x8c0 {
		if stored, ok := s.payload.Registries[userID]; ok {
			value = make([]byte, size)
			copy(value, stored)
		}
	} else if key == 0x101 && valueType == 1 {
		if login, ok := s.payload.Logins[userID]; ok && login != "" {
			value = make([]byte, size)
			copy(value, []byte(login))
			if int(size) > len(login) {
				value[len(login)] = 0
			}
		}
	}
	if value == nil {
		value = make([]byte, size)
	}
	if err := channel.Respond(s.runCtx, header.Command, header.Sub, header.Version, 0, nil); err != nil {
		return err
	}
	descriptor := make([]byte, 24)
	binary.LittleEndian.PutUint32(descriptor[0:4], uploadSourceRegistryMagic)
	copy(descriptor[4:16], body[0:12])
	binary.LittleEndian.PutUint64(descriptor[16:24], uint64(len(value)))
	if err := channel.Send(s.runCtx, descriptor); err != nil {
		return err
	}
	return channel.Send(s.runCtx, value)
}

func readUploadSourceHeader(ctx context.Context, channel *DTChannel) (uploadSourceHeader, error) {
	record, err := channel.Receive(ctx)
	if err != nil {
		return uploadSourceHeader{}, err
	}
	if len(record) != uploadSourceHeaderSize {
		return uploadSourceHeader{}, errDTInvalidRecord
	}
	return uploadSourceHeader{
		Command: record[0],
		Sub:     record[1],
		Version: binary.LittleEndian.Uint16(record[2:4]),
		Flags:   binary.LittleEndian.Uint32(record[4:8]),
		Size:    binary.LittleEndian.Uint64(record[8:16]),
	}, nil
}

func readUploadSourceBody(ctx context.Context, channel *DTChannel, size uint64) ([]byte, error) {
	if size > dtMaxBodySize {
		return nil, fmt.Errorf("上传协议正文过大")
	}
	if size == 0 {
		return nil, nil
	}
	body := make([]byte, 0, int(size))
	for uint64(len(body)) < size {
		part, err := channel.Receive(ctx)
		if err != nil {
			return nil, err
		}
		if len(part) == 0 || uint64(len(part))+uint64(len(body)) > size {
			return nil, fmt.Errorf("上传协议正文长度无效")
		}
		body = append(body, part...)
	}
	return body, nil
}

func isUploadConnectionClosed(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var networkError net.Error
	return errors.As(err, &networkError)
}

func waitUploadSource(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *uploadSource) cancelled() bool {
	select {
	case <-s.stop:
		return true
	default:
	}
	return s.runCtx.Err() != nil
}

func (s *uploadSource) stopped() bool {
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

func (s *uploadSource) fail(err error) {
	if err == nil || s.stopped() {
		return
	}
	s.finish(err)
}

func (s *uploadSource) finish(err error) {
	s.finishOnce.Do(func() {
		close(s.stop)
		s.result <- err
		s.cancel()
	})
}

func (s *uploadSource) complete() {
	s.completeOnce.Do(func() {
		if s.stopped() {
			return
		}
		s.emitProgress(s.progressSnapshot("complete", 0, "", 0, 0))
		s.finish(nil)
	})
}

func (s *uploadSource) checkCompletion() {
	s.mu.Lock()
	done := s.filesReady && s.dataFinished &&
		((s.normalFinish && !s.rebootRequested) || s.rebootClosed || s.dataClosed ||
			(s.commandClosed && !s.rebootRequested))
	s.mu.Unlock()
	if done {
		s.complete()
	}
}

func (s *uploadSource) refreshFilesReadyLocked() {
	if len(s.completedFiles) == len(s.expectedFiles) &&
		len(s.finalizedEntries) == len(s.expectedEntries) {
		s.filesReady = true
	}
}

func (s *uploadSource) noteFileCompleted(key uploadSourceFileKey, size int64) {
	s.mu.Lock()
	if _, expected := s.expectedFiles[key]; expected {
		if _, done := s.completedFiles[key]; !done {
			s.completedFiles[key] = struct{}{}
			s.filesDone++
			s.bytesDone += size
		}
	}
	s.refreshFilesReadyLocked()
	s.mu.Unlock()
	s.emitProgress(s.progressSnapshot("transferring", key.EntryID, key.Name, size, size))
	s.checkCompletion()
}

func (s *uploadSource) noteEntryFinalized(entryID uint32) {
	s.mu.Lock()
	if _, expected := s.expectedEntries[entryID]; expected {
		s.finalizedEntries[entryID] = struct{}{}
	}
	s.refreshFilesReadyLocked()
	s.mu.Unlock()
	s.checkCompletion()
}

func (s *uploadSource) noteDataFinished() {
	s.mu.Lock()
	s.dataFinished = true
	s.mu.Unlock()
	s.checkCompletion()
}

func (s *uploadSource) noteDataClosed() {
	s.mu.Lock()
	if s.filesReady {
		s.dataFinished = true
		s.dataClosed = true
	}
	s.mu.Unlock()
	s.checkCompletion()
}

func (s *uploadSource) noteCommandReply(command byte, channel *DTChannel) {
	s.mu.Lock()
	switch command {
	case 0xB3:
		s.dataFinished = true
	case 0x94:
		s.normalFinish = true
	case 0xB0:
		s.rebootRequested = true
	case 0x93:
		if s.rebootRequested {
			s.rebootSession = channel
		}
	}
	s.mu.Unlock()
	s.checkCompletion()
}

func (s *uploadSource) noteCommandClosed() {
	s.mu.Lock()
	s.commandClosed = true
	s.mu.Unlock()
	s.checkCompletion()
}

func (s *uploadSource) isRebootSession(channel *DTChannel) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rebootSession == channel
}

func (s *uploadSource) noteRebootSessionClosed(channel *DTChannel) {
	s.mu.Lock()
	if s.rebootSession == channel {
		s.rebootClosed = true
	}
	s.mu.Unlock()
	s.checkCompletion()
}

func (s *uploadSource) areFilesReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filesReady
}

func (s *uploadSource) progressSnapshot(stage string, entryID uint32, file string, fileBytes, fileTotal int64) UploadSourceProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	bytesDone := s.bytesDone
	if fileBytes > 0 && !s.filesCounted(entryID, file) {
		bytesDone += fileBytes
	}
	return UploadSourceProgress{
		Stage:      stage,
		FilesDone:  s.filesDone,
		FilesTotal: s.totalFiles,
		BytesDone:  bytesDone,
		BytesTotal: s.totalBytes,
		EntryID:    entryID,
		File:       file,
		FileBytes:  fileBytes,
		FileTotal:  fileTotal,
	}
}

func (s *uploadSource) filesCounted(entryID uint32, name string) bool {
	_, done := s.completedFiles[uploadSourceFileKey{EntryID: entryID, Name: name}]
	return done
}

func (s *uploadSource) emitProgress(progress UploadSourceProgress) {
	if s.progress == nil {
		return
	}
	s.progressMu.Lock()
	s.progress(progress)
	s.progressMu.Unlock()
}

func (s *uploadSource) emitPartialProgress(entryID uint32, name string, sent, size int64) {
	s.mu.Lock()
	filesDone := s.filesDone
	bytesDone := s.bytesDone
	filesTotal := s.totalFiles
	bytesTotal := s.totalBytes
	s.mu.Unlock()
	s.emitProgress(UploadSourceProgress{
		Stage:      "transferring",
		FilesDone:  filesDone,
		FilesTotal: filesTotal,
		BytesDone:  bytesDone + sent,
		BytesTotal: bytesTotal,
		EntryID:    entryID,
		File:       name,
		FileBytes:  sent,
		FileTotal:  size,
	})
}
