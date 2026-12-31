// Package ps5 contains the host-side PlayStation 5 networking code. The first
// migrated capability is local device discovery; pairing and transfer will add
// their own services on top of the same console identity.
package ps5

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultDiscoveryPort = 1006
	defaultTimeout       = 4 * time.Second
	sendInterval         = 800 * time.Millisecond
	maxPacketSize        = 2048
)

const discoveryProbe = "SRCH * HTTP/1.1\ndevice-discovery-protocol-version:00030000\n"

var (
	hostIDPattern   = regexp.MustCompile(`(?i)^[0-9a-f]{12}$`)
	firmwarePattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}$`)
)

// Console is the subset of the PS5 discovery response the desktop beta needs
// for its device picker. Extra fields can be added without breaking the UI.
type Console struct {
	Remembered  bool   `json:"remembered"`
	Online      bool   `json:"online"`
	Host        string `json:"host"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	HostID      string `json:"hostId"`
	Firmware    string `json:"firmware"`
	Version     string `json:"version"`
	RequestPort string `json:"requestPort"`
	Network     string `json:"network"`
	Address     string `json:"address"`
}

type discoveryRoute struct {
	bind      net.IP
	broadcast net.IP
}

type sendRoute struct {
	conn    *net.UDPConn
	targets []*net.UDPAddr
}

// DiscoveryConfig separates the local UDP reply listener from the console's
// discovery destination. Zero preserves the established ephemeral local port
// and the remote PS5 port 1006.
type DiscoveryConfig struct {
	Context       context.Context
	Network       NetworkProfile
	OnDiagnostics func(DiscoveryDiagnostics)
	testRoutes    func() ([]discoveryRoute, error)
	testSend      func(*net.UDPConn, []byte, *net.UDPAddr) (int, error)
	Target        string
	Timeout       time.Duration
	LocalPort     int
	RemotePort    int
}

func DiscoverWithConfig(cfg DiscoveryConfig) ([]Console, error) {
	found, _, err := DiscoverWithDiagnostics(cfg)
	return found, err
}

func Discover(target string, timeout time.Duration) ([]Console, error) {
	return DiscoverWithConfig(DiscoveryConfig{Target: target, Timeout: timeout})
}

func discover(target string, timeout time.Duration, port int, allowLoopback bool) ([]Console, error) {
	return discoverWithPorts(target, timeout, port, 0, allowLoopback)
}

func discoverWithPorts(target string, timeout time.Duration, port, localPort int, allowLoopback bool) ([]Console, error) {
	found, _, err := discoverConfigured(DiscoveryConfig{Target: target, Timeout: timeout, RemotePort: port, LocalPort: localPort}, allowLoopback)
	return found, err
}

func interfaceRoutes() []discoveryRoute {
	routes, _ := interfaceRoutesDetailed()
	return routes
}

func interfaceRoutesDetailed() ([]discoveryRoute, error) {
	var routes []discoveryRoute
	seen := map[string]bool{}
	interfaces, err := net.Interfaces()
	if err != nil {
		return routes, err
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			return routes, fmt.Errorf("网卡 %s 地址读取失败：%w", iface.Name, err)
		}
		for _, address := range addresses {
			ipNet, ok := address.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
				continue
			}
			mask := net.IP(ipNet.Mask).To4()
			if mask == nil {
				continue
			}
			broadcast := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				broadcast[i] = ip[i] | ^mask[i]
			}
			key := ip.String() + "|" + broadcast.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			routes = append(routes, discoveryRoute{bind: ip, broadcast: broadcast})
		}
	}
	return routes, nil
}

func parseDiscovery(packet []byte, host string, allowLoopback bool) (Console, bool) {
	console, reason := parseDiscoveryDetailed(packet, host, allowLoopback)
	return console, reason == ""
}

func parseDiscoveryDetailed(packet []byte, host string, allowLoopback bool) (Console, string) {
	if len(packet) < 8 {
		return Console{}, "truncated"
	}
	text := strings.ToValidUTF8(string(packet), "\uFFFD")
	if !strings.HasPrefix(text, "HTTP/1.1") {
		return Console{}, "not_http_response"
	}
	fields := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		split := strings.Index(line, ":")
		if split <= 0 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(line[:split]))
		value := strings.TrimSpace(line[split+1:])
		if name != "" {
			fields[name] = value
		}
	}
	console := Console{
		Host:        host,
		Name:        fields["host-name"],
		Type:        fields["host-type"],
		HostID:      fields["host-id"],
		Firmware:    fields["system-version"],
		Version:     displaySystemVersion(fields["system-version"]),
		RequestPort: fields["host-request-port"],
		Network:     fields["host-network"],
		Address:     fields["host-address"],
	}
	if console.Name == "" {
		console.Name = "PS5"
	}
	if console.Type == "" {
		console.Type = "PS5"
	}
	address := net.ParseIP(console.Host).To4()
	if address == nil || address.IsMulticast() || address.IsUnspecified() {
		return Console{}, "invalid_source"
	}
	if !allowLoopback && address.IsLoopback() {
		return Console{}, "loopback_source"
	}
	if !hostIDPattern.MatchString(console.HostID) {
		return Console{}, "invalid_host_id"
	}
	if !firmwarePattern.MatchString(console.Firmware) {
		return Console{}, "invalid_firmware"
	}
	return console, ""
}

func acceptConsole(console Console, allowLoopback bool) bool {
	address := net.ParseIP(console.Host).To4()
	if address == nil || address.IsMulticast() || address.IsUnspecified() {
		return false
	}
	if !allowLoopback && address.IsLoopback() {
		return false
	}
	return hostIDPattern.MatchString(console.HostID) && firmwarePattern.MatchString(console.Firmware)
}

// displaySystemVersion turns the discovery protocol's 8-character decimal
// system-version (for example "14220000") into the PS5 settings label ("14.22").
// The trailing digits are build metadata and are not part of the displayed
// major.minor label. Non-decimal values fall back to the raw identifier.
func displaySystemVersion(firmware string) string {
	if len(firmware) != 8 {
		return firmware
	}
	for i := 0; i < len(firmware); i++ {
		if firmware[i] < '0' || firmware[i] > '9' {
			return firmware
		}
	}
	return firmware[:2] + "." + firmware[2:4]
}
