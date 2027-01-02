package modulehub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// MaxDownloadConnections is the per-task limit for segmented HTTP downloads.
const MaxDownloadConnections = 24

var ErrSignInRequired = errors.New("登录已过期，请重新登录")

type FetchOptions struct {
	// Authorization is only used for a first-party desktop download. Never
	// forward credentials even to a redirect on the same site.
	Authorization string
	PublicOnly    bool
	AllowHTTP     bool
	Limit         int64
	Progress      func(int64, int64)
}

func validateDownloadURL(raw string, allowHTTP bool) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && !(allowHTTP && u.Scheme == "http")) {
		return nil, fmt.Errorf("需要 HTTPS 下载直链（本地测试可显式启用 HTTP）")
	}
	return u, nil
}

var nonPublicNetworks = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"),
}

func publicIP(ip net.IP) bool {
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() || !ip.IsGlobalUnicast() {
		return false
	}
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	for _, network := range nonPublicNetworks {
		if network.Contains(address.Unmap()) {
			return false
		}
	}
	return true
}
func Download(ctx context.Context, raw, destination string, options FetchOptions) (string, int64, error) {
	if _, e := validateDownloadURL(raw, options.AllowHTTP); e != nil {
		return "", 0, e
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	transport := &http.Transport{DisableCompression: true, MaxConnsPerHost: MaxDownloadConnections, MaxIdleConnsPerHost: MaxDownloadConnections, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(address)
		if e != nil {
			return nil, e
		}
		ips, e := net.DefaultResolver.LookupIPAddr(ctx, host)
		if e != nil {
			return nil, e
		}
		if options.PublicOnly {
			for _, ip := range ips {
				if !publicIP(ip.IP) {
					return nil, fmt.Errorf("下载地址不能指向内网或本机")
				}
			}
		}
		var last error
		for _, ip := range ips {
			conn, e := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if e == nil {
				return conn, nil
			}
			last = e
		}
		if last == nil {
			last = fmt.Errorf("无法解析下载主机")
		}
		return nil, last
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: ServiceTransport(transport), Timeout: 10 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if options.Authorization != "" {
			return http.ErrUseLastResponse
		}
		if len(via) >= 5 {
			return fmt.Errorf("重定向过多")
		}
		_, e := validateDownloadURL(req.URL.String(), options.AllowHTTP)
		return e
	}}
	return downloadWithClient(ctx, raw, destination, options, client)
}

// The caller owns the client's network policy and closes its idle connections.
func downloadWithClient(ctx context.Context, raw, destination string, options FetchOptions, client *http.Client) (string, int64, error) {
	if _, err := validateDownloadURL(raw, options.AllowHTTP); err != nil {
		return "", 0, err
	}
	var e error
	limit := options.Limit
	if limit <= 0 {
		limit = MaxPackageBytes
	}
	probe, e := downloadRequest(ctx, raw, options.Authorization)
	if e != nil {
		return "", 0, e
	}
	probe.Header.Set("Range", "bytes=0-0")
	response, e := client.Do(probe)
	if e != nil {
		return "", 0, e
	}
	if response.StatusCode == http.StatusUnauthorized && options.Authorization != "" {
		response.Body.Close()
		return "", 0, ErrSignInRequired
	}
	if response.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		response.Body.Close()
		fallback, reqErr := downloadRequest(ctx, raw, options.Authorization)
		if reqErr != nil {
			return "", 0, reqErr
		}
		response, e = client.Do(fallback)
		if e != nil {
			return "", 0, e
		}
	}
	if response.StatusCode == http.StatusPartialContent {
		total, ranged := contentRangeSize(response.Header.Get("Content-Range"))
		response.Body.Close()
		if ranged && total > limit {
			return "", 0, fmt.Errorf("下载文件超过大小限制")
		}
		if ranged && total >= 0 {
			return finishDownload(destination, func(f *os.File) error {
				return fetchRanges(ctx, client, raw, f, total, options.Authorization, options.Progress)
			})
		}
		fallback, reqErr := downloadRequest(ctx, raw, options.Authorization)
		if reqErr != nil {
			return "", 0, reqErr
		}
		response, e = client.Do(fallback)
		if e != nil {
			return "", 0, e
		}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized && options.Authorization != "" {
		return "", 0, ErrSignInRequired
	}
	if response.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("下载返回 HTTP %d", response.StatusCode)
	}
	if response.ContentLength > limit {
		return "", 0, fmt.Errorf("下载文件超过大小限制")
	}
	return finishDownload(destination, func(f *os.File) error {
		reader := io.LimitReader(response.Body, limit+1)
		buffer := make([]byte, 128<<10)
		var done int64
		for {
			n, readErr := reader.Read(buffer)
			if n > 0 {
				if _, e = f.Write(buffer[:n]); e != nil {
					return e
				}
				done += int64(n)
				if done > limit {
					return fmt.Errorf("下载文件超过大小限制")
				}
				if options.Progress != nil {
					options.Progress(done, response.ContentLength)
				}
			}
			if readErr == io.EOF {
				return nil
			}
			if readErr != nil {
				return readErr
			}
		}
	})
}

