package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const moonTestTicket = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const moonTestProof = "0123456789abcdef0123456789abcdef"
const moonTestID = "0123456789abcdef0123456789abcdef"

type moonCDNTransportFunc func(*http.Request) (*http.Response, error)

func (f moonCDNTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func moonCDNFixture(t *testing.T, origin, edge http.HandlerFunc) *moonService {
	t.Helper()
	o, e := httptest.NewServer(origin), httptest.NewServer(edge)
	t.Cleanup(o.Close)
	t.Cleanup(e.Close)
	m := newMoonService(t.TempDir())
	m.base = o.URL
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.cdn = &moonCDN{origin: o.URL, edge: e.URL, client: e.Client(), upload: true, download: true}
	t.Cleanup(m.http.CloseIdleConnections)
	t.Cleanup(m.cdn.client.CloseIdleConnections)
	return m
}

func moonTicketReply(w http.ResponseWriter) {
	fmt.Fprintf(w, `{"ticket":%q,"proof":%q}`, moonTestTicket, moonTestProof)
}

func moonProofHeaders(w http.ResponseWriter) {
	w.Header().Set("X-SG-Proof", moonTestProof)
	w.Header().Set("Cache-Control", "private, no-store")
}

func TestMoonCDNUploadUsesScopedTicketAndNoCredentials(t *testing.T) {
	var tickets, edges, direct, controls atomic.Int32
	data := bytes.Repeat([]byte{42}, 128<<10)
	m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Worker-Key") != "test-worker-token" || r.Header.Get("X-Moon-Session") != "reservation" {
			t.Error("origin authorization missing")
		}
		switch r.URL.Path {
		case moonJobs + "/edge-ticket":
			tickets.Add(1)
			body, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || len(body) != 0 || r.URL.RawQuery != "" || r.Header.Get("Origin") != "" ||
				r.Header.Get("X-SG-Path") != "/api/v1/jobs/uploads/chunk/0?upload_id="+moonTestID || r.Header.Get("X-SG-Size") != "131072" {
				t.Error("incorrect ticket scope")
			}
			moonTicketReply(w)
		case moonJobs + "/uploads/chunk/0":
			direct.Add(1)
			fmt.Fprint(w, `{}`)
		case moonJobs + "/uploads/init", moonJobs + "/uploads/complete":
			controls.Add(1)
			fmt.Fprint(w, `{}`)
		default:
			t.Error("unexpected origin operation", r.URL.Path)
		}
	}, func(w http.ResponseWriter, r *http.Request) {
		edges.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/_sgx/u/"+moonTestTicket || r.ContentLength != int64(len(data)) || r.Header.Get("Content-Type") != "application/octet-stream" {
			t.Error("incorrect CDN upload")
		}
		for _, name := range []string{"X-Worker-Key", "X-Moon-Session", "Authorization", "Cookie", "Origin", "X-SG-Path", "X-SG-Size", "Range", "X-SG-Range", "X-SG-Etag"} {
			if r.Header.Get(name) != "" {
				t.Error("origin information leaked to CDN", name)
			}
		}
		if r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("missing uncompressed transfer")
		}
		body, _ := io.ReadAll(r.Body)
		if !bytes.Equal(body, data) {
			t.Error("chunk bytes changed")
		}
		moonProofHeaders(w)
		fmt.Fprint(w, `{}`)
	})
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(m.cdn.edge)
	jar.SetCookies(u, []*http.Cookie{{Name: "must-not-leak", Value: "secret"}})
	m.cdn.client.Jar = jar
	ctx := context.WithValue(context.Background(), moonSessionKey{}, &moonReservation{SID: "reservation"})
	if err := m.post(ctx, moonJobs+"/uploads/init", map[string]string{"kind": "test"}, nil); err != nil {
		t.Fatal(err)
	}
	path := moonJobs + "/uploads/chunk/0?upload_id=" + moonTestID
	if err := m.postChunk(ctx, path, data); err != nil {
		t.Fatal(err)
	}
	if err := m.postChunk(ctx, path, []byte("small chunk")); err != nil {
		t.Fatal(err)
	}
	if err := m.post(ctx, moonJobs+"/uploads/complete?upload_id="+moonTestID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if tickets.Load() != 1 || edges.Load() != 1 || direct.Load() != 1 || controls.Load() != 2 {
		t.Fatal("control or transfer replay", tickets.Load(), edges.Load(), direct.Load(), controls.Load())
	}
}

