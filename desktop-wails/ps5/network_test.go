package ps5

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNativeProfileCanonicalSnapshotAndIPv6AvoidInterfaceEnumeration(t *testing.T) {
	p, err := NormalizeNetwork(NetworkProfile{AndroidNetworkHandle: "00042", InterfaceName: "wlan0", LocalAddresses: []LocalAddress{{"fe80::1234%wlan0", 64}, {"192.0.2.7", 24}, {"192.0.2.7", 24}}})
	if err != nil || p.AndroidNetworkHandle != "42" || len(p.LocalAddresses) != 2 || p.linkLocalIPv6().String() != "fe80::1234" {
		t.Fatal("native profile was not normalized", p, err)
	}
	copy := p.Snapshot()
	copy.LocalAddresses[0].Address = "198.51.100.1"
	if copy.Equal(p) {
		t.Fatal("network profile snapshot shares address storage")
	}
	for _, invalid := range []NetworkProfile{{AndroidNetworkHandle: "-1"}, {LocalAddresses: []LocalAddress{{"192.0.2.1", 64}}}, {LocalAddresses: []LocalAddress{{"0.0.0.0", 0}}}} {
		if _, err = NormalizeNetwork(invalid); err == nil {
			t.Fatal("invalid native profile accepted", invalid)
		}
	}
	if _, err = nativeDiscoveryRoutes(NetworkProfile{InterfaceName: "missing"}, nil); err == nil {
		t.Fatal("missing native addresses silently used Go interface enumeration")
	}
}

