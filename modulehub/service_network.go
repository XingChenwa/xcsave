package modulehub

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// WebsiteAPIPath is a fixed first-party gateway, not a configurable proxy.
const WebsiteAPIPath = "/client-api/v2/"

const serviceRouteTTL = 3 * time.Minute

var (
	officialServiceRoutes serviceRoutes
	serviceProbeSequence  atomic.Uint64
)

// The routes behind the two selectable nodes. Node 1 is the original API with
// the official website gateway as its backup. Node 2 is independent and never
// falls back to, or proxies, the website.
const (
	routeOfficial = "official"
	routeWebsite  = "website"
	routeEdgeOne  = "edgeone"
)

type serviceRoute struct {
	ID            string
	Host          string
	Prefix        string
	Website       bool
	RequireMarker bool
}

var serviceRouteList = []serviceRoute{
	{ID: routeOfficial, Host: "api.xcsave.fun", Prefix: "/v2/"},
	{ID: routeWebsite, Host: "xcsave.fun", Prefix: WebsiteAPIPath, Website: true},
	{ID: routeEdgeOne, Host: Node2Host, Prefix: Node2APIPath + "/", RequireMarker: true},
}

func serviceRouteByID(id string) (serviceRoute, bool) {
	for _, route := range serviceRouteList {
		if route.ID == id {
			return route, true
		}
	}
	return serviceRoute{}, false
}

// routeOrder keeps the original route first for "auto"/"official" and puts the
// selected node first for node 2. The remaining routes are recovery paths only,
// so node 2 cannot displace the original API or website gateway.
func routeOrder(preference string) []string {
	if preference == ServiceNodeEdgeOne {
		return []string{routeEdgeOne, routeOfficial, routeWebsite}
	}
	return []string{routeOfficial, routeWebsite, routeEdgeOne}
}

func firstRoute(preference string) string {
	return routeOrder(preference)[0]
}

type serviceRoutes struct {
	mu         sync.Mutex
	preferred  string
	generation uint64
	active     string
	expires    time.Time
	checking   chan struct{}
}

func normalizedServiceNode(id string) string {
	switch id {
	case ServiceNodeOfficial, ServiceNodeEdgeOne, ServiceNodeAuto:
		return id
	default:
		return ServiceNodeAuto
	}
}

func (s *serviceRoutes) selectNode(id string) error {
	switch id {
	case ServiceNodeAuto, ServiceNodeOfficial, ServiceNodeEdgeOne:
	default:
		return fmt.Errorf("服务节点无效")
	}
	s.mu.Lock()
	s.preferred = id
	s.generation++
	s.active = ""
	s.expires = time.Time{}
	s.mu.Unlock()
	return nil
}

func (s *serviceRoutes) selected() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return normalizedServiceNode(s.preferred)
}

func (s *serviceRoutes) state() (preferred, active string, generation uint64, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	preferred = normalizedServiceNode(s.preferred)
	generation = s.generation
	if s.active != "" && time.Now().Before(s.expires) {
		active, known = s.active, true
	}
	return preferred, active, generation, known
}

func (s *serviceRoutes) remember(route string, generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.generation {
		return
	}
	if _, ok := serviceRouteByID(route); !ok {
		return
	}
	s.active = route
	s.expires = time.Now().Add(serviceRouteTTL)
}

// ServiceTransport adds first-party route recovery without changing the
// caller's TLS, DNS, proxy, redirect, authentication or body-size policy.
// A nil base resolves http.DefaultTransport at request time.
func ServiceTransport(base http.RoundTripper) http.RoundTripper {
	return &serviceTransport{base: base, routes: &officialServiceRoutes, headerBudget: 5 * time.Second, probeBudget: 4 * time.Second}
}

type serviceTransport struct {
	base                      http.RoundTripper
	routes                    *serviceRoutes
	headerBudget, probeBudget time.Duration
}

