package ps5

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

const (
	transferControlPort = 1004
	transferDataPort    = 1005
	transferLaunchWait  = 3 * time.Second
	transferInitWait    = 250 * time.Millisecond
	transferDataRetry   = 500 * time.Millisecond
	transferMetadataMin = 100
)

const (
	TransferStageChecking    = "checking_console"
	TransferStageNeedPower   = "need_power"
	TransferStageConnecting  = "connecting"
	TransferStageReadingList = "reading_list"
)

const (
	transferLaunchProbe  = "LAUNCH4 * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n"
	transferPowerMessage = "按住 PS5 电源键，听到鸣响后立即松开"
)

type TransferConfig struct {
	Network       NetworkProfile
	Host          string
	HostID        string
	Firmware      string
	Prefix        [32]byte
	ControlPort   int
	DataPort      int
	DiscoveryPort int
	HardwareID    uint32
}

type TransferStage func(stage, message string)

func transferStage(stage func(string, string), name, message string) {
	if stage != nil {
		stage(name, message)
	}
}

func transferPowerRequest(cfg TransferConfig, firmware uint32) ([]byte, error) {
	hostID, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(cfg.HostID)))
	if err != nil || len(hostID) != 6 {
		return nil, fmt.Errorf("PS5 身份无效")
	}
	power := make([]byte, 88)
	copy(power[:32], cfg.Prefix[:])
	copy(power[32:38], hostID)
	hardware := cfg.HardwareID
	if hardware < 1 || hardware > 3 {
		hardware = 3
		if strings.EqualFold(strings.TrimSpace(cfg.HostID), "5C843CC6D727") {
			hardware = 2
		}
	}
	binary.LittleEndian.PutUint32(power[40:44], 0x12c)
	binary.LittleEndian.PutUint32(power[44:48], hardware)
	if firmware >= 0x14220000 {
		binary.LittleEndian.PutUint32(power[48:52], 0x284)
	} else {
		binary.LittleEndian.PutUint32(power[48:52], 0x282)
	}
	binary.LittleEndian.PutUint32(power[52:56], 1)
	power[56] = 110
	power[57] = 112
	binary.LittleEndian.PutUint32(power[76:80], firmware)
	binary.LittleEndian.PutUint32(power[80:84], 1)
	binary.LittleEndian.PutUint32(power[84:88], firmware)
	return power, nil
}

func wakeTransferService(ctx context.Context, host net.IP, port int, profiles ...NetworkProfile) error {
	profile := NetworkProfile{}
	if len(profiles) > 0 {
		profile = profiles[0]
	}
	conn, err := profile.listenUDP(ctx, &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := contextWatch(ctx, conn)
	defer stop()
	_ = conn.SetReadDeadline(time.Now().Add(transferLaunchWait))
	if _, err := conn.WriteToUDP([]byte(transferLaunchProbe), &net.UDPAddr{IP: host, Port: port}); err != nil {
		return err
	}
	buffer := make([]byte, maxPacketSize)
	for {
		n, remote, err := conn.ReadFromUDP(buffer)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var networkErr net.Error
			if errors.As(err, &networkErr) && networkErr.Timeout() {
				// The original client also falls back to an already-listening
				// transfer service when the console does not answer LAUNCH4.
				return nil
			}
			return err
		}
		if remote.IP.To4() != nil && remote.IP.To4().Equal(host) && n > 0 {
			// The IPv4 path is used for the control/data connections. The raw
			// response is intentionally not required to contain a host-address.
			return nil
		}
	}
}

// ReadConsoleMetadata opens one transfer session, reads metadata.db and
// returns the raw catalogue bytes. It deliberately does not send 0x94: that
// command asks the PS5 to finish the data-transfer session and may reboot it,
// so callers that intend to download must keep the session open and send it
// only after the backup is complete.
func ReadConsoleMetadata(ctx context.Context, cfg TransferConfig, derive DeriveKeys, onStage TransferStage) ([]byte, error) {
	session, err := OpenTransferSession(ctx, cfg, derive, onStage)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	transferStage(onStage, TransferStageReadingList, "正在读取存档目录")
	metadata, err := session.ReadMetadata(ctx)
	if err != nil {
		return nil, err
	}
	return metadata, nil
}
