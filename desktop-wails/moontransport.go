package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	moonConnectBudget    = 15 * time.Second
	moonIdleBudget       = 2 * time.Minute
	moonAckBudget        = 90 * time.Second
	moonFirstChunkBudget = 45 * time.Second
	moonChunkBudget      = 10 * time.Minute
	moonTransferAttempts = 4
	moonTransferLanes    = 6
)

var moonBulkSlots = make(chan struct{}, moonTransferLanes)
var moonReadSequence atomic.Uint64

type moonIdleConn struct {
	net.Conn
	idleBudget time.Duration
}

func (c moonIdleConn) budget() time.Duration {
	if c.idleBudget > 0 {
		return c.idleBudget
	}
	return moonIdleBudget
}

func (c moonIdleConn) Read(p []byte) (int, error) {
	// A server need not send a response while a request body is still being
	// uploaded. Traffic in either direction keeps this connection alive.
	_ = c.SetDeadline(time.Now().Add(c.budget()))
	return c.Conn.Read(p)
}
func (c moonIdleConn) Write(p []byte) (int, error) {
	_ = c.SetDeadline(time.Now().Add(c.budget()))
	return c.Conn.Write(p)
}

type moonEdgeDialer struct {
	sequence atomic.Uint64
	lookup   func(context.Context, string) ([]net.IPAddr, error)
	dial     func(context.Context, string, string) (net.Conn, error)
}

// Dial only DNS answers for the original HTTPS hostname. The HTTP URL, Host,
// SNI, certificate checks, account headers and redirect policy stay intact.
func (d *moonEdgeDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, moonConnectBudget)
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	endpoint, _ := url.Parse(moonOrigin)
	if !strings.EqualFold(host, endpoint.Hostname()) || net.ParseIP(host) != nil {
		conn, err := d.dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return moonIdleConn{Conn: conn}, nil
	}
	answers, err := d.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var addresses []string
	for _, answer := range answers {
		ip := answer.IP.String()
		if answer.Zone != "" {
			ip += "%" + answer.Zone
		}
		if !seen[ip] {
			seen[ip] = true
			addresses = append(addresses, net.JoinHostPort(ip, port))
		}
	}
	if len(addresses) == 0 {
		return nil, errors.New("CN 节点未返回可用地址")
	}
	offset := int(d.sequence.Add(1)-1) % len(addresses)
	var last error
	for attempt := 0; attempt < min(3, len(addresses)); attempt++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		budget := moonConnectBudget
		if len(addresses) > 1 {
			budget = 4 * time.Second
		}
		trial, stop := context.WithTimeout(ctx, budget)
		conn, e := d.dial(trial, network, addresses[(offset+attempt)%len(addresses)])
		stop()
		if e == nil {
			return moonIdleConn{Conn: conn}, nil
		}
		last = e
	}
	return nil, fmt.Errorf("CN 节点连接失败：%w", last)
}