func (t *serviceTransport) CloseIdleConnections() {
	if closer, ok := t.transport().(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func officialServiceRequest(r *http.Request) bool {
	return r.URL != nil && r.URL.Scheme == "https" && r.URL.Host == "api.xcsave.fun" && r.URL.User == nil && r.URL.Fragment == "" &&
		strings.HasPrefix(r.URL.Path, "/v2/") && strings.HasPrefix(r.URL.EscapedPath(), "/v2/") &&
		(r.Host == "" || r.Host == r.URL.Host)
}

func (t *serviceTransport) transport() http.RoundTripper {
	if t.base != nil {
		return t.base
	}
	return http.DefaultTransport
}

// mapped rewrites a first-party /v2 request onto the selected route. Only the
// fixed route table can be selected; the caller's URL is never used as an
// arbitrary proxy target.
func (t *serviceTransport) mapped(r *http.Request, routeID string) *http.Request {
	next := r.Clone(r.Context())
	route, ok := serviceRouteByID(routeID)
	if !ok || route.ID == routeOfficial {
		return next
	}
	next.URL.Scheme = "https"
	next.URL.Host = route.Host
	next.URL.Path = route.Prefix + strings.TrimPrefix(r.URL.Path, "/v2/")
	if r.URL.RawPath != "" {
		next.URL.RawPath = route.Prefix + strings.TrimPrefix(r.URL.RawPath, "/v2/")
	}
	next.Host = next.URL.Host
	// Host-only API cookies and proxy credentials must not cross origins.
	next.Header.Del("Cookie")
	next.Header.Del("Proxy-Authorization")
	return next
}

type serviceBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *serviceBody) Close() error { defer b.cancel(); return b.ReadCloser.Close() }

func (t *serviceTransport) attempt(r *http.Request, routeID string) (*http.Response, error) {
	next := t.mapped(r, routeID)
	ctx, cancel := context.WithCancel(next.Context())
	next = next.WithContext(ctx)
	timer := time.AfterFunc(t.headerBudget, cancel)
	response, err := t.transport().RoundTrip(next)
	timer.Stop()
	if err != nil {
		cancel()
		return nil, err
	}
	// The short budget covers connection/headers, not a large response body.
	if response.Body != nil {
		response.Body = &serviceBody{response.Body, cancel}
	} else {
		cancel()
	}
	response.Request = r
	if routeID != routeOfficial {
		response.Header.Del("Set-Cookie")
	}
	return response, nil
}

func (t *serviceTransport) healthy(ctx context.Context, routeID string) bool {
	route, ok := serviceRouteByID(routeID)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, t.probeBudget)
	defer cancel()
	// A unique probe value keeps a CDN from answering a cached health result.
	nonce := strconv.FormatUint(serviceProbeSequence.Add(1), 36) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	target := "https://" + route.Host + route.Prefix + "healthz?probe=" + nonce
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", "xcsave-network-check")
	response, err := t.transport().RoundTrip(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
		return false
	}
	var body struct {
		Status  string `json:"status"`
		Service string `json:"service"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&body) != nil || body.Status != "ok" {
		return false
	}
	// savecdn.uuze.cn also hosts an unrelated service at "/". Require xcsave's
	// marker on node 2 so a stray JSON health response cannot be mistaken for it.
	return !route.RequireMarker || body.Service == Node2Service
}

// resolve returns the first healthy route in preference order, skipping the
// route that just failed. Concurrent requests share one probe sequence.
func (t *serviceTransport) resolve(ctx context.Context, avoid string) (string, error) {
	for {
		t.routes.mu.Lock()
		if t.routes.active != "" && time.Now().Before(t.routes.expires) && t.routes.active != avoid {
			active := t.routes.active
			t.routes.mu.Unlock()
			return active, nil
		}
		if wait := t.routes.checking; wait != nil {
			t.routes.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-wait:
				continue
			}
		}
		wait := make(chan struct{})
		t.routes.checking = wait
		generation := t.routes.generation
		preferred := normalizedServiceNode(t.routes.preferred)
		t.routes.mu.Unlock()

		selected := ""
		for _, candidate := range routeOrder(preferred) {
			if candidate == avoid {
				continue
			}
			if t.healthy(ctx, candidate) {
				selected = candidate
				break
			}
			if ctx.Err() != nil {
				break
			}
		}

		t.routes.mu.Lock()
		if selected != "" && generation == t.routes.generation {
			t.routes.active = selected
			t.routes.expires = time.Now().Add(serviceRouteTTL)
		}
		if t.routes.checking == wait {
			t.routes.checking = nil
		}
		close(wait)
		t.routes.mu.Unlock()

		if selected != "" {
			return selected, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("official API routes unavailable")
	}
}

func (t *serviceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !officialServiceRequest(r) {
		return t.transport().RoundTrip(r)
	}
	preferred, active, generation, known := t.routes.state()
	route := active
	safeRead := (r.Method == http.MethodGet || r.Method == http.MethodHead) && (r.Body == nil || r.Body == http.NoBody)
	for _, sensitive := range []string{"/auth/browser/", "/oauth/callback", "/developer/login", "/yuanshen/login"} {
		if strings.Contains(r.URL.Path, sensitive) {
			safeRead = false
		}
	}
	// Select a healthy route before a state-changing request. Never replay a
	// login ticket, consumed poll result, upload, or other write on an error.
	if !known && !safeRead {
		selected, err := t.resolve(r.Context(), "")
		if err != nil {
			return nil, newServiceNetworkError(err)
		}
		route = selected
	}
	if route == "" {
		// A plain read can try the preferred route immediately. Its failure is
		// recovered below at most once through a verified alternate route.
		route = firstRoute(preferred)
	}
	response, err := t.attempt(r, route)
	if err == nil {
		// Node 2 can be misrouted to its co-hosted site, a CDN error page, or a
		// broken rule. Such an HTTP response is not a working API route even
		// though the TCP connection succeeded. Genuine xcsave responses carry
		// the node marker; otherwise 2xx and JSON API errors are accepted.
		if route == routeEdgeOne && node2ResponseFailure(response) {
			if response.Body != nil {
				_ = response.Body.Close()
			}
			if !safeRead {
				// A write may already have reached the origin. Never replay it;
				// just mark node 2 as the failed route for the next user retry.
				_, _ = t.resolve(r.Context(), route)
				return nil, newServiceNetworkError(errors.New("node 2 response failed route check"))
			}
			alternate, routeErr := t.resolve(r.Context(), route)
			if routeErr == nil {
				response, err = t.attempt(r, alternate)
				if err == nil {
					return response, nil
				}
			} else {
				err = routeErr
			}
			return nil, newServiceNetworkError(err)
		}
		if !known {
			t.routes.remember(route, generation)
		}
		return response, nil
	}
	if r.Context().Err() != nil {
		return nil, newServiceNetworkError(r.Context().Err())
	}
	if !serviceConnectionFailure(err) {
		return nil, newServiceNetworkError(err)
	}
	alternate, routeErr := t.resolve(r.Context(), route)
	if routeErr == nil && safeRead {
		response, err = t.attempt(r, alternate)
		if err == nil {
			return response, nil
		}
	}
	return nil, newServiceNetworkError(err)
}

// node2ResponseFailure distinguishes a genuine xcsave API response from an
// infrastructure error returned through EdgeOne (for example an
// unrelated-service 404 page on savecdn.uuze.cn, an EdgeOne 522 page, or a redirect). The server
// marks every node 2 response, including business errors, with
// X-XCSave-Node: edgeone. If a proxy strips that header, JSON API errors and
// all 2xx responses are still accepted, while HTML 404/403/5xx are treated as
// route failures so reads can move to the original node and writes are never
// replayed.
func node2ResponseFailure(response *http.Response) bool {
	if response == nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(response.Header.Get(Node2ResponseHeader)), Node2ResponseValue) {
		return false
	}
	status := response.StatusCode
	if status >= 200 && status < 300 {
		return false
	}
	if status >= 300 && status < 400 || status >= 500 {
		return true
	}
	// Other non-2xx statuses include genuine API responses (400/401/403/404/
	// 409/422/429) and EdgeOne/nginx error pages. JSON comes from the API;
	// HTML, text and missing content types are treated as a broken route.
	contentType := strings.ToLower(strings.TrimSpace(response.Header.Get("Content-Type")))
	return !strings.HasPrefix(contentType, "application/json")
}

func serviceConnectionFailure(err error) bool {
	var cert *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	if errors.As(err, &cert) || errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &hostname) {
		return false
	}
	var network net.Error
	return errors.As(err, &network) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(strings.ToLower(err.Error()), "connection reset")
}

type ServiceNetworkError struct {
	cause  error
	Reason string
}

func (e *ServiceNetworkError) Error() string {
	return "xcsave 服务暂时无法连接，请重试（" + e.Reason + "）"
}
func (e *ServiceNetworkError) Unwrap() error { return e.cause }
func newServiceNetworkError(err error) *ServiceNetworkError {
	reason := "connection_failed"
	var dns *net.DNSError
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		reason = "connection_interrupted"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		reason = "timeout"
	case errors.As(err, &dns):
		reason = "dns_failed"
	case strings.Contains(strings.ToLower(err.Error()), "reset"):
		reason = "connection_reset"
	}
	return &ServiceNetworkError{err, reason}
}
