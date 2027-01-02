package modulehub

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type serviceTestTransport func(*http.Request) (*http.Response, error)

func (f serviceTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func serviceReply(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}
func testServiceTransport(base http.RoundTripper) *serviceTransport {
	return &serviceTransport{base: base, routes: &serviceRoutes{}, headerBudget: 100 * time.Millisecond, probeBudget: 100 * time.Millisecond}
}
func serviceTestRequest(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r, e := http.NewRequest(method, ServiceOrigin+"/v2/"+path, reader)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func resetError() error {
	return &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer private-ip")}
}

func TestServiceRouteReadFailoverKeepsRangeAndAuthorization(t *testing.T) {
	calls := []string{}
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Host+r.URL.Path)
		if r.URL.Host == "api.xcsave.fun" {
			return nil, resetError()
		}
		if r.URL.Path == WebsiteAPIPath+"healthz" {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Fatal("probe carried credentials")
			}
			return serviceReply(r, 200, `{"status":"ok"}`), nil
		}
		if r.URL.Host != "xcsave.fun" || r.URL.Path != WebsiteAPIPath+"downloads/item" || r.URL.RawQuery != "part=2" {
			t.Fatal("incorrect fixed gateway", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer private-token" || r.Header.Get("Range") != "bytes=10-19" || r.Header.Get("Cookie") != "" {
			t.Fatal("headers changed or host cookie forwarded")
		}
		response := serviceReply(r, 206, "0123456789")
		response.Header.Set("Set-Cookie", "private")
		return response, nil
	}))
	req := serviceTestRequest(t, "GET", "downloads/item?part=2", "")
	req.Header.Set("Authorization", "Bearer private-token")
	req.Header.Set("Range", "bytes=10-19")
	req.Header.Set("Cookie", "api-only=private")
	response, e := tr.RoundTrip(req)
	if e != nil {
		t.Fatal(e)
	}
	defer response.Body.Close()
	if response.StatusCode != 206 || response.Request != req || response.Header.Get("Set-Cookie") != "" || req.URL.Host != "api.xcsave.fun" {
		t.Fatal("response/original request policy changed")
	}
	if len(calls) != 3 {
		t.Fatal("unexpected route attempts", calls)
	}
}
func TestServiceRouteWriteSelectsHealthyRouteBeforeSendingBody(t *testing.T) {
	sent := 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v2/healthz" {
			return nil, resetError()
		}
		if r.URL.Path == WebsiteAPIPath+"healthz" {
			return serviceReply(r, 200, `{"status":"ok"}`), nil
		}
		if r.URL.Host != "xcsave.fun" {
			t.Fatal("write sent to failed route")
		}
		sent++
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"deviceId":"sample"}` {
			t.Fatal("request body changed")
		}
		return serviceReply(r, 200, `{"ok":true}`), nil
	}))
	req := serviceTestRequest(t, "POST", "auth/start", `{"deviceId":"sample"}`)
	response, e := tr.RoundTrip(req)
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	if sent != 1 {
		t.Fatal("write replayed")
	}
}
func TestServiceRouteNeverReplaysFailedWrites(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			sent := 0
			tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "/healthz") {
					return serviceReply(r, 200, `{"status":"ok"}`), nil
				}
				sent++
				return nil, resetError()
			}))
			_ = tr.routes.selectNode(ServiceNodeOfficial)
			_, _, generation, _ := tr.routes.state()
			tr.routes.remember(routeOfficial, generation)
			_, e := tr.RoundTrip(serviceTestRequest(t, method, "auth/poll/sample", `{"proof":"private"}`))
			if e == nil || sent != 1 {
				t.Fatal("write repeated", e, sent)
			}
			_, active, _, known := tr.routes.state()
			if !known || active != routeWebsite {
				t.Fatal("next user retry did not retain healthy route")
			}
		})
	}
}
func TestServiceRouteDoesNotRetryHTTPAuthenticationErrors(t *testing.T) {
	calls := 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return serviceReply(r, 401, `{"error":"login required"}`), nil
	}))
	response, e := tr.RoundTrip(serviceTestRequest(t, "GET", "auth/me", ""))
	if e != nil || response.StatusCode != 401 || calls != 1 {
		t.Fatal("HTTP status retried")
	}
	response.Body.Close()
}
func TestServiceRouteScopeAndUntrustedHealth(t *testing.T) {
	for _, raw := range []string{"https://example.com/v2/modules", "http://api.xcsave.fun/v2/modules", "https://api.xcsave.fun.evil/v2/modules", "https://api.xcsave.fun:8443/v2/modules", "https://api.xcsave.fun/v1/modules"} {
		calls := 0
		tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) { calls++; return nil, resetError() }))
		req, _ := http.NewRequest("GET", raw, nil)
		_, _ = tr.RoundTrip(req)
		if calls != 1 {
			t.Fatal("untrusted origin used recovery", raw)
		}
	}
	for _, kind := range []string{"html", "redirect", "invalid-cert"} {
		t.Run(kind, func(t *testing.T) {
			actual := 0
			tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "api.xcsave.fun" {
					return nil, resetError()
				}
				if !strings.HasSuffix(r.URL.Path, "healthz") {
					actual++
					t.Fatal("unverified gateway used")
				}
				if kind == "invalid-cert" {
					return nil, x509.UnknownAuthorityError{}
				}
				if kind == "redirect" {
					response := serviceReply(r, 302, "")
					response.Header.Set("Location", "https://other.test")
					return response, nil
				}
				response := serviceReply(r, 200, "<html>ok</html>")
				response.Header.Set("Content-Type", "text/html")
				return response, nil
			}))
			_, e := tr.RoundTrip(serviceTestRequest(t, "GET", "modules", ""))
			if e == nil || actual != 0 {
				t.Fatal("untrusted health accepted")
			}
		})
	}
}
func TestServiceRouteTLSFailureIsNotReplayed(t *testing.T) {
	calls := 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) { calls++; return nil, x509.UnknownAuthorityError{} }))
	_, e := tr.RoundTrip(serviceTestRequest(t, "GET", "modules", ""))
	if e == nil || calls != 1 {
		t.Fatal("TLS validation failure did not fail closed")
	}
}
func TestServiceRouteHeaderBudgetDoesNotTruncateStreamingBody(t *testing.T) {
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		reader, writer := io.Pipe()
		go func() { time.Sleep(35 * time.Millisecond); writer.Write([]byte("complete")); writer.Close() }()
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: reader, Request: r}, nil
	}))
	tr.headerBudget = 5 * time.Millisecond
	response, e := tr.RoundTrip(serviceTestRequest(t, "GET", "downloads/item", ""))
	if e != nil {
		t.Fatal(e)
	}
	defer response.Body.Close()
	body, e := io.ReadAll(response.Body)
	if e != nil || string(body) != "complete" {
		t.Fatal("large body truncated", e)
	}
}
func TestServiceRouteConcurrentProbeAndCancellation(t *testing.T) {
	var mu sync.Mutex
	probes := 0
	writes := 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "healthz") {
			mu.Lock()
			probes++
			mu.Unlock()
			time.Sleep(10 * time.Millisecond)
			return serviceReply(r, 200, `{"status":"ok"}`), nil
		}
		mu.Lock()
		writes++
		mu.Unlock()
		return serviceReply(r, 200, `{}`), nil
	}))
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			r := serviceTestRequest(t, "POST", "auth/start", `{}`)
			response, e := tr.RoundTrip(r)
			if e != nil {
				t.Error(e)
			} else {
				response.Body.Close()
			}
		}()
	}
	group.Wait()
	if probes != 1 || writes != 8 {
		t.Fatal("probe coordination failed", probes, writes)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := serviceTestRequest(t, "GET", "modules", "").WithContext(ctx)
	cancelTr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() }))
	_, e := cancelTr.RoundTrip(r)
	if !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation lost")
	}
}
func TestServiceNetworkErrorDoesNotExposePrivateDetails(t *testing.T) {
	cause := errors.New(`Get https://api.xcsave.fun/v2/auth/poll/private?token=private-token read tcp 192.168.1.5:1234: connection reset`)
	safe := newServiceNetworkError(cause)
	if strings.Contains(safe.Error(), "private") || strings.Contains(safe.Error(), "192.168") || strings.Contains(safe.Error(), "https://") || !errors.Is(safe, cause) {
		t.Fatal("unsafe or uninspectable failure")
	}
}

func TestLiveOfficialWebsiteFallback(t *testing.T) {
	if os.Getenv("XCSAVE_VERIFY_SERVICE_FALLBACK") != "1" {
		t.Skip("opt-in live service check")
	}
	base := serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.xcsave.fun" {
			return nil, resetError()
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	transport := ServiceTransport(base)
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, row := range []struct {
		path   string
		status int
	}{
		{"healthz", 200}, {"modules?os=windows&arch=amd64&runtime=native", 200}, {"auth/me", 401},
	} {
		req := serviceTestRequest(t, "GET", row.path, "")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 8<<20))
		response.Body.Close()
		if err != nil || response.StatusCode != row.status {
			t.Fatalf("gateway %s: status=%d error=%v", strings.Split(row.path, "?")[0], response.StatusCode, err)
		}
		t.Logf("API hostname blocked: %s recovered through official website (HTTP %d)", strings.Split(row.path, "?")[0], response.StatusCode)
	}
}
