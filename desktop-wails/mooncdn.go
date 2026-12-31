package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const moonCDNOrigin = "https://savecdnapi.q2.hk"
const moonCDNCooldown = 45 * time.Second

var moonCDNChunkPath = regexp.MustCompile(`^/slot/api/v1/jobs/uploads/chunk/[0-9]{1,5}\?upload_id=[a-f0-9]{32}$`)
var moonCDNResultPath = regexp.MustCompile(`^/slot/api/v1/jobs/[a-f0-9]{32}/result$`)
var moonCDNTicket = regexp.MustCompile(`^[a-f0-9]{64}$`)
var moonCDNProof = regexp.MustCompile(`^[a-f0-9]{32}$`)

// This client has no cookie jar or origin credentials. Tests explicitly bind
// their own origin and edge; arbitrary configured providers never use this CDN.
type moonCDN struct {
	mu                     sync.Mutex
	origin, edge           string
	client                 *http.Client
	upload, download       bool
	uploadUntil, readUntil time.Time
}

func newMoonCDN() *moonCDN {
	client := newMoonHTTPClient()
	client.Timeout = moonChunkBudget
	return &moonCDN{origin: moonOrigin, edge: moonCDNOrigin, client: client,
		upload: os.Getenv("XCSAVE_CN_CDN_UPLOAD") != "0", download: os.Getenv("XCSAVE_CN_CDN_RESULT") != "0"}
}

func (c *moonCDN) ready(origin string, upload bool) bool {
	if c == nil || c.origin != origin || c.client == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if upload {
		return c.upload && !time.Now().Before(c.uploadUntil)
	}
	return c.download && !time.Now().Before(c.readUntil)
}

func (c *moonCDN) failed(upload bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if upload {
		c.uploadUntil = time.Now().Add(moonCDNCooldown)
	} else {
		c.readUntil = time.Now().Add(moonCDNCooldown)
	}
}

func (m *moonService) cdnLog(upload bool, status int, started time.Time, fallback bool) {
	if m.logs == nil {
		return
	}
	direction := "结果下载"
	if upload {
		direction = "分片上传"
	}
	level, action := "info", "SaveNexus(CN) CDN · "+direction
	if fallback {
		level, action = "warn", action+"回原站"
	}
	// Never include request URLs, tickets, proof, origin paths or errors here.
	m.logs.add(level, "service", action, fmt.Sprintf("HTTP %d · %d ms", status, time.Since(started).Milliseconds()))
}

func moonNoStore(h http.Header) bool {
	for _, value := range h.Values("Cache-Control") {
		for _, directive := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(directive), "no-store") {
				return true
			}
		}
	}
	return false
}