func TestMoonCDNUploadFallbackAndBusinessErrors(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		status                int
		proof, store          string
		wantOrigin, wantError bool
	}{
		{"bad proof", 200, "wrong", "no-store", true, false},
		{"missing no-store", 200, moonTestProof, "public", true, false},
		{"expired ticket", 410, moonTestProof, "no-store", true, false},
		{"edge outage", 503, moonTestProof, "no-store", true, false},
		{"edge timeout", 408, moonTestProof, "no-store", true, false},
		{"not authorized", 401, moonTestProof, "no-store", false, true},
		{"permission denied", 403, moonTestProof, "no-store", false, true},
		{"conflict", 409, moonTestProof, "no-store", false, true},
		{"truncated denial", 403, moonTestProof, "no-store", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var direct, tickets atomic.Int32
			m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
					tickets.Add(1)
					moonTicketReply(w)
					return
				}
				direct.Add(1)
				fmt.Fprint(w, `{}`)
			}, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-SG-Proof", tc.proof)
				w.Header().Set("Cache-Control", tc.store)
				if tc.name == "truncated denial" {
					w.Header().Set("Content-Length", "100")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{}`)
			})
			path := moonJobs + "/uploads/chunk/0?upload_id=" + moonTestID
			err := m.postChunk(context.Background(), path, make([]byte, 128<<10))
			if (err != nil) != tc.wantError || (direct.Load() == 1) != tc.wantOrigin || tickets.Load() != 1 {
				t.Fatal(err, direct.Load(), tickets.Load())
			}
			if tc.wantOrigin {
				if m.cdn.ready(m.base, true) || !m.cdn.ready(m.base, false) {
					t.Fatal("cooldown must affect only the failed direction")
				}
				if err := m.postChunk(context.Background(), path, make([]byte, 128<<10)); err != nil || tickets.Load() != 1 || direct.Load() != 2 {
					t.Fatal("cooldown did not keep the next transfer on origin", err)
				}
				m.cdn.mu.Lock()
				m.cdn.uploadUntil = time.Now().Add(-time.Second)
				m.cdn.mu.Unlock()
				if !m.cdn.ready(m.base, true) {
					t.Fatal("edge did not recover after cooldown")
				}
			}
		})
	}
}

func TestMoonCDNAckTimeoutFallsBackToFreshOrigin(t *testing.T) {
	var direct, tickets atomic.Int32
	data := bytes.Repeat([]byte{42}, 128<<10)
	m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			tickets.Add(1)
			moonTicketReply(w)
			return
		}
		direct.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(body, data) || r.URL.Query().Get("upload_id") != moonTestID {
			t.Error("fallback changed the upload", err)
		}
		fmt.Fprint(w, `{}`)
	}, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done() // Accept the bytes but never acknowledge this chunk.
	})
	base := m.http.Transport
	m.http.Transport = moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			if trace := httptrace.ContextClientTrace(r.Context()); trace != nil && trace.WroteRequest != nil {
				t.Error("ticket request started the chunk acknowledgement timer")
			}
		}
		return base.RoundTrip(r)
	})
	ctx, cancel := context.WithTimeout(context.Background(), moonFirstChunkBudget+5*time.Second)
	defer cancel()
	err := m.postChunk(ctx, moonJobs+"/uploads/chunk/0?upload_id="+moonTestID, data)
	if err != nil || ctx.Err() != nil || direct.Load() != 1 || tickets.Load() != 1 {
		t.Fatalf("CDN timeout cancelled the upload instead of falling back: %v, origin=%d tickets=%d", err, direct.Load(), tickets.Load())
	}
}

func TestMoonCDNTicketDoesNotConsumeAckBudget(t *testing.T) {
	m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			t.Error("unexpected origin upload")
		}
		time.Sleep(60 * time.Millisecond)
		moonTicketReply(w)
	}, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		moonProofHeaders(w)
		fmt.Fprint(w, `{}`)
	})
	used, status, _, err := m.chunkAttempt(context.Background(), moonJobs+"/uploads/chunk/0?upload_id="+moonTestID,
		make([]byte, 128<<10), 30*time.Millisecond, true)
	if err != nil || !used || status != 200 {
		t.Fatalf("ticket consumed acknowledgement budget: %v", err)
	}
}

func TestMoonCDNUserCancellationDoesNotTriggerFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var direct atomic.Int32
	m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			moonTicketReply(w)
			return
		}
		direct.Add(1)
	}, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	})
	m.logs = newClientLog(t.TempDir())
	err := m.postChunk(ctx, moonJobs+"/uploads/chunk/0?upload_id="+moonTestID, make([]byte, 128<<10))
	if !errors.Is(err, context.Canceled) || direct.Load() != 0 || !m.cdn.ready(m.base, true) {
		t.Fatalf("user cancellation treated as CDN failure: %v, direct=%d", err, direct.Load())
	}
	for _, entry := range m.logs.snapshot(0).Entries {
		if entry.Level != "info" || strings.Contains(entry.Message, "回原站") {
			t.Fatalf("user cancellation logged as route failure: %+v", entry)
		}
	}
}

func TestMoonCDNUploadRetryUsesRecoveredEdgeWithFreshTicket(t *testing.T) {
	var tickets, edges, direct atomic.Int32
	data := bytes.Repeat([]byte{42}, 128<<10)
	var m *moonService
	m = moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			tickets.Add(1)
			moonTicketReply(w)
			return
		}
		direct.Add(1)
		body, _ := io.ReadAll(r.Body)
		if !bytes.Equal(body, data) || r.URL.Query().Get("upload_id") != moonTestID {
			t.Error("origin retry changed the chunk")
		}
		// Model the edge cooldown expiring while the origin was unavailable.
		m.cdn.mu.Lock()
		m.cdn.uploadUntil = time.Now().Add(-time.Second)
		m.cdn.mu.Unlock()
		w.WriteHeader(503)
	}, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !bytes.Equal(body, data) {
			t.Error("edge retry changed the chunk")
		}
		moonProofHeaders(w)
		if edges.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, `{}`)
	})
	err := m.postChunk(context.Background(), moonJobs+"/uploads/chunk/0?upload_id="+moonTestID, data)
	if err != nil || tickets.Load() != 2 || edges.Load() != 2 || direct.Load() != 1 {
		t.Fatalf("upload stayed on unavailable origin: %v tickets=%d edges=%d origin=%d", err, tickets.Load(), edges.Load(), direct.Load())
	}
}

func TestMoonCDNFailuresReduceConcurrencyBeforeFallback(t *testing.T) {
	for _, mode := range []string{"overloaded", "broken response", "bad proof"} {
		t.Run(mode, func(t *testing.T) {
			flow := newMoonUploadFlow(10, nil)
			var direct atomic.Int32
			m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
					moonTicketReply(w)
					return
				}
				direct.Add(1)
				flow.mu.Lock()
				limit := flow.limit
				flow.mu.Unlock()
				wantLimit := 1
				if mode == "bad proof" {
					wantLimit = 2
				}
				if limit != wantLimit {
					t.Error("origin fallback started before reducing congestion", limit)
				}
				io.Copy(io.Discard, r.Body)
				fmt.Fprint(w, `{}`)
			}, func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				moonProofHeaders(w)
				if mode == "overloaded" {
					w.WriteHeader(503)
				} else if mode == "broken response" {
					w.Header().Set("Content-Length", "100")
					fmt.Fprint(w, `{}`)
				} else {
					w.Header().Set("X-SG-Proof", "wrong")
					fmt.Fprint(w, `{}`)
				}
			})
			ctx := context.WithValue(context.Background(), moonUploadFlowKey{}, flow)
			err := m.postChunk(ctx, moonJobs+"/uploads/chunk/0?upload_id="+moonTestID, make([]byte, 128<<10))
			if err != nil || direct.Load() != 1 {
				t.Fatal("congested edge did not recover on origin", err, direct.Load())
			}
		})
	}
}

func TestMoonCDNFallbackUsesIndependentHTTP1Connection(t *testing.T) {
	var tickets, uploads atomic.Int32
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			tickets.Add(1)
			if r.ProtoMajor != 2 {
				t.Error("control connection changed protocol", r.Proto)
			}
			moonTicketReply(w)
			return
		}
		uploads.Add(1)
		if r.ProtoMajor != 1 {
			t.Error("fallback reused HTTP/2 instead of an independent HTTP/1 connection", r.Proto)
		}
		io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, `{}`)
	}))
	origin.EnableHTTP2 = true
	origin.StartTLS()
	defer origin.Close()
	edge := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Error("initial CDN request did not use the normal HTTP/2 connection", r.Proto)
		}
		io.Copy(io.Discard, r.Body)
		moonProofHeaders(w)
		w.WriteHeader(504)
	}))
	edge.EnableHTTP2 = true
	edge.StartTLS()
	defer edge.Close()
	m := newMoonService(t.TempDir())
	m.http.CloseIdleConnections()
	m.http = origin.Client()
	m.http.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	defer m.http.CloseIdleConnections()
	m.base = origin.URL
	m.account = moonAccount{Token: "test-worker-token", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	m.cdn = &moonCDN{origin: origin.URL, edge: edge.URL, client: edge.Client(), upload: true}
	m.cdn.client.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	defer m.cdn.client.CloseIdleConnections()
	err := m.postChunk(context.Background(), moonJobs+"/uploads/chunk/0?upload_id="+moonTestID, make([]byte, 128<<10))
	if err != nil || tickets.Load() != 1 || uploads.Load() != 1 {
		t.Fatal("fresh fallback failed", err, tickets.Load(), uploads.Load())
	}
	// The control transport still has HTTP/2 enabled after the upload fallback.
	if !m.http.Transport.(*http.Transport).ForceAttemptHTTP2 {
		t.Fatal("upload fallback modified the shared control transport")
	}
}

func TestMoonCDNResultsHeadAndPartialBodyFallback(t *testing.T) {
	for _, mode := range []string{"complete", "truncated", "etag mismatch", "length mismatch", "denied", "ignored range"} {
		t.Run(mode, func(t *testing.T) {
			data := []byte("complete result bytes")
			var heads, gets, tickets, edges atomic.Int32
			m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
					tickets.Add(1)
					if r.Header.Get("X-SG-Size") != "0" || r.Header.Get("X-SG-Range") != "" || r.Header.Get("X-SG-Etag") != "" || r.Header.Get("X-SG-Path") != "/api/v1/jobs/"+moonTestID+"/result" {
						t.Error("whole result ticket has incorrect scope")
					}
					moonTicketReply(w)
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(data)))
				w.Header().Set("ETag", `"result-v1"`)
				if r.Method == http.MethodHead {
					heads.Add(1)
					return
				}
				gets.Add(1)
				w.Write(data)
			}, func(w http.ResponseWriter, r *http.Request) {
				edges.Add(1)
				if r.Header.Get("X-Worker-Key") != "" || r.Header.Get("X-Moon-Session") != "" || r.Header.Get("Range") != "" || r.Method != http.MethodGet || r.URL.Path != "/_sgx/r/"+moonTestTicket {
					t.Error("credential leak or incorrect edge GET")
				}
				moonProofHeaders(w)
				w.Header().Set("ETag", `"result-v1"`)
				w.Header().Set("Content-Length", fmt.Sprint(len(data)))
				switch mode {
				case "truncated":
					w.Write(data[:3])
					return
				case "etag mismatch":
					w.Header().Set("ETag", `"result-v2"`)
				case "length mismatch":
					w.Header().Set("Content-Length", "3")
					w.Write(data[:3])
					return
				case "denied":
					w.Header().Del("Content-Length")
					w.WriteHeader(403)
					return
				case "ignored range":
					w.WriteHeader(206) // No ranges were requested; reject a partial file.
				}
				w.Write(data)
			})
			path := filepath.Join(t.TempDir(), "result.zip")
			err := m.fetch(context.Background(), moonTestID, path, nil)
			if mode == "denied" {
				if err == nil || gets.Load() != 0 {
					t.Fatal("business denial bypassed on origin", err, gets.Load())
				}
				return
			}
			got, readErr := os.ReadFile(path)
			wantOrigin := int32(1)
			if mode == "complete" {
				wantOrigin = 0
			}
			if err != nil || readErr != nil || !bytes.Equal(got, data) || gets.Load() != wantOrigin || heads.Load() != 1 || tickets.Load() != 1 || edges.Load() != 1 {
				t.Fatal("result mismatch/replayed control", err, readErr, gets.Load(), heads.Load(), tickets.Load(), edges.Load())
			}
			if mode != "complete" && (m.cdn.ready(m.base, false) || !m.cdn.ready(m.base, true)) {
				t.Fatal("download cooldown affected upload")
			}
		})
	}
}

func TestMoonCDNTicketFailureRedirectAndProviderBinding(t *testing.T) {
	for _, mode := range []string{"direct", "not deployed", "malformed", "redirect", "disabled", "other provider"} {
		t.Run(mode, func(t *testing.T) {
			var tickets, edges, direct, redirected atomic.Int32
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1) }))
			defer other.Close()
			m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
					tickets.Add(1)
					switch mode {
					case "direct":
						w.WriteHeader(204)
					case "not deployed":
						w.WriteHeader(404)
					case "malformed":
						fmt.Fprint(w, `{"ticket":"wrong","proof":"wrong"}`)
					default:
						moonTicketReply(w)
					}
					return
				}
				direct.Add(1)
				fmt.Fprint(w, `{}`)
			}, func(w http.ResponseWriter, r *http.Request) {
				edges.Add(1)
				http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			})
			if mode == "disabled" {
				m.cdn.upload = false
			} else if mode == "other provider" {
				m.cdn.origin = moonOrigin
			}
			path := moonJobs + "/uploads/chunk/0?upload_id=" + moonTestID
			if err := m.postChunk(context.Background(), path, make([]byte, 128<<10)); err != nil || direct.Load() != 1 || redirected.Load() != 0 {
				t.Fatal("unsafe or failed fallback", err, direct.Load(), redirected.Load())
			}
			if mode == "redirect" && edges.Load() != 1 || mode != "redirect" && edges.Load() != 0 {
				t.Fatal("unexpected edge requests", edges.Load())
			}
			if (mode == "disabled" || mode == "other provider") && tickets.Load() != 0 {
				t.Fatal("unrelated provider requested CDN credentials")
			}
		})
	}
}

func TestMoonCDNHeadNetworkFailureUsesOnlySameResultGET(t *testing.T) {
	for _, unauthorized := range []bool{false, true} {
		t.Run(fmt.Sprint(unauthorized), func(t *testing.T) {
			var gets, tickets, edges atomic.Int32
			m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
					tickets.Add(1)
				}
				if r.Method == http.MethodHead {
					w.WriteHeader(401)
					return
				}
				gets.Add(1)
				fmt.Fprint(w, "same result")
			}, func(w http.ResponseWriter, r *http.Request) { edges.Add(1) })
			if !unauthorized {
				base := m.http.Transport
				m.http.Transport = moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
					if r.Method == http.MethodHead {
						return nil, context.DeadlineExceeded
					}
					return base.RoundTrip(r)
				})
			}
			err := m.fetch(context.Background(), moonTestID, filepath.Join(t.TempDir(), "result.zip"), nil)
			if (err != nil) != unauthorized || unauthorized && gets.Load() != 0 || !unauthorized && gets.Load() != 1 || tickets.Load() != 0 || edges.Load() != 0 {
				t.Fatal("incorrect HEAD fallback", err, gets.Load(), tickets.Load(), edges.Load())
			}
		})
	}
}

func TestMoonCDNConnectionFailureDoesNotLogTicketOrReplayControls(t *testing.T) {
	var direct, tickets atomic.Int32
	m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/edge-ticket") {
			tickets.Add(1)
			moonTicketReply(w)
			return
		}
		direct.Add(1)
		fmt.Fprint(w, `{}`)
	}, func(w http.ResponseWriter, r *http.Request) { t.Error("transport should fail before network") })
	m.logs = newClientLog(t.TempDir())
	m.cdn.client.Transport = moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: context.DeadlineExceeded}
	})
	path := moonJobs + "/uploads/chunk/0?upload_id=" + moonTestID
	if err := m.postChunk(context.Background(), path, make([]byte, 128<<10)); err != nil || tickets.Load() != 1 || direct.Load() != 1 {
		t.Fatal("network failure did not fall back once", err, tickets.Load(), direct.Load())
	}
	for _, entry := range m.logs.entries {
		if strings.Contains(entry.Detail+entry.Message, moonTestTicket) || strings.Contains(entry.Detail+entry.Message, "_sgx") || strings.Contains(entry.Detail+entry.Message, moonTestProof) {
			t.Fatal("ticket or proof appeared in log")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.postChunk(ctx, path, make([]byte, 128<<10)); !errors.Is(err, context.Canceled) || direct.Load() != 1 {
		t.Fatal("cancelled operation restarted on origin", err, direct.Load())
	}
}
