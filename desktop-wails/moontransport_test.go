package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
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

func TestSaveProviderDefaultsToCN(t *testing.T) {
	for _, value := range []string{"", "moon", "garlic", "invalid"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
			dir := accountDataDir()
			if value != "" {
				os.MkdirAll(dir, 0700)
				os.WriteFile(filepath.Join(dir, "save-provider"), []byte(value), 0600)
			}
			c := newGarlicClient()
			defer c.moon.http.CloseIdleConnections()
			if got := c.status().Provider; (got == "moon") != (value != "garlic") {
				t.Fatalf("provider %q from %q", got, value)
			}
		})
	}
}

func TestMoonActiveUploadKeepsResponseReaderAlive(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	conn := moonIdleConn{Conn: local, idleBudget: 200 * time.Millisecond}
	readDone := make(chan error, 1)
	go func() {
		var ack [1]byte
		_, err := conn.Read(ack[:])
		readDone <- err
	}()
	go func() {
		var payload [7]byte
		if _, err := io.ReadFull(remote, payload[:]); err == nil {
			remote.Write([]byte{1})
		}
	}()
	// The server acknowledges only after the entire payload arrives. Sending
	// keeps making progress for longer than the connection's idle budget.
	for i := 0; i < 7; i++ {
		if _, err := conn.Write([]byte{42}); err != nil {
			t.Fatal(err)
		}
		if i < 6 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if err := <-readDone; err != nil {
		t.Fatalf("response reader timed out while upload was progressing: %v", err)
	}
}

func TestMoonIdleConnectionStillTimesOut(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	conn := moonIdleConn{Conn: local, idleBudget: 20 * time.Millisecond}
	_, err := conn.Read(make([]byte, 1))
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Fatalf("stalled connection has no timeout: %v", err)
	}
}

func TestMoonEdgesRotateWithinOriginalHostname(t *testing.T) {
	var addresses []string
	d := &moonEdgeDialer{
		lookup: func(_ context.Context, host string) ([]net.IPAddr, error) {
			if host != "notgot.xyz" {
				t.Fatal(host)
			}
			return []net.IPAddr{{IP: net.ParseIP("192.0.2.1")}, {IP: net.ParseIP("192.0.2.2")}, {IP: net.ParseIP("192.0.2.1")}}, nil
		},
		dial: func(_ context.Context, network, address string) (net.Conn, error) {
			addresses = append(addresses, address)
			if len(addresses) == 1 {
				return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("edge unavailable")}
			}
			a, b := net.Pipe()
			b.Close()
			return a, nil
		},
	}
	for i := 0; i < 2; i++ {
		c, e := d.DialContext(context.Background(), "tcp", "notgot.xyz:443")
		if e != nil {
			t.Fatal(e)
		}
		c.Close()
	}
	if len(addresses) != 3 || addresses[0] != "192.0.2.1:443" || addresses[1] != "192.0.2.2:443" || addresses[2] != "192.0.2.2:443" {
		t.Fatal(addresses)
	}
	if moonRetryable(x509.HostnameError{}) {
		t.Fatal("certificate failures must not be retried")
	}
	if _, err := moonRetryDelay(http.Header{"Retry-After": []string{"120"}}, 0); err == nil {
		t.Fatal("server cooldown was ignored")
	}
}

func TestMoonDoesNotFollowCredentialRedirects(t *testing.T) {
	var leaked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Add(1) }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) }))
	defer server.Close()
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	m.base = server.URL
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	res, err := m.request(context.Background(), http.MethodGet, moonJobs+"/example", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || leaked.Load() != 0 {
		t.Fatal("credential redirect followed")
	}
}