// Return nil to retry only this transfer on the origin. Creation, upload init,
// completion, reservation and receipt requests never enter this function.
func (m *moonService) cdnTransfer(ctx context.Context, path string, data []byte, upload bool) (*http.Response, error) {
	c := m.cdn
	if !c.ready(m.base, upload) || upload && (len(data) < 128<<10 || len(data) > 20<<20 || !moonCDNChunkPath.MatchString(path)) ||
		!upload && !moonCDNResultPath.MatchString(path) {
		return nil, nil
	}
	started := time.Now()
	fallback := func(status int, failures ...error) (*http.Response, error) {
		if errors.Is(context.Cause(ctx), context.Canceled) {
			return nil, ctx.Err()
		}
		if flow, ok := ctx.Value(moonUploadFlowKey{}).(*moonUploadFlow); ok && ctx.Err() == nil {
			var failure error
			if len(failures) > 0 {
				failure = failures[0]
			}
			if failure != nil || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 {
				flow.observe(status, failure, time.Since(started))
			}
		}
		c.failed(upload)
		m.cdnLog(upload, status, started, true)
		return nil, ctx.Err()
	}
	token, err := m.token(ctx)
	if err != nil {
		return nil, err
	}
	ticketCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	request, err := http.NewRequestWithContext(ticketCtx, http.MethodPost, m.base+moonJobs+"/edge-ticket", http.NoBody)
	if err != nil {
		cancel()
		return fallback(0, err)
	}
	request.Header.Set("X-Worker-Key", token)
	request.Header.Set("X-SG-Path", strings.TrimPrefix(path, "/slot"))
	request.Header.Set("X-SG-Size", strconv.Itoa(len(data)))
	if reservation, ok := ctx.Value(moonSessionKey{}).(*moonReservation); ok {
		request.Header.Set("X-Moon-Session", reservation.SID)
	}
	client := *m.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		cancel()
		return fallback(0, err)
	}
	raw, readErr := io.ReadAll(io.LimitReader(response.Body, (4<<10)+1))
	response.Body.Close()
	cancel()
	if readErr != nil || len(raw) > 4<<10 {
		return fallback(response.StatusCode, readErr)
	}
	if moonAuthorizationFailed(moonJobs+"/edge-ticket", response.StatusCode, raw) {
		m.mu.Lock()
		if m.account.Token == token {
			m.expireLocked()
		}
		m.mu.Unlock()
		return nil, errors.New(moonExpiredMessage)
	}
	if response.StatusCode != http.StatusOK {
		return fallback(response.StatusCode)
	}
	var ticket struct{ Ticket, Proof string }
	if json.Unmarshal(raw, &ticket) != nil || !moonCDNTicket.MatchString(ticket.Ticket) || !moonCDNProof.MatchString(ticket.Proof) {
		return fallback(response.StatusCode)
	}
	method, route := http.MethodGet, "/_sgx/r/"
	var body io.Reader
	if upload {
		method, route, body = http.MethodPost, "/_sgx/u/", bytes.NewReader(data)
		ctx = moonChunkRequestContext(ctx)
	}
	request, err = http.NewRequestWithContext(ctx, method, c.edge+route+ticket.Ticket, body)
	if err != nil {
		return fallback(0, err)
	}
	if upload {
		moonWatchChunkBody(request)
	}
	// Construct a fresh, minimal header set. In particular no Cookie, worker key,
	// session, Authorization, Origin, task path, Range or origin Host is copied.
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "xcsave/"+betaVersion)
	if upload {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	edgeClient := *c.client
	if isolated, ok := ctx.Value(moonChunkHTTPKey{true}).(*http.Client); ok && upload {
		edgeClient = *isolated
	}
	edgeClient.Jar = nil
	edgeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err = edgeClient.Do(request)
	if err != nil {
		return fallback(0, err)
	}
	if response.Header.Get("X-SG-Proof") != ticket.Proof || !moonNoStore(response.Header) ||
		response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusGone || response.StatusCode >= 500 ||
		response.StatusCode >= 300 && response.StatusCode < 400 || response.StatusCode == http.StatusPartialContent {
		response.Body.Close()
		return fallback(response.StatusCode)
	}
	m.cdnLog(upload, response.StatusCode, started, false)
	return response, nil
}

func (m *moonService) cdnChunk(ctx context.Context, path string, data []byte) (bool, int, http.Header, error) {
	response, err := m.cdnTransfer(ctx, path, data, true)
	if response == nil {
		return false, 0, nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusConflict {
		// Proof and no-store were already verified. A truncated diagnostic
		// body cannot turn an authoritative business denial into a route retry.
		return true, response.StatusCode, response.Header, nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		if errors.Is(context.Cause(ctx), context.Canceled) {
			return false, 0, nil, ctx.Err()
		}
		if flow, ok := ctx.Value(moonUploadFlowKey{}).(*moonUploadFlow); ok && ctx.Err() == nil && err != nil {
			flow.observe(response.StatusCode, err, 0)
		}
		m.cdn.failed(true)
		return false, 0, nil, ctx.Err()
	}
	if moonAuthorizationFailed(path, response.StatusCode, raw) {
		return true, response.StatusCode, response.Header, errors.New(moonExpiredMessage)
	}
	return true, response.StatusCode, response.Header, nil
}

func (m *moonService) cdnResult(ctx context.Context, path string) (*http.Response, error) {
	if !m.cdn.ready(m.base, false) || !moonCDNResultPath.MatchString(path) {
		return nil, nil
	}
	// HEAD stays authenticated on the origin. This client downloads whole files;
	// it never appends unverified ranges or combines different result versions.
	metadata, err := m.request(ctx, http.MethodHead, path, nil, "")
	if err != nil {
		if ctx.Err() == nil && moonRetryable(err) {
			m.cdn.failed(false)
			return nil, nil
		}
		return nil, err
	}
	metadata.Body.Close()
	if metadata.StatusCode != http.StatusOK {
		return nil, nil
	}
	response, err := m.cdnTransfer(ctx, path, nil, false)
	if response == nil || err != nil {
		return response, err
	}
	if response.StatusCode == http.StatusOK && (metadata.ContentLength > 0 && response.ContentLength >= 0 && metadata.ContentLength != response.ContentLength ||
		metadata.Header.Get("ETag") != "" && metadata.Header.Get("ETag") != response.Header.Get("ETag")) {
		response.Body.Close()
		m.cdn.failed(false)
		return nil, nil
	}
	if response.StatusCode == http.StatusOK && metadata.ContentLength > 0 {
		response.ContentLength = metadata.ContentLength
	}
	return response, nil
}
