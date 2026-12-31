package ps5

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"regexp"
	"strings"
)

const (
	// PairingSourceName identifies this PC in the console's transfer list.
	PairingSourceName         = "xcsaveps5 Pairing"
	defaultPairingDeviceID    = "020000000001"
	defaultPairingCommandPort = 1004
	defaultPairingDiscPort    = 1006
)

var (
	pairingDeviceIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{12}$`)
)

// Stage names are shared with the desktop host so the UI and logs can speak
// about the same pairing state without parsing messages.
const (
	PairStagePreparing = "preparing"
	PairStageWaiting   = "waiting"
	PairStageReading   = "reading"
	PairStagePaired    = "paired"
)

const (
	pairingWaitingMessage = "在 PS5 的数据传输列表中选择「" + PairingSourceName + "」"
	pairingReadingMessage = "PS5 已连接，正在读取配对请求"
)

type PairingStage func(stage, message string)

type PairingConfig struct {
	Network       NetworkProfile
	Host          string
	HostID        string
	Firmware      string
	CommandPort   int
	DiscoveryPort int
	DeviceID      string
	// Announce sends the established source response only to the selected
	// console's dynamic discovery ports when it cannot reach local UDP 1006.
	Announce bool
}

type PairingResult struct {
	Prefix  [32]byte
	Version uint16
}

// localAddressFor returns the IPv4 address the host would use to reach the
// selected console. Dialing UDP sends no packet and only asks the OS for a
// route. The pairing advertisement embeds this address in LAUNCH4 replies.
func localAddressFor(host net.IP, port int) (net.IP, error) {
	return localAddressForNetwork(context.Background(), NetworkProfile{}, host, port)
}

func localAddressForNetwork(ctx context.Context, profile NetworkProfile, host net.IP, port int) (net.IP, error) {
	if profile.Configured() {
		if local := profile.localIPv4(host); local != nil {
			return local, nil
		}
		return nil, fmt.Errorf("选定网络没有可用 IPv4 地址")
	}
	conn, err := profile.dial(ctx, "udp4", (&net.UDPAddr{IP: host, Port: port}).String())
	if err != nil {
		return nil, fmt.Errorf("无法确定通往 PS5 的网卡：%v", err)
	}
	defer conn.Close()
	local := conn.LocalAddr().(*net.UDPAddr).IP.To4()
	if local == nil || local.IsUnspecified() {
		return nil, fmt.Errorf("无法确定通往 PS5 的网卡")
	}
	return local, nil
}

func pairingAdvertisement(deviceID string, commandPort int, name, firmware string, localIP net.IP) (string, string) {
	common := fmt.Sprintf(
		"HTTP/1.1 200 Ok\nhost-id:%s\nhost-request-port:%d\ndevice-discovery-protocol-version:00030010\n",
		deviceID, commandPort,
	)
	search := fmt.Sprintf(
		"%shost-type:PS5\nhost-name:%s\nsystem-version:%s\n",
		common, name, firmware,
	)
	ip := localIP.To4()
	if ip == nil {
		ip = net.IPv4zero.To4()
	}
	address := make([]byte, 0, 16)
	address = append(address, make([]byte, 10)...)
	address = append(address, 0xff, 0xff)
	address = append(address, ip...)
	launch := fmt.Sprintf(
		"%shost-network:0\nhost-address:%s\n",
		common, hex.EncodeToString(address),
	)
	return search, launch
}

// Pair advertises this PC to the selected PS5, performs the DT handshake
// using keys derived from the personal save service, validates the pairing
// request, and returns its 32-byte pairing prefix. Read/download/upload are out
// of scope for this phase.
func Pair(ctx context.Context, cfg PairingConfig, derive DeriveKeys, onStage PairingStage) (PairingResult, error) {
	stage := func(name, message string) {
		if onStage != nil {
			onStage(name, message)
		}
	}
	if derive == nil {
		return PairingResult{}, fmt.Errorf("缺少存档服务密钥回调")
	}
	hostIP := net.ParseIP(strings.TrimSpace(cfg.Host))
	if hostIP == nil || hostIP.To4() == nil {
		return PairingResult{}, fmt.Errorf("PS5 地址无效")
	}
	hostIP = hostIP.To4()
	if cfg.Announce && !validAnnouncementPeer(hostIP) {
		return PairingResult{}, fmt.Errorf("公告目标必须是选定 PS5 的单播 IPv4 地址")
	}
	hostID := strings.ToLower(strings.TrimSpace(cfg.HostID))
	if !hostIDPattern.MatchString(hostID) {
		return PairingResult{}, fmt.Errorf("PS5 身份无效")
	}
	firmware := strings.TrimSpace(cfg.Firmware)
	if !firmwarePattern.MatchString(firmware) {
		return PairingResult{}, fmt.Errorf("PS5 系统版本无效")
	}
	hostIDBytes, err := hex.DecodeString(hostID)
	if err != nil || len(hostIDBytes) != 6 {
		return PairingResult{}, fmt.Errorf("PS5 身份无效")
	}
	commandPort := cfg.CommandPort
	if commandPort == 0 {
		commandPort = defaultPairingCommandPort
	}
	discoveryPort := cfg.DiscoveryPort
	if discoveryPort == 0 {
		discoveryPort = defaultPairingDiscPort
	}
	if commandPort < 1 || commandPort > 65535 || discoveryPort < 1 || discoveryPort > 65535 ||
		commandPort == discoveryPort {
		return PairingResult{}, fmt.Errorf("配对端口无效")
	}
	deviceID := strings.ToLower(strings.TrimSpace(cfg.DeviceID))
	if deviceID == "" {
		deviceID = defaultPairingDeviceID
	}
	if !pairingDeviceIDPattern.MatchString(deviceID) {
		return PairingResult{}, fmt.Errorf("本机配对身份无效")
	}
	localIP, err := localAddressForNetwork(ctx, cfg.Network, hostIP, commandPort)
	if err != nil {
		return PairingResult{}, err
	}
	searchResponse, launchResponse := pairingAdvertisement(deviceID, commandPort, PairingSourceName, firmware, localIP)
	stage(PairStagePreparing, "正在准备配对监听")

	tcp, err := cfg.Network.listenTCP(ctx, "tcp4", (&net.TCPAddr{IP: net.IPv4zero, Port: commandPort}).String())
	if err != nil {
		return PairingResult{}, fmt.Errorf("无法监听配对端口 %d（可能已被占用）：%v", commandPort, err)
	}
	tcpListener := tcp.(*net.TCPListener)
	defer tcpListener.Close()
	udpConn, err := cfg.Network.listenUDP(ctx, &net.UDPAddr{IP: net.IPv4zero, Port: discoveryPort})
	if err != nil {
		return PairingResult{}, fmt.Errorf("无法监听发现端口 %d（可能已被占用）：%v", discoveryPort, err)
	}

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = tcpListener.Close()
			_ = udpConn.Close()
		case <-stopWatch:
		}
	}()
	defer close(stopWatch)

	udpDone := make(chan struct{})
	var announcer *discoveryAnnouncer
	go func() {
		defer close(udpDone)
		buffer := make([]byte, maxPacketSize)
		for {
			n, remote, err := udpConn.ReadFromUDP(buffer)
			if err != nil {
				if cfg.Announce && isUDPConnectionReset(err) {
					continue
				}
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
				response = searchResponse
			case "LAUNCH4":
				response = launchResponse
			default:
				continue
			}
			_, _ = udpConn.WriteToUDP([]byte(response), remote)
		}
	}()
	defer func() {
		_ = udpConn.Close()
		announcer.stopSending()
		announcer.waitStopped()
		<-udpDone
	}()
	if cfg.Announce {
		announcer = startDiscoveryAnnouncements(ctx, udpConn, hostIP, searchResponse, false, func(error) { tcpListener.Close(); udpConn.Close() })
	}
	stage(PairStageWaiting, pairingWaitingMessage)

	// Accept only the selected console. Other LAN peers that connect to the
	// announced port are rejected without consuming the pairing slot.
	var connection *net.TCPConn
	for {
		candidate, err := tcpListener.AcceptTCP()
		if err != nil {
			if failure := announcer.failed(); failure != nil {
				return PairingResult{}, fmt.Errorf("发送 PS5 配对公告失败：%v", failure)
			}
			if ctx.Err() != nil {
				return PairingResult{}, ctx.Err()
			}
			return PairingResult{}, fmt.Errorf("等待 PS5 连接失败：%v", err)
		}
		remote := candidate.RemoteAddr().(*net.TCPAddr).IP.To4()
		if remote != nil && remote.Equal(hostIP) {
			connection = candidate
			break
		}
		_ = candidate.Close()
	}
	defer connection.Close()

	// Stop advertising once the console has connected.
	announcer.stopSending()
	_ = udpConn.Close()
	stage(PairStageReading, pairingReadingMessage)
	channel, err := AcceptDT(ctx, connection, derive, true)
	if err != nil {
		if ctx.Err() != nil {
			return PairingResult{}, ctx.Err()
		}
		return PairingResult{}, fmt.Errorf("DT 握手失败：%v", err)
	}
	defer channel.Close()

	headerRecord, err := channel.Receive(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return PairingResult{}, ctx.Err()
		}
		return PairingResult{}, fmt.Errorf("读取配对请求失败：%v", err)
	}
	if len(headerRecord) != 16 {
		return PairingResult{}, fmt.Errorf("配对请求头无效")
	}
	command := headerRecord[0]
	bodySize := binary.LittleEndian.Uint64(headerRecord[8:16])
	if command != 0x91 || bodySize != 88 {
		return PairingResult{}, fmt.Errorf("不是 PS5 配对请求")
	}
	body := make([]byte, 0, 88)
	for uint64(len(body)) < bodySize {
		part, err := channel.Receive(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return PairingResult{}, ctx.Err()
			}
			return PairingResult{}, fmt.Errorf("读取配对请求正文失败：%v", err)
		}
		if len(part) == 0 || uint64(len(body))+uint64(len(part)) > bodySize {
			return PairingResult{}, fmt.Errorf("配对请求正文无效")
		}
		body = append(body, part...)
	}
	if !bytes.Equal(body[32:38], hostIDBytes) {
		return PairingResult{}, fmt.Errorf("配对请求与所选 PS5 不匹配")
	}
	var result PairingResult
	copy(result.Prefix[:], body[:32])
	result.Version = 0x130
	stage(PairStagePaired, "配对已完成，可以准备读取存档")
	return result, nil
}
