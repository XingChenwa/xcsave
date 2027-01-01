package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMoonUploadCongestionDrainsActiveRequestsAndCancelsQueue(t *testing.T) {
	f := newMoonUploadFlow(10, nil)
	first, _ := f.acquire(context.Background())
	second, _ := f.acquire(context.Background())
	f.observe(0, context.DeadlineExceeded, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	queued := make(chan error, 1)
	go func() {
		release, err := f.acquire(ctx)
		if err == nil {
			release()
		}
		queued <- err
	}()
	first()
	// One older request still occupies the reduced single lane.
	select {
	case err := <-queued:
		t.Fatalf("queued request admitted before the upload drained: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	if err := <-queued; !errors.Is(err, context.Canceled) {
		t.Fatalf("queued request did not cancel: %v", err)
	}
	second()
	release, err := f.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	if f.active != 0 || f.limit != 1 {
		t.Fatalf("upload lane leaked: active=%d limit=%d", f.active, f.limit)
	}
}

func TestMoonUploadRecoveryKeepsSlowLinksConservative(t *testing.T) {
	f := newMoonUploadFlow(100, nil)
	f.observe(503, nil, time.Second)
	for range 20 {
		f.observe(200, nil, 30*time.Second)
	}
	if f.limit != 1 {
		t.Fatal("slow successful upload increased its concurrency", f.limit)
	}
	for range 100 {
		f.observe(200, nil, time.Second)
	}
	if f.limit != 4 {
		t.Fatal("healthy link did not recover within the upload ceiling", f.limit)
	}
	f.observe(403, nil, time.Second)
	f.observe(0, context.Canceled, time.Second)
	if f.limit != 4 {
		t.Fatal("business denial or user cancellation treated as congestion")
	}
}

func TestMoonChunkStopsWhenItsStreamMakesNoProgress(t *testing.T) {
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.http.Transport = moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
		trace := httptrace.ContextClientTrace(r.Context())
		if trace.GotConn != nil {
			trace.GotConn(httptrace.GotConnInfo{})
		}
		if trace.WroteHeaders != nil {
			trace.WroteHeaders()
		}
		r.Body.Read(make([]byte, 32))
		// Model a blocked HTTP/2 body stream while the connection remains
		// healthy. WroteRequest never runs because this body was not flushed.
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, _, _, err := m.chunkAttempt(ctx, moonJobs+"/uploads/chunk/0", make([]byte, 1024), 40*time.Millisecond, false)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("stalled stream waited for the whole task deadline: %v (parent=%v)", err, ctx.Err())
	}
}

func TestMoonChunkBodyProgressRefreshesItsOwnDeadline(t *testing.T) {
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.http.Transport = moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
		trace := httptrace.ContextClientTrace(r.Context())
		trace.GotConn(httptrace.GotConnInfo{})
		trace.WroteHeaders()
		defer r.Body.Close()
		for {
			if err := waitGarlicContext(r.Context(), 10*time.Millisecond); err != nil {
				return nil, err
			}
			_, err := r.Body.Read(make([]byte, 1))
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
		}
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, status, _, err := m.chunkAttempt(ctx, moonJobs+"/uploads/chunk/0", make([]byte, 10), 40*time.Millisecond, false)
	if err != nil || status != 200 || ctx.Err() != nil {
		t.Fatalf("continuously progressing body timed out: %v", err)
	}
}

func TestMoonHTTP2StreamStallIsDetectedWhileOtherRequestsSucceed(t *testing.T) {
	started := make(chan struct{})
	var controlResponses atomic.Int32
	var remoteMu sync.Mutex
	var uploadRemote string
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Error("expected a multiplexed HTTP/2 connection", r.Proto)
		}
		if r.Method == http.MethodGet {
			remoteMu.Lock()
			if r.RemoteAddr != uploadRemote {
				t.Error("control request used a different connection")
			}
			remoteMu.Unlock()
			controlResponses.Add(1)
			fmt.Fprint(w, `{}`)
			return
		}
		remoteMu.Lock()
		uploadRemote = r.RemoteAddr
		remoteMu.Unlock()
		close(started)
		// No body reads or WINDOW_UPDATE for this stream; other streams on
		// the same connection continue responding normally.
		<-r.Context().Done()
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	m := newMoonService(t.TempDir())
	m.http.CloseIdleConnections()
	m.http = server.Client()
	m.http.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	defer m.http.CloseIdleConnections()
	m.base = server.URL
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	controlCtx, stopControls := context.WithCancel(context.Background())
	defer stopControls()
	controlsDone := make(chan struct{})
	go func() {
		defer close(controlsDone)
		select {
		case <-started:
		case <-controlCtx.Done():
			return
		}
		for {
			req, _ := http.NewRequestWithContext(controlCtx, http.MethodGet, server.URL+"/control", nil)
			response, err := m.http.Do(req)
			if err == nil {
				io.Copy(io.Discard, response.Body)
				response.Body.Close()
			}
			if waitGarlicContext(controlCtx, 10*time.Millisecond) != nil {
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, _, err := m.chunkAttempt(ctx, moonJobs+"/uploads/chunk/4", make([]byte, 2<<20), 100*time.Millisecond, false)
	stopControls()
	<-controlsDone
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || controlResponses.Load() == 0 {
		t.Fatalf("stream stall was hidden by connection traffic: err=%v parent=%v control=%d", err, ctx.Err(), controlResponses.Load())
	}
}

func TestMoonConstrainedUploadRetriesOnlyFailedChunk(t *testing.T) {
	const size, count = 256, 6
	data := bytes.Repeat([]byte("fixture-data-"), size*count)
	data = data[:size*count]
	path := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var calls, failed, active, peak atomic.Int32
	var mu sync.Mutex
	stored := map[int][]byte{}
	pair := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number := calls.Add(1)
		now := active.Add(1)
		defer active.Add(-1)
		for previous := peak.Load(); now > previous && !peak.CompareAndSwap(previous, now); previous = peak.Load() {
		}
		index, parseErr := strconv.Atoi(strings.TrimPrefix(r.URL.Path, moonJobs+"/uploads/chunk/"))
		body, readErr := io.ReadAll(r.Body)
		if parseErr != nil || readErr != nil || index < 0 || index >= count || r.URL.Query().Get("upload_id") != moonTestID {
			t.Error("invalid chunk identity or data", parseErr, readErr)
			w.WriteHeader(400)
			return
		}
		if !bytes.Equal(body, data[index*size:(index+1)*size]) {
			t.Error("retry changed the chunk bytes")
		}
		if number == 1 {
			select {
			case <-pair:
			case <-r.Context().Done():
				return
			}
		}
		if number == 2 {
			failed.Add(1)
			close(pair)
			w.WriteHeader(503)
			return
		}
		mu.Lock()
		stored[index] = body
		mu.Unlock()
		fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	m.base = server.URL
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.logs = newClientLog(t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var previous int64
	err = m.uploadChunks(ctx, file, int64(len(data)), size, moonTestID, func(confirmed, total int64) {
		if confirmed < previous || confirmed >= total {
			t.Error("unconfirmed or duplicate progress")
		}
		previous = confirmed
	})
	mu.Lock()
	storedCount := len(stored)
	mu.Unlock()
	if err != nil || calls.Load() != count+1 || failed.Load() != 1 || peak.Load() != 2 || storedCount != count {
		t.Fatalf("constrained upload failed: err=%v calls=%d failed=%d peak=%d stored=%d", err, calls.Load(), failed.Load(), peak.Load(), storedCount)
	}
	foundReduction, foundRetry := false, false
	for _, entry := range m.logs.snapshot(0).Entries {
		foundReduction = foundReduction || entry.Message == "SaveNexus(CN) · upload.concurrency.adjusted" && strings.Contains(entry.Detail, "previous=2 current=1")
		foundRetry = foundRetry || entry.Message == "SaveNexus(CN) · upload.chunk.retry"
	}
	if !foundReduction || !foundRetry {
		t.Fatal("missing upload recovery diagnostics")
	}
}

type moonPacedReader struct{ data []byte }

func (r *moonPacedReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	time.Sleep(30 * time.Millisecond)
	n := copy(p, r.data[:min(len(r.data), 32)])
	r.data = r.data[n:]
	return n, nil
}

func TestMoonSlowHTTPSUploadSurvivesSilentResponse(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("http2=%v", http2), func(t *testing.T) {
			payload := bytes.Repeat([]byte{42}, 512)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || !bytes.Equal(body, payload) {
					t.Error("slow upload was interrupted", err)
				}
				if http2 != (r.ProtoMajor == 2) {
					t.Error("wrong HTTP protocol", r.Proto)
				}
				fmt.Fprint(w, `{}`)
			}))
			server.EnableHTTP2 = http2
			server.StartTLS()
			defer server.Close()
			client := server.Client()
			transport := client.Transport.(*http.Transport).Clone()
			defer transport.CloseIdleConnections()
			transport.ForceAttemptHTTP2 = http2
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				return moonIdleConn{Conn: conn, idleBudget: 200 * time.Millisecond}, nil
			}
			client.Transport = transport
			client.Timeout = 5 * time.Second
			req, _ := http.NewRequest(http.MethodPost, server.URL, &moonPacedReader{data: payload})
			req.ContentLength = int64(len(payload))
			response, err := client.Do(req)
			if err != nil {
				t.Fatalf("healthy slow HTTPS upload timed out: %v", err)
			}
			response.Body.Close()
		})
	}
}