func TestNetworkControlBindsOnlyExplicitSocketsAndLeavesHTTPIndependent(t *testing.T) {
	profile := NetworkProfile{AndroidNetworkHandle: "42"}
	var calls atomic.Int32
	control := func(_, _ string, raw syscall.RawConn) error {
		return profile.controlSocket(raw, func(handle uint64, fd uintptr) error {
			if handle != 42 || fd == 0 {
				t.Error("network handle/fd changed", handle, fd)
			}
			calls.Add(1)
			return nil
		})
	}
	listenerConfig := net.ListenConfig{Control: control}
	packet, err := listenerConfig.ListenPacket(context.Background(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer packet.Close()
	listener, err := listenerConfig.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	dialer := net.Dialer{Control: control}
	connection, err := dialer.DialContext(context.Background(), "tcp4", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	connection.Close()
	if calls.Load() != 3 {
		t.Fatal("explicit UDP/listen/dial sockets did not each receive their own fd binding", calls.Load())
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer server.Close()
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if calls.Load() != 3 {
		t.Fatal("native profile binding escaped into independent HTTP")
	}
}

func TestDiscoveryNativeSourceBindingAndRawDiagnostics(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	seen := make(chan *net.UDPAddr, 1)
	go func() {
		buffer := make([]byte, 2048)
		_, source, e := server.ReadFromUDP(buffer)
		if e != nil {
			return
		}
		seen <- source
		_, _ = server.WriteToUDP([]byte("not a discovery response"), source)
		_, _ = server.WriteToUDP([]byte(fakeResponse), source)
	}()
	localPort := freeUDPPort(t)
	called := false
	cfg := DiscoveryConfig{Target: "127.0.0.1", Timeout: 100 * time.Millisecond, LocalPort: localPort, RemotePort: server.LocalAddr().(*net.UDPAddr).Port, Network: NetworkProfile{InterfaceName: "native-fixture", LocalAddresses: []LocalAddress{{"127.0.0.1", 8}}}, testRoutes: func() ([]discoveryRoute, error) { called = true; return nil, syscall.EACCES }}
	found, d, err := discoverConfigured(cfg, true)
	if err != nil || len(found) != 1 || called || d.SendSuccess < 1 || d.Received != 2 || d.Parsed != 1 || d.Rejected != 1 {
		t.Fatal("native routes/diagnostics mismatch", found, d, err)
	}
	source := <-seen
	if source.Port != localPort || !source.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatal("source address or fixed port lost", source)
	}
	if len(d.Routes) != 1 || d.Routes[0].LocalAddress != "127.0.0.1" || len(d.PacketSamples) != 2 || d.PacketSamples[0].Reason != "not_http_response" {
		t.Fatal("raw rejection was not preserved", d)
	}
}

func TestDiscoveryAllSendFailureAndMissingInterfacesReturnErrors(t *testing.T) {
	_, d, err := discoverConfigured(DiscoveryConfig{Timeout: 30 * time.Millisecond, testRoutes: func() ([]discoveryRoute, error) { return nil, syscall.EACCES }, testSend: func(*net.UDPConn, []byte, *net.UDPAddr) (int, error) {
		return 0, &net.OpError{Op: "write", Net: "udp", Err: syscall.ENETUNREACH}
	}}, true)
	if err == nil || d.SendSuccess != 0 || d.SendFailed < 1 || len(d.Errors) < 2 {
		t.Fatal("network errors became a successful empty list", d, err)
	}
	seenRoutes, seenSend := false, false
	for _, failure := range d.Errors {
		if failure.Stage == "routes" && failure.Errno == int(syscall.EACCES) {
			seenRoutes = true
		}
		if failure.Stage == "send" && failure.Errno == int(syscall.ENETUNREACH) {
			seenSend = true
		}
	}
	if !seenRoutes || !seenSend {
		t.Fatal("original errno and failure stage lost", d)
	}
	_, d, err = DiscoverWithDiagnostics(DiscoveryConfig{Network: NetworkProfile{InterfaceName: "no-addresses"}, Timeout: time.Millisecond})
	if err == nil || len(d.Errors) != 1 || d.Errors[0].Stage != "routes" {
		t.Fatal("missing explicit native route was hidden", d, err)
	}
}

func TestDiscoveryDiagnosticsAreBoundedAndCancellationClosesSocket(t *testing.T) {
	r := newDiscoveryReport("", 0, 1006, nil)
	for i := 0; i < 50; i++ {
		r.failure("send", "local", "remote", syscall.EACCES)
		r.packet(&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1006}, []byte(strings.Repeat("x", 1024)), "invalid")
	}
	d := r.snapshot()
	if len(d.Errors) != 24 || len(d.PacketSamples) != 8 || len(d.PacketSamples[0].Payload) != 512 || d.Received != 50 {
		t.Fatal("discovery diagnostics grew without bounds", d)
	}
	binaryText := boundedDiscoveryText(strings.Repeat(string([]byte{255}), 1024), 512)
	if len(binaryText) > 512 || !utf8.ValidString(binaryText) {
		t.Fatal("invalid network bytes expanded beyond the diagnostic byte limit")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := DiscoverWithDiagnostics(DiscoveryConfig{Context: ctx, Target: "127.0.0.1", Timeout: time.Second})
	if err == nil || !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "socket") {
		t.Fatal("cancelled discovery continued", err)
	}
}

func TestDiscoveryDirectedBroadcastFromNativeAddress(t *testing.T) {
	routes, err := interfaceRoutesDetailed()
	if err != nil || len(routes) == 0 {
		t.Skip("host has no usable IPv4 interface for a real directed-broadcast fixture")
	}
	route := routes[0]
	var prefix int
	interfaces, _ := net.Interfaces()
	found := false
	for _, iface := range interfaces {
		addresses, _ := iface.Addrs()
		for _, address := range addresses {
			if ipnet, ok := address.(*net.IPNet); ok && ipnet.IP.Equal(route.bind) {
				prefix, _ = ipnet.Mask.Size()
				found = true
			}
		}
	}
	if !found {
		t.Fatal("cannot determine fixture prefix")
	}
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	_ = server.SetReadDeadline(time.Now().Add(2 * time.Second))
	sourceSeen := make(chan *net.UDPAddr, 1)
	go func() {
		buffer := make([]byte, 2048)
		n, source, e := server.ReadFromUDP(buffer)
		if e != nil {
			return
		}
		if strings.HasPrefix(string(buffer[:n]), "SRCH ") {
			sourceSeen <- source
			_, _ = server.WriteToUDP([]byte(fakeResponse), source)
		}
	}()
	localPort := freeUDPPort(t)
	consoles, d, err := DiscoverWithDiagnostics(DiscoveryConfig{Timeout: 300 * time.Millisecond, LocalPort: localPort, RemotePort: server.LocalAddr().(*net.UDPAddr).Port, Network: NetworkProfile{InterfaceName: "native-broadcast-fixture", LocalAddresses: []LocalAddress{{route.bind.String(), prefix}}}})
	if err != nil || len(consoles) != 1 || d.SendSuccess < 1 || len(d.Routes) != 1 || d.Routes[0].BroadcastAddress != route.broadcast.String() {
		t.Fatal("actual directed broadcast did not complete", consoles, d, err)
	}
	select {
	case source := <-sourceSeen:
		if !source.IP.Equal(route.bind) || source.Port != localPort {
			t.Fatal("broadcast source binding lost", source)
		}
	default:
		t.Fatal("synthetic responder never received a broadcast")
	}
}