func TestMoonRetriesOnlyRepeatableRequests(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, retryAfter string
		status, wantCalls, wantStatus  int
		wantError                      bool
	}{
		{"poll recovers", http.MethodGet, moonJobs + "/one-game", "0", 503, 2, 200, false},
		{"respect long cooldown", http.MethodGet, moonJobs + "/one-game", "120", 429, 1, 0, true},
		{"permission denied", http.MethodGet, moonJobs + "/one-game", "", 403, 1, 403, false},
		{"uncertain completion", http.MethodPost, moonJobs + "/uploads/complete?upload_id=example", "0", 503, 1, 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			var query string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count := calls.Add(1)
				if r.Method == http.MethodGet {
					if current := r.URL.Query().Get("_tr"); current == "" || current == query {
						t.Error("read reused a cache key")
					} else {
						query = current
					}
				}
				if count == 1 {
					w.Header().Set("Retry-After", tc.retryAfter)
					w.WriteHeader(tc.status)
				}
				fmt.Fprint(w, "{}")
			}))
			defer server.Close()
			m := newMoonService(t.TempDir())
			defer m.http.CloseIdleConnections()
			m.base = server.URL
			m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
			res, err := m.request(context.Background(), tc.method, tc.path, nil, "")
			if (err != nil) != tc.wantError {
				t.Fatalf("error %v", err)
			}
			if res != nil {
				defer res.Body.Close()
				if res.StatusCode != tc.wantStatus {
					t.Errorf("status %d, want %d", res.StatusCode, tc.wantStatus)
				}
			}
			if int(calls.Load()) != tc.wantCalls {
				t.Errorf("requests %d, want %d", calls.Load(), tc.wantCalls)
			}
		})
	}
}

