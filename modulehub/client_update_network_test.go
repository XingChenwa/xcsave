package modulehub

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClientUpdateFakeIPIsScopedToTrustedHosts(t *testing.T) {
	for _, host := range []string{"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "ghfast.top", "gh-proxy.org"} {
		for _, ip := range []string{"198.18.0.1", "198.19.255.254", "::ffff:198.18.0.1", "1.1.1.1"} {
			if !clientUpdateIPAllowed(host, net.ParseIP(ip)) {
				t.Fatalf("proxy-compatible update address rejected: %s %s", host, ip)
			}
		}
		for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "::1", "fc00::1", "192.0.2.1", "0.0.0.0"} {
			if clientUpdateIPAllowed(host, net.ParseIP(ip)) {
				t.Fatalf("private/non-public address accepted: %s %s", host, ip)
			}
		}
	}
	if clientUpdateIPAllowed("other.example", net.ParseIP("198.18.0.1")) || publicIP(net.ParseIP("198.18.0.1")) {
		t.Fatal("generic download policy was weakened")
	}
}

func TestClientUpdateRedirectsStayOnHTTPSAllowlist(t *testing.T) {
	for _, raw := range []string{"http://github.com/a", "https://127.0.0.1/a", "https://github.com.evil.example/a", "https://github.com:8443/a", "https://user@github.com/a", "https://github.com/a#x"} {
		request, _ := http.NewRequest("GET", raw, nil)
		if checkClientUpdateRedirect(request, nil) == nil {
			t.Fatal(raw)
		}
	}
	request, _ := http.NewRequest("GET", "https://release-assets.githubusercontent.com/a?sig=public-download", nil)
	request.Header.Set("Authorization", "private")
	request.Header.Set("Cookie", "private")
	if err := checkClientUpdateRedirect(request, nil); err != nil {
		t.Fatal(err)
	}
	if request.Header.Get("Authorization") != "" || request.Header.Get("Cookie") != "" {
		t.Fatal("credentials survived redirect")
	}
	if checkClientUpdateRedirect(request, make([]*http.Request, 5)) == nil {
		t.Fatal("redirect limit bypassed")
	}
}

func TestClientUpdateDialPinsResolvedFakeIPAndRejectsMixedPrivateDNS(t *testing.T) {
	sentinel := errors.New("dial fixture")
	for _, mixed := range []bool{false, true} {
		dialed := ""
		network := clientUpdateNetwork{lookup: func(context.Context, string) ([]net.IPAddr, error) {
			ips := []net.IPAddr{{IP: net.ParseIP("198.18.0.1")}}
			if mixed {
				ips = append(ips, net.IPAddr{IP: net.ParseIP("127.0.0.1")})
			}
			return ips, nil
		}, dial: func(_ context.Context, _ string, address string) (net.Conn, error) {
			dialed = address
			return nil, sentinel
		}, proxy: func(*http.Request) (*url.URL, error) { return nil, nil }}
		tr := newClientUpdateTransport(network)
		defer tr.CloseIdleConnections()
		_, err := tr.DialContext(context.Background(), "tcp", "github.com:443")
		if mixed {
			if dialed != "" || err == nil {
				t.Fatal("private DNS answer reached dialer")
			}
		} else if dialed != "198.18.0.1:443" || !errors.Is(err, sentinel) {
			t.Fatal(dialed, err)
		}
		dialed = ""
		if _, err = tr.DialContext(context.Background(), "tcp", "other.example:443"); err == nil || dialed != "" {
			t.Fatal("untrusted host reached dialer")
		}
	}
}

func TestClientUpdateUsesExplicitProxyWithoutAcceptingPrivateOrigins(t *testing.T) {
	address := ""
	proxy, _ := url.Parse("http://127.0.0.1:7890")
	tr := newClientUpdateTransport(clientUpdateNetwork{lookup: func(context.Context, string) ([]net.IPAddr, error) {
		t.Fatal("proxy lookup should use configured dialer")
		return nil, nil
	}, dial: func(_ context.Context, _ string, a string) (net.Conn, error) { address = a; return nil, io.EOF }, proxy: func(*http.Request) (*url.URL, error) { return proxy, nil }})
	defer tr.CloseIdleConnections()
	request, _ := http.NewRequest("GET", "https://github.com/a", nil)
	if _, err := tr.Proxy(request); err != nil {
		t.Fatal(err)
	}
	_, _ = tr.DialContext(context.Background(), "tcp", "127.0.0.1:7890")
	if address != "127.0.0.1:7890" {
		t.Fatal("explicit proxy ignored")
	}
	request, _ = http.NewRequest("GET", "https://127.0.0.1/a", nil)
	if _, err := tr.Proxy(request); err == nil {
		t.Fatal("private origin accepted")
	}
}

func TestClientUpdateFakeIPStillRequiresValidTLSCertificate(t *testing.T) {
	var reached atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer server.Close()
	network := clientUpdateNetwork{lookup: func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("198.18.0.1")}}, nil
	}, dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}, proxy: func(*http.Request) (*url.URL, error) { return nil, nil }}
	tr := newClientUpdateTransport(network)
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: checkClientUpdateRedirect}
	if response, err := client.Get("https://github.com/a"); err == nil {
		response.Body.Close()
		t.Fatal("untrusted TLS certificate accepted")
	}
	if reached.Load() {
		t.Fatal("HTTP request reached server before TLS verification")
	}
}

func TestClientUpdateFailureHasManualRecoveryWithoutRawNetworkURLs(t *testing.T) {
	cause := errors.New("Get https://ghfast.top/private?sig=redacted: blocked")
	err := &clientUpdateDownloadError{cause: cause}
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "GitHub") || !strings.Contains(err.Error(), "752968020") || strings.Contains(err.Error(), "https://") {
		t.Fatal(err)
	}
}

func TestLiveClientUpdateDownloadThroughProxyNetwork(t *testing.T) {
	version := os.Getenv("XCSAVE_VERIFY_UPDATE_DOWNLOAD")
	if version == "" {
		t.Skip("explicit public installer download verification only")
	}
	update, err := GitHubAppUpdate(context.Background(), "0.0.0", "stable", "windows", "amd64")
	if err != nil || update.Release == nil {
		t.Fatal(update, err)
	}
	if update.Release.Version != version {
		t.Fatalf("unexpected release %s", update.Release.Version)
	}
	hash, size, err := DownloadClientUpdate(context.Background(), *update.Release, t.TempDir()+"/update.exe", nil)
	if err != nil || hash != update.Release.SHA256 || size != update.Release.Size {
		t.Fatal(hash, size, err)
	}
	t.Logf("Verified public installer %s (%d bytes) through the configured network", version, size)
}
