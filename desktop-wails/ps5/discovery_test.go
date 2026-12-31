package ps5

import (
	"net"
	"strings"
	"testing"
	"time"
)

const fakeResponse = "HTTP/1.1 200 Ok\n" +
	"host-id:020000000001\n" +
	"host-request-port:1004\n" +
	"device-discovery-protocol-version:00030010\n" +
	"host-name:Living Room PS5\n" +
	"host-type:PS5\n" +
	"system-version:01234567\n"

func TestParseDiscovery(t *testing.T) {
	console, ok := parseDiscovery([]byte(fakeResponse), "192.168.1.50", false)
	if !ok {
		t.Fatal("valid discovery packet rejected")
	}
	if console.Name != "Living Room PS5" || console.Host != "192.168.1.50" ||
		console.HostID != "020000000001" || console.Firmware != "01234567" ||
		console.Version != "01.23" || console.RequestPort != "1004" {
		t.Fatalf("unexpected console: %#v", console)
	}
}

func TestDisplaySystemVersion(t *testing.T) {
	cases := map[string]string{
		"14220000": "14.22",
		"13600007": "13.60",
		"14100003": "14.10",
		"01234567": "01.23",
		"AABBCCDD": "AABBCCDD",
		"1422":     "1422",
	}
	for firmware, want := range cases {
		if got := displaySystemVersion(firmware); got != want {
			t.Fatalf("displaySystemVersion(%q) = %q, want %q", firmware, got, want)
		}
	}
}

func TestParseDiscoveryRejectsInvalidSourcesAndFields(t *testing.T) {
	cases := []struct {
		name  string
		host  string
		allow bool
		body  string
	}{
		{name: "truncated", host: "192.168.1.50", body: "HTTP/1."},
		{name: "not-http", host: "192.168.1.50", body: "SRCH * HTTP/1.1\n"},
		{name: "loopback", host: "127.0.0.1", body: fakeResponse},
		{name: "host-id", host: "192.168.1.50", body: strings.Replace(fakeResponse, "020000000001", "0200", 1)},
		{name: "firmware", host: "192.168.1.50", body: strings.Replace(fakeResponse, "01234567", "unknown", 1)},
		{name: "public-ipv6", host: "2001:db8::1", body: fakeResponse},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, ok := parseDiscovery([]byte(testCase.body), testCase.host, testCase.allow); ok {
				t.Fatalf("packet was accepted")
			}
		})
	}
}

func TestParseDiscoveryLoopbackOnlyForExplicitTestMode(t *testing.T) {
	if _, ok := parseDiscovery([]byte(fakeResponse), "127.0.0.1", true); !ok {
		t.Fatal("loopback was rejected in the internal test mode")
	}
	if _, ok := parseDiscovery([]byte(fakeResponse), "127.0.0.1", false); ok {
		t.Fatal("loopback was accepted in production mode")
	}
}

func TestDiscoverFindsLocalResponder(t *testing.T) {
	responder, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("bind fake console: %v", err)
	}
	defer responder.Close()

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		buffer := make([]byte, maxPacketSize)
		for {
			n, from, err := responder.ReadFromUDP(buffer)
			if err != nil {
				return
			}
			if !strings.HasPrefix(string(buffer[:n]), "SRCH *") {
				continue
			}
			if _, err := responder.WriteToUDP([]byte(fakeResponse), from); err != nil {
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()

	found, err := discover(responder.LocalAddr().(*net.UDPAddr).IP.String(), 700*time.Millisecond,
		responder.LocalAddr().(*net.UDPAddr).Port, true)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(found) != 1 || found[0].HostID != "020000000001" || found[0].Host != "127.0.0.1" {
		t.Fatalf("unexpected discovery result: %#v", found)
	}
}

func TestDiscoverRejectsInvalidTarget(t *testing.T) {
	if _, err := Discover("not-an-ip", time.Second); err == nil {
		t.Fatal("invalid target was accepted")
	}
}

func TestDiscoverFixedLocalPortKeepsRemoteDestination(t *testing.T) {
	remote, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	localPort := freeUDPPort(t)
	observed := make(chan int, 1)
	go func() {
		buffer := make([]byte, maxPacketSize)
		n, source, e := remote.ReadFromUDP(buffer)
		if e != nil {
			return
		}
		if strings.HasPrefix(string(buffer[:n]), "SRCH ") {
			observed <- source.Port
			_, _ = remote.WriteToUDP([]byte(fakeResponse), source)
		}
	}()
	found, err := discoverWithPorts("127.0.0.1", 300*time.Millisecond, remote.LocalAddr().(*net.UDPAddr).Port, localPort, true)
	if err != nil || len(found) != 1 {
		t.Fatalf("separate discovery listeners failed: %v %v", found, err)
	}
	select {
	case port := <-observed:
		if port != localPort {
			t.Fatalf("source port=%d want %d", port, localPort)
		}
	default:
		t.Fatal("remote destination received no search")
	}
}

func TestDiscoverOccupiedLocalPortDoesNotFallback(t *testing.T) {
	occupied, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	_, err = DiscoverWithConfig(DiscoveryConfig{Target: "127.0.0.1", Timeout: time.Second, LocalPort: occupied.LocalAddr().(*net.UDPAddr).Port})
	if err == nil {
		t.Fatal("occupied fixed listener silently fell back to another port")
	}
}