func downloadRequest(ctx context.Context, raw, authorization string) (*http.Request, error) {
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if e != nil {
		return nil, e
	}
	request.Header.Set("User-Agent", "xcsave-module-hub/1")
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	return request, nil
}

func contentRangeSize(header string) (int64, bool) {
	_, total, ok := strings.Cut(header, "/")
	if !ok {
		return 0, false
	}
	n, e := strconv.ParseInt(strings.TrimSpace(total), 10, 64)
	return n, e == nil && n >= 0
}

func finishDownload(destination string, write func(*os.File) error) (string, int64, error) {
	f, e := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return "", 0, e
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(destination)
		}
	}()
	if e = write(f); e != nil {
		return "", 0, e
	}
	if e = f.Close(); e != nil {
		return "", 0, e
	}
	hash, size, e := HashFile(destination)
	if e != nil {
		return "", 0, e
	}
	ok = true
	return hash, size, nil
}

func fetchRanges(ctx context.Context, client *http.Client, raw string, f *os.File, total int64, authorization string, progress func(int64, int64)) error {
	if total == 0 {
		if progress != nil {
			progress(0, 0)
		}
		return nil
	}
	if e := f.Truncate(total); e != nil {
		return e
	}
	workers := 1
	if total >= 512<<10 {
		workers = MaxDownloadConnections
	}
	chunk := (total + int64(workers) - 1) / int64(workers)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var done atomic.Int64
	var failMu sync.Mutex
	var first error
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		start := int64(i) * chunk
		if start >= total {
			break
		}
		end := start + chunk
		if end > total {
			end = total
		}
		group.Add(1)
		go func(start, end int64) {
			defer group.Done()
			if e := copyRange(ctx, client, raw, f, start, end, authorization, func(n int) {
				if progress != nil {
					progress(done.Add(int64(n)), total)
				} else {
					done.Add(int64(n))
				}
			}); e != nil {
				failMu.Lock()
				if first == nil {
					first = e
				}
				failMu.Unlock()
				cancel()
			}
		}(start, end)
	}
	group.Wait()
	if first != nil {
		return first
	}
	if done.Load() != total {
		return fmt.Errorf("分段下载不完整")
	}
	return nil
}

func copyRange(ctx context.Context, client *http.Client, raw string, f *os.File, start, end int64, authorization string, add func(int)) error {
	request, e := downloadRequest(ctx, raw, authorization)
	if e != nil {
		return e
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end-1))
	response, e := client.Do(request)
	if e != nil {
		return e
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized && authorization != "" {
		return ErrSignInRequired
	}
	if response.StatusCode != http.StatusPartialContent && !(start == 0 && end > 0 && response.StatusCode == http.StatusOK) {
		return fmt.Errorf("分段下载返回 HTTP %d", response.StatusCode)
	}
	buffer := make([]byte, 128<<10)
	offset := start
	for offset < end {
		n, readErr := response.Body.Read(buffer[:min(len(buffer), int(end-offset))])
		if n > 0 {
			if _, e = f.WriteAt(buffer[:n], offset); e != nil {
				return e
			}
			offset += int64(n)
			add(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if offset != end {
		return io.ErrUnexpectedEOF
	}
	return nil
}
