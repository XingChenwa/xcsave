package ps5

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

type LocalAddress struct {
	Address      string `json:"address"`
	PrefixLength int    `json:"prefixLength"`
}

// NetworkProfile is a per-operation snapshot supplied by the native platform.
// It never changes process-wide routing or the save service HTTP network.
type NetworkProfile struct {
	AndroidNetworkHandle string         `json:"androidNetworkHandle,omitempty"`
	InterfaceName        string         `json:"interfaceName,omitempty"`
	LocalAddresses       []LocalAddress `json:"localAddresses,omitempty"`
}

func NormalizeNetwork(p NetworkProfile) (NetworkProfile, error) {
	p.AndroidNetworkHandle = strings.TrimSpace(p.AndroidNetworkHandle)
	if p.AndroidNetworkHandle != "" {
		handle, err := strconv.ParseUint(p.AndroidNetworkHandle, 10, 64)
		if err != nil {
			return p, fmt.Errorf("Android 网络句柄必须是十进制 uint64 字符串")
		}
		if handle == 0 {
			p.AndroidNetworkHandle = ""
		} else {
			p.AndroidNetworkHandle = strconv.FormatUint(handle, 10)
		}
	}
	if len(p.InterfaceName) > 128 || strings.ContainsAny(p.InterfaceName, "\x00\r\n") {
		return p, fmt.Errorf("网络接口名称无效")
	}
	if len(p.LocalAddresses) > 64 {
		return p, fmt.Errorf("网络地址过多")
	}
	addresses := []LocalAddress{}
	seen := map[string]bool{}
	for _, item := range p.LocalAddresses {
		address, err := netip.ParseAddr(strings.TrimSpace(item.Address))
		if err != nil {
			return p, fmt.Errorf("本机网络地址无效")
		}
		address = address.WithZone("").Unmap()
		bits := 128
		if address.Is4() {
			bits = 32
		}
		if item.PrefixLength < 0 || item.PrefixLength > bits || address.IsUnspecified() || address.IsMulticast() {
			return p, fmt.Errorf("本机网络前缀或地址无效")
		}
		item.Address = address.String()
		key := item.Address + "/" + strconv.Itoa(item.PrefixLength)
		if !seen[key] {
			addresses = append(addresses, item)
			seen[key] = true
		}
	}
	sort.Slice(addresses, func(i, j int) bool {
		if addresses[i].Address == addresses[j].Address {
			return addresses[i].PrefixLength < addresses[j].PrefixLength
		}
		return addresses[i].Address < addresses[j].Address
	})
	p.LocalAddresses = addresses
	return p, nil
}

func (p NetworkProfile) Configured() bool {
	return p.AndroidNetworkHandle != "" || p.InterfaceName != "" || len(p.LocalAddresses) > 0
}
func (p NetworkProfile) Snapshot() NetworkProfile {
	p.LocalAddresses = append([]LocalAddress(nil), p.LocalAddresses...)
	return p
}
func (p NetworkProfile) Equal(other NetworkProfile) bool {
	if p.AndroidNetworkHandle != other.AndroidNetworkHandle || p.InterfaceName != other.InterfaceName || len(p.LocalAddresses) != len(other.LocalAddresses) {
		return false
	}
	for i := range p.LocalAddresses {
		if p.LocalAddresses[i] != other.LocalAddresses[i] {
			return false
		}
	}
	return true
}
func (p NetworkProfile) control(_, _ string, raw syscall.RawConn) error {
	return p.controlSocket(raw, bindAndroidSocket)
}

func (p NetworkProfile) controlSocket(raw syscall.RawConn, binder func(uint64, uintptr) error) error {
	if p.AndroidNetworkHandle == "" {
		return nil
	}
	handle, err := strconv.ParseUint(p.AndroidNetworkHandle, 10, 64)
	if err != nil {
		return err
	}
	var bindErr error
	if err = raw.Control(func(fd uintptr) { bindErr = binder(handle, fd) }); err != nil {
		return err
	}
	return bindErr
}
func (p NetworkProfile) listenUDP(ctx context.Context, address *net.UDPAddr) (*net.UDPConn, error) {
	configuration := net.ListenConfig{Control: p.control}
	packet, err := configuration.ListenPacket(ctx, "udp4", address.String())
	if err != nil {
		return nil, err
	}
	return packet.(*net.UDPConn), nil
}
func (p NetworkProfile) listenTCP(ctx context.Context, network, address string) (net.Listener, error) {
	configuration := net.ListenConfig{Control: p.control}
	return configuration.Listen(ctx, network, address)
}
func (p NetworkProfile) dial(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := net.Dialer{Control: p.control}
	return dialer.DialContext(ctx, network, address)
}
func (p NetworkProfile) localIPv4(target net.IP) net.IP {
	var first net.IP
	for _, item := range p.LocalAddresses {
		ip := net.ParseIP(item.Address).To4()
		if ip == nil {
			continue
		}
		if first == nil {
			first = ip
		}
		if (&net.IPNet{IP: ip, Mask: net.CIDRMask(item.PrefixLength, 32)}).Contains(target) {
			return ip
		}
	}
	return first
}
func (p NetworkProfile) linkLocalIPv6() net.IP {
	for _, item := range p.LocalAddresses {
		ip := net.ParseIP(item.Address)
		if ip != nil && ip.To4() == nil && ip.IsLinkLocalUnicast() {
			return ip
		}
	}
	return nil
}