func newMoonHTTPClient() *http.Client {
	base, ok := http.DefaultTransport.(*http.Transport)
	var transport *http.Transport
	if ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true}
	}
	dialer := &net.Dialer{Timeout: moonConnectBudget, KeepAlive: 30 * time.Second}
	edges := &moonEdgeDialer{lookup: net.DefaultResolver.LookupIPAddr, dial: dialer.DialContext}
	transport.DialContext = edges.DialContext
	transport.TLSHandshakeTimeout = moonConnectBudget
	transport.ResponseHeaderTimeout = moonAckBudget
	transport.IdleConnTimeout = moonIdleBudget
	transport.MaxIdleConnsPerHost = moonTransferLanes
	transport.MaxConnsPerHost = moonTransferLanes + 2
	return &http.Client{Timeout: 30 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func moonRetryable(err error) bool {
	if err == nil {
		return false
	}
	var certificate *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	if errors.As(err, &certificate) || errors.As(err, &authority) || errors.As(err, &hostname) {
		return false
	}
	var network net.Error
	return errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

func moonRetryDelay(headers http.Header, attempt int) (time.Duration, error) {
	delay := []time.Duration{350 * time.Millisecond, 1200 * time.Millisecond, 3 * time.Second}[min(attempt, 2)]
	delay += time.Duration(rand.IntN(250)) * time.Millisecond
	hint := strings.TrimSpace(headers.Get("Retry-After"))
	if hint == "" {
		return delay, nil
	}
	seconds, err := strconv.ParseInt(hint, 10, 64)
	if err == nil {
		if seconds < 0 || seconds > 60 {
			return 0, errors.New("CN 节点要求稍后重试，请稍后重新操作")
		}
		return max(delay, time.Duration(seconds)*time.Second), nil
	}
	if when, e := http.ParseTime(hint); e == nil {
		duration := time.Until(when)
		if duration > 60*time.Second {
			return 0, errors.New("CN 节点要求稍后重试，请稍后重新操作")
		}
		delay = max(delay, duration)
	}
	return delay, nil
}

// Only a chunk identified by the same upload ID and index is retried here.
// Creating an upload and completing/creating a job are not replayed.
func (m *moonService) postChunk(ctx context.Context, path string, data []byte) error {
	var last error
	for attempt := 0; attempt < moonTransferAttempts; attempt++ {
		trialCtx := context.WithValue(ctx, moonChunkFreshKey{}, attempt > 0)
		budget := moonAckBudget
		if attempt == 0 {
			budget = moonFirstChunkBudget
		}
		var status int
		var headers http.Header
		var err error
		usedCDN := false
		triedCDN := m.cdn.ready(m.base, true) && len(data) >= 128<<10 && len(data) <= 20<<20 && moonCDNChunkPath.MatchString(path)
		if triedCDN {
			usedCDN, status, headers, err = m.chunkAttempt(trialCtx, path, data, budget, true)
		}
		if !usedCDN && (err == nil || moonRetryable(err)) && ctx.Err() == nil {
			// A failed edge request must not lend its expired timer/context
			// to the origin. Both routes send the same upload ID and bytes.
			if triedCDN {
				trialCtx = context.WithValue(trialCtx, moonChunkFreshKey{}, true)
			}
			_, status, headers, err = m.chunkAttempt(trialCtx, path, data, budget, false)
		}
		if err == nil && status >= 200 && status < 300 {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			last = err
			if !moonRetryable(err) {
				return err
			}
		} else {
			last = fmt.Errorf("CN 分片上传失败（HTTP %d）", status)
			if status != 408 && status != 429 && status < 500 {
				return last
			}
		}
		if attempt == moonTransferAttempts-1 {
			break
		}
		if m.logs != nil {
			detail := fmt.Sprintf("attempt=%d/%d chunk_kib=%d reason=%s", attempt+2, moonTransferAttempts, (len(data)+1023)/1024, logReason(last))
			m.logs.info("service", "SaveNexus(CN) · 重试上传分片", detail)
		}
		m.http.CloseIdleConnections()
		delay, e := moonRetryDelay(headers, attempt)
		if e != nil {
			return e
		}
		if status == http.StatusTooManyRequests && headers.Get("Retry-After") == "" {
			delay = max(delay, time.Second*time.Duration(1<<(attempt+1)))
		}
		if e = waitGarlicContext(ctx, delay); e != nil {
			return e
		}
	}
	return last
}

func (m *moonService) chunkAttempt(ctx context.Context, path string, data []byte, budget time.Duration, cdn bool) (bool, int, http.Header, error) {
	flow, _ := ctx.Value(moonUploadFlowKey{}).(*moonUploadFlow)
	if flow != nil {
		release, err := flow.acquire(ctx)
		if err != nil {
			return false, 0, nil, err
		}
		defer release()
	}
	select {
	case moonBulkSlots <- struct{}{}:
		defer func() { <-moonBulkSlots }()
	case <-ctx.Done():
		return false, 0, nil, ctx.Err()
	}
	started := time.Now()
	deadline, stop := context.WithTimeout(ctx, moonChunkBudget)
	defer stop()
	trial, cancel := context.WithCancelCause(deadline)
	defer cancel(nil)
	watch := newMoonChunkWatch(cancel, budget, moonChunkLabel(path, cdn), len(data), m.logs)
	defer watch.close()
	trial = context.WithValue(trial, moonChunkTraceKey{}, watch)
	fresh, _ := ctx.Value(moonChunkFreshKey{}).(bool)
	if flow != nil {
		fresh = fresh || flow.needsFreshConnection()
	}
	if fresh {
		client := m.http
		if cdn {
			client = m.cdn.client
		}
		if base, ok := client.Transport.(*http.Transport); ok {
			transport := base.Clone()
			transport.Protocols = new(http.Protocols)
			transport.Protocols.SetHTTP1(true)
			transport.ForceAttemptHTTP2 = false
			transport.TLSNextProto = make(map[string]func(string, *tls.Conn) http.RoundTripper)
			if transport.TLSClientConfig == nil {
				transport.TLSClientConfig = &tls.Config{}
			} else {
				transport.TLSClientConfig = transport.TLSClientConfig.Clone()
			}
			transport.TLSClientConfig.NextProtos = []string{"http/1.1"}
			defer transport.CloseIdleConnections()
			isolated := *client
			isolated.Transport = transport
			trial = context.WithValue(trial, moonChunkHTTPKey{cdn}, &isolated)
			if m.logs != nil {
				m.logs.info("service", "SaveNexus(CN) · 使用独立上传连接", watch.label)
			}
		}
	}
	var usedCDN bool
	var status int
	var headers http.Header
	var err error
	if cdn {
		usedCDN, status, headers, err = m.cdnChunk(trial, path, data)
	} else {
		status, _, headers, err = m.call(trial, http.MethodPost, path, bytes.NewReader(data), "application/octet-stream")
	}
	if err != nil && context.Cause(trial) != nil {
		err = context.Cause(trial)
	}
	if flow != nil && ctx.Err() == nil {
		flow.observe(status, err, time.Since(started))
	}
	return usedCDN, status, headers, err
}

func (m *moonService) uploadChunks(ctx context.Context, file *os.File, total int64, size int, identity string, progress func(int64, int64)) error {
	count := (total + int64(size) - 1) / int64(size)
	if count > 8192 {
		return errors.New("CN 节点返回的分片数量超限")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	flow := newMoonUploadFlow(min(int(count), moonTransferLanes), m.logs)
	ctx = context.WithValue(ctx, moonUploadFlowKey{}, flow)
	if m.logs != nil {
		m.logs.info("service", "SaveNexus(CN) · 开始分片上传", fmt.Sprintf("chunks=%d chunk_kib=%d initial_concurrency=%d", count, (size+1023)/1024, flow.limit))
	}
	work := make(chan int64)
	var wg sync.WaitGroup
	var first sync.Once
	var failure error
	var mu sync.Mutex
	var confirmed int64
	for worker := 0; worker < min(moonTransferLanes, int(count)); worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range work {
				length := min(int64(size), total-index*int64(size))
				data := make([]byte, int(length))
				n, err := file.ReadAt(data, index*int64(size))
				if err == nil && n != len(data) {
					err = io.ErrUnexpectedEOF
				}
				if err == nil {
					path := fmt.Sprintf("%s/uploads/chunk/%d?upload_id=%s", moonJobs, index, identity)
					err = m.postChunk(ctx, path, data)
				}
				if err != nil {
					first.Do(func() { failure = err; cancel() })
					return
				}
				mu.Lock()
				confirmed += length
				// The final acknowledgement creates the job. Reserve the
				// terminal percent until that acknowledgement is received.
				if progress != nil {
					progress(min(confirmed, total-max(int64(1), total/100)), total)
				}
				mu.Unlock()
			}
		}()
	}
enqueue:
	for index := int64(0); index < count; index++ {
		select {
		case work <- index:
		case <-ctx.Done():
			break enqueue
		}
	}
	close(work)
	wg.Wait()
	if failure != nil {
		return failure
	}
	return ctx.Err()
}