func TestMoonChunkCancellationWhileQueued(t *testing.T) {
	for i := 0; i < moonTransferLanes; i++ {
		moonBulkSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < moonTransferLanes; i++ {
			<-moonBulkSlots
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	if err := m.postChunk(ctx, moonJobs+"/uploads/chunk/0", []byte("test")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued upload did not cancel: %v", err)
	}
}

func TestMoonChunkAckDeadlineIsRetryable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	defer server.Close()
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	m.base = server.URL
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.logs = newClientLog(t.TempDir())
	ctx := context.Background()
	_, _, _, err := m.chunkAttempt(ctx, moonJobs+"/uploads/chunk/0", []byte("test"), 20*time.Millisecond, false)
	if !errors.Is(err, context.DeadlineExceeded) || !moonRetryable(err) || ctx.Err() != nil {
		t.Fatalf("acknowledgement timeout cannot be retried: %v", err)
	}
	entries := m.logs.snapshot(0).Entries
	var failure *ClientLogEntry
	for i := range entries {
		if entries[i].Level == "error" {
			failure = &entries[i]
		}
	}
	if failure == nil || !strings.Contains(failure.Detail, "Request timed out") || strings.Contains(strings.ToLower(failure.Message), "cancel") {
		t.Fatalf("wrong timeout diagnostic: %+v", entries)
	}
}

func TestMoonChunkAckBudgetStartsAfterPayload(t *testing.T) {
	m := newMoonService(t.TempDir())
	defer m.http.CloseIdleConnections()
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.http.Transport = moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
		// Sending the bytes can take longer than waiting for their acknowledgement.
		if err := waitGarlicContext(r.Context(), 40*time.Millisecond); err != nil {
			return nil, err
		}
		httptrace.ContextClientTrace(r.Context()).WroteRequest(httptrace.WroteRequestInfo{})
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
	_, status, _, err := m.chunkAttempt(context.Background(), moonJobs+"/uploads/chunk/0", []byte("test"), 20*time.Millisecond, false)
	if err != nil || status != 200 {
		t.Fatalf("healthy slow upload used acknowledgement budget: %v", err)
	}
}

// Real multipart/ZIP framing and a local fake provider exercise the complete
// seven-image -> one archive -> one job flow without processing game bytes.
func TestMoonSingleGameZIPAndChunkRetry(t *testing.T) {
	const upload = "0123456789abcdef0123456789abcdef"
	var initialized, completed, firstChunk, active, peak atomic.Int32
	var acknowledged atomic.Bool
	var chunksMu sync.Mutex
	chunks := map[int][]byte{}
	var init struct {
		Size int64  `json:"total_size"`
		SHA  string `json:"sha256"`
		Type string `json:"content_type"`
	}
	var result bytes.Buffer
	output := zip.NewWriter(&result)
	for i := 0; i < 7; i++ {
		w, _ := output.Create(fmt.Sprintf("sdimg_slot%d/data.bin", i))
		w.Write([]byte("test result"))
	}
	output.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Worker-Key") != "test-worker-token" || r.Header.Get("Cache-Control") == "" {
			t.Error("missing scoped auth/cache headers")
		}
		switch {
		case r.URL.Path == moonJobs+"/uploads/init":
			initialized.Add(1)
			if err := json.NewDecoder(r.Body).Decode(&init); err != nil {
				t.Error(err)
			}
			fmt.Fprintf(w, `{"upload_id":"%s","chunk_size":128}`, upload)
		case strings.HasPrefix(r.URL.Path, moonJobs+"/uploads/chunk/"):
			now := active.Add(1)
			defer active.Add(-1)
			for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
			}
			time.Sleep(3 * time.Millisecond)
			index, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, moonJobs+"/uploads/chunk/"))
			data, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			if r.URL.Query().Get("upload_id") != upload {
				t.Error("new upload ID on retry")
			}
			chunksMu.Lock()
			prior, exists := chunks[index]
			if exists && !bytes.Equal(prior, data) {
				t.Error("chunk changed on retry")
			}
			chunks[index] = data
			chunksMu.Unlock()
			if index == 0 && firstChunk.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, "{}")
		case r.URL.Path == moonJobs+"/uploads/complete":
			completed.Add(1)
			var body bytes.Buffer
			chunksMu.Lock()
			for i := 0; i < len(chunks); i++ {
				body.Write(chunks[i])
			}
			chunksMu.Unlock()
			if int64(body.Len()) != init.Size || moonDigest(body.String()) != init.SHA {
				t.Error("multipart changed")
			}
			_, params, _ := mime.ParseMediaType(init.Type)
			form, err := multipart.NewReader(&body, params["boundary"]).ReadForm(1 << 20)
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			defer form.RemoveAll()
			files := form.File["files"]
			if len(files) != 1 || files[0].Filename != "encrypted-save.zip" {
				t.Error("expected one game ZIP")
				w.WriteHeader(400)
				return
			}
			f, err := files[0].Open()
			if err != nil {
				t.Error(err)
				return
			}
			data, err := io.ReadAll(f)
			f.Close()
			if err != nil {
				t.Error(err)
			}
			z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil || len(z.File) != 7 {
				t.Error("missing images from game archive", err)
			}
			acknowledged.Store(true)
			fmt.Fprint(w, `{"job_id":"one-game"}`)
		case r.URL.Path == moonJobs+"/one-game":
			if r.URL.Query().Get("_tr") == "" {
				t.Error("poll can be cached")
			}
			fmt.Fprint(w, `{"status":"done"}`)
		case r.URL.Path == moonJobs+"/one-game/result":
			w.Write(result.Bytes())
		default:
			t.Error("unexpected provider request", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	service := newMoonService(t.TempDir())
	defer service.http.CloseIdleConnections()
	service.base = server.URL
	service.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	client := &garlicClient{moon: service}
	client.moonEnabled.Store(true)
	manager := &ps5TransferManager{garlic: client, logs: newClientLog(t.TempDir())}
	dir := t.TempDir()
	var images []ps5DownloadFileRecord
	for i := 0; i < 7; i++ {
		name := fmt.Sprintf("image%d", i)
		os.WriteFile(filepath.Join(dir, name), []byte(fmt.Sprintf("image fixture %d", i)), 0600)
		images = append(images, ps5DownloadFileRecord{Image: true, Local: name, RemotePath: fmt.Sprintf("PPSA01547/sdimg_slot%d", i)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	path, names, _, err := manager.decryptImages(ctx, dir, images, nil, func(p garlicFileJobProgress) {
		if p.FilesTotal != 1 {
			t.Error("per-image jobs reintroduced")
		}
		if p.UploadTotalBytes > 0 && p.UploadedBytes >= p.UploadTotalBytes && !acknowledged.Load() {
			t.Error("100 percent before acknowledgement")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if initialized.Load() != 1 || completed.Load() != 1 || firstChunk.Load() != 2 || peak.Load() > moonTransferLanes || peak.Load() < 2 || len(names) != 7 {
		t.Fatalf("jobs/chunks/concurrency: %d/%d/%d/%d", initialized.Load(), completed.Load(), firstChunk.Load(), peak.Load())
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, result.Bytes()) {
		t.Fatal("result changed", err)
	}
}
