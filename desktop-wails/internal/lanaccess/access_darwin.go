//go:build darwin && !ios

package lanaccess

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

func supported() bool { return true }

type configuredSession struct{}

func (*configuredSession) active() bool  { return false }
func (*configuredSession) state() string { return "configured" }
func (*configuredSession) close() error  { return nil }

// A connected UDP socket asks the OS to evaluate local-network access without
// sending a packet. This is a best-effort trigger, not an authorization check.
// Only the macOS dialog or System Settings can grant the user's permission.
func request() (session, error) {
	nics, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("无法读取本机网络接口：%w", err)
	}
	attempted := false
	for _, nic := range nics {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 || nic.Flags&net.FlagPointToPoint != 0 || nic.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addresses, _ := nic.Addrs()
		for _, address := range addresses {
			ip, subnet, err := net.ParseCIDR(address.String())
			if err != nil {
				continue
			}
			if ip.To4() == nil && !ip.IsLinkLocalUnicast() {
				continue
			}
			peer := append(net.IP(nil), ip...)
			peer[len(peer)-1] ^= 1
			if !subnet.Contains(peer) || peer.Equal(ip) {
				continue
			}
			if v4 := peer.To4(); v4 != nil {
				ones, bits := subnet.Mask.Size()
				if bits != 32 || ones > 30 {
					continue
				}
				network := ip.Mask(subnet.Mask).To4()
				broadcast := make(net.IP, 4)
				for i := range broadcast {
					broadcast[i] = network[i] | ^subnet.Mask[i]
				}
				if peer.Equal(network) || peer.Equal(broadcast) {
					continue
				}
			}
			network := "udp6"
			zone := nic.Name
			if peer.To4() != nil {
				network = "udp4"
				zone = ""
			}
			attempted = true
			conn, err := net.DialUDP(network, nil, &net.UDPAddr{IP: peer, Port: 9, Zone: zone})
			if err == nil {
				_ = conn.Close()
			}
			// The first call may be denied while the alert is still visible.
			// Do not report a denial or silently claim permission was granted.
		}
	}
	if !attempted {
		return nil, fmt.Errorf("没有可用的局域网连接，请先连接 Wi-Fi 或以太网")
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	bundle, err := macApplication(executable)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", macFirewallScript, bundle).CombinedOutput()
	if err != nil {
		if strings.Contains(string(output), "(-128)") {
			return nil, fmt.Errorf("macOS 管理员授权已取消，未更改应用防火墙规则")
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("等待 macOS 传入连接授权超时，请在系统设置中检查 xcsave")
		}
		return nil, fmt.Errorf("macOS 应用防火墙配置失败：%s", strings.TrimSpace(string(output)))
	}
	return &configuredSession{}, nil
}

func openSettings() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork").Run()
}

func openFirewallSettings() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", "x-apple.systempreferences:com.apple.preference.security?Firewall").Run()
}
