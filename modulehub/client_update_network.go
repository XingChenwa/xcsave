package modulehub

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

var clientUpdateFakeIPRange = netip.MustParsePrefix("198.18.0.0/15")

func trustedClientUpdateHost(host string) bool {
	host = strings.ToLower(host)
	return host == "github.com" || host == "release-assets.githubusercontent.com" || host == "objects.githubusercontent.com" || githubRoutes[host]
}

func trustedClientUpdateURL(raw string) bool {
	u, err := validateDownloadURL(raw, false)
	return err == nil && trustedClientUpdateHost(u.Hostname()) && (u.Port() == "" || u.Port() == "443")
}

func checkClientUpdateRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || !trustedClientUpdateURL(req.URL.String()) {
		return fmt.Errorf("更新下载重定向无效")
	}
	req.Header.Del("Authorization")
	req.Header.Del("Cookie")
	return nil
}

// Fake-IP is accepted only for the fixed HTTPS update hosts. TLS still verifies
// the original hostname. General downloads retain their public-address policy.
func clientUpdateIPAllowed(host string, ip net.IP) bool {
	if !trustedClientUpdateHost(host) {
		return false
	}
	if publicIP(ip) {
		return true
	}
	address, ok := netip.AddrFromSlice(ip)
	return ok && clientUpdateFakeIPRange.Contains(address.Unmap())
}

type clientUpdateNetwork struct {
	lookup func(context.Context, string) ([]net.IPAddr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
	proxy  func(*http.Request) (*url.URL, error)
}

func defaultClientUpdateNetwork() clientUpdateNetwork {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	return clientUpdateNetwork{lookup: net.DefaultResolver.LookupIPAddr, dial: dialer.DialContext, proxy: http.ProxyFromEnvironment}
}

func newClientUpdateTransport(network clientUpdateNetwork) *http.Transport {
	var explicitProxies sync.Map
	transport := &http.Transport{DisableCompression: true, MaxConnsPerHost: MaxDownloadConnections, MaxIdleConnsPerHost: MaxDownloadConnections, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second}
	transport.Proxy = func(req *http.Request) (*url.URL, error) {
		if !trustedClientUpdateURL(req.URL.String()) {
			return nil, fmt.Errorf("客户端更新地址无效")
		}
		proxy, err := network.proxy(req)
		if err != nil || proxy == nil {
			return proxy, err
		}
		if (proxy.Scheme != "http" && proxy.Scheme != "https") || proxy.Hostname() == "" {
			return nil, fmt.Errorf("更新代理配置无效")
		}
		port := proxy.Port()
		if port == "" {
			if proxy.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		// A loopback/private proxy is permitted only when explicitly configured
		// by the user. Redirects can never select one as an origin server.
		explicitProxies.Store(net.JoinHostPort(proxy.Hostname(), port), true)
		return proxy, nil
	}
	transport.DialContext = func(ctx context.Context, protocol, address string) (net.Conn, error) {
		if _, ok := explicitProxies.Load(address); ok {
			return network.dial(ctx, protocol, address)
		}
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if port != "443" || !trustedClientUpdateHost(host) {
			return nil, fmt.Errorf("客户端更新主机无效")
		}
		ips, err := network.lookup(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("无法解析更新主机")
		}
		for _, ip := range ips {
			if !clientUpdateIPAllowed(host, ip.IP) {
				return nil, fmt.Errorf("更新主机解析到了不允许的本地或内网地址")
			}
		}
		var last error
		for _, ip := range ips {
			conn, e := network.dial(ctx, protocol, net.JoinHostPort(ip.IP.String(), port))
			if e == nil {
				return conn, nil
			}
			last = e
		}
		return nil, last
	}
	return transport
}

type clientUpdateDownloadError struct{ cause error }

func (e *clientUpdateDownloadError) Error() string {
	return "自动下载更新暂时不可用，请重试，或从 GitHub 发布页、QQ群 752968020 获取安装包。"
}
func (e *clientUpdateDownloadError) Unwrap() error { return e.cause }
