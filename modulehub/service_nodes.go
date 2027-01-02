package modulehub

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultServiceProbeBudget = 4 * time.Second

// ServiceNodeOption describes a selectable node for the client. BaseURL is the
// public API prefix; FallbackURL is only the original website gateway used by
// node 1, never by node 2.
type ServiceNodeOption struct {
	ID          string `json:"id"`
	BaseURL     string `json:"baseUrl"`
	FallbackURL string `json:"fallbackUrl,omitempty"`
}

// ServiceNodeProbe is a credential-free health and latency measurement.
type ServiceNodeProbe struct {
	ID          string   `json:"id"`
	Available   bool     `json:"available"`
	LatencyMS   int64    `json:"latencyMs"`
	Endpoint    string   `json:"endpoint,omitempty"`
	IP          string   `json:"ip,omitempty"`
	IPs         []string `json:"ips,omitempty"`
	ViaFallback bool     `json:"viaFallback,omitempty"`
	Error       string   `json:"error,omitempty"`
	StatusCode  int      `json:"statusCode,omitempty"`
}

// ServiceNodeReport is the startup speed test result. Fastest is the lowest
// latency among available nodes and is empty when neither node answers.
type ServiceNodeReport struct {
	Nodes    []ServiceNodeProbe `json:"nodes"`
	Selected string             `json:"selected"`
	Fastest  string             `json:"fastest"`
	ProbedAt int64              `json:"probedAt"`
}

func ServiceNodeOptions() []ServiceNodeOption {
	return []ServiceNodeOption{
		{ID: ServiceNodeOfficial, BaseURL: ServiceOrigin + "/v2", FallbackURL: WebsiteOrigin + strings.TrimSuffix(WebsiteAPIPath, "/")},
		{ID: ServiceNodeEdgeOne, BaseURL: Node2Origin + Node2APIPath},
	}
}

// SelectedServiceNode returns the persisted preference. Missing or unknown
// values are treated as "auto", preserving the original two-route behavior.
func SelectedServiceNode() string {
	return officialServiceRoutes.selected()
}

// SetServiceNode switches the preferred node immediately and clears the cached
// route so the next request is resolved against the new preference.
func SetServiceNode(id string) error {
	return officialServiceRoutes.selectNode(id)
}

type serviceNodeResolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

type serviceProbeClient struct {
	client   *http.Client
	resolver serviceNodeResolver
	budget   time.Duration
}

func newServiceProbeClient(transport http.RoundTripper, resolver serviceNodeResolver, budget time.Duration) *serviceProbeClient {
	if transport == nil {
		transport = http.DefaultTransport
	}
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	if budget <= 0 {
		budget = defaultServiceProbeBudget
	}
	return &serviceProbeClient{
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		resolver: resolver,
		budget:   budget,
	}
}

// ProbeServiceNodes tests both nodes concurrently. It never sends account
// tokens or cookies, never follows redirects, and uses a unique query value so
// a CDN cannot answer from a cached health result.
func ProbeServiceNodes(ctx context.Context) ServiceNodeReport {
	return probeServiceNodes(ctx, newServiceProbeClient(http.DefaultTransport, net.DefaultResolver, defaultServiceProbeBudget))
}

func probeServiceNodes(ctx context.Context, probe *serviceProbeClient) ServiceNodeReport {
	type outcome struct {
		probe ServiceNodeProbe
	}
	results := make(chan outcome, 2)
	var group sync.WaitGroup
	for _, id := range []string{ServiceNodeOfficial, ServiceNodeEdgeOne} {
		group.Add(1)
		go func(id string) {
			defer group.Done()
			if id == ServiceNodeOfficial {
				results <- outcome{probe: probe.probeOfficial(ctx)}
				return
			}
			results <- outcome{probe: probe.probeNode2(ctx)}
		}(id)
	}
	group.Wait()
	close(results)
	byID := map[string]ServiceNodeProbe{}
	for item := range results {
		byID[item.probe.ID] = item.probe
	}
	report := ServiceNodeReport{
		Nodes:    []ServiceNodeProbe{byID[ServiceNodeOfficial], byID[ServiceNodeEdgeOne]},
		Selected: SelectedServiceNode(),
		ProbedAt: time.Now().Unix(),
	}
	var fastestLatency int64
	for _, node := range report.Nodes {
		if !node.Available {
			continue
		}
		if report.Fastest == "" || node.LatencyMS < fastestLatency {
			report.Fastest = node.ID
			fastestLatency = node.LatencyMS
		}
	}
	return report
}

func probeURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

func probeEndpointMarker() string {
	return strconv.FormatUint(serviceProbeSequence.Add(1), 36) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

func (p *serviceProbeClient) resolve(ctx context.Context, host string) []string {
	if p.resolver == nil || host == "" {
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, minDuration(p.budget, 2*time.Second))
	defer cancel()
	addresses, err := p.resolver.LookupIPAddr(lookupCtx, host)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(addresses))
	for _, address := range addresses {
		if address.IP == nil {
			continue
		}
		value := address.IP.String()
		if value == "" {
			continue
		}
		out = append(out, value)
		if len(out) == 8 {
			break
		}
	}
	return out
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func firstIP(ips []string) string {
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

type nodeAttempt struct {
	available  bool
	latencyMS  int64
	endpoint   string
	ips        []string
	statusCode int
	errorCode  string
}

func classifyProbeError(err error) string {
	if err == nil {
		return ""
	}
	var dns *net.DNSError
	var certificate *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var netErr net.Error
	switch {
	case errors.As(err, &dns):
		return "dns_failed"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &certificate), errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &hostname):
		return "tls_failed"
	default:
		return "connection_failed"
	}
}

func (p *serviceProbeClient) attempt(ctx context.Context, base, path, host string, requireMarker bool) nodeAttempt {
	endpoint := probeURL(base, path)
	attemptCtx, cancel := context.WithTimeout(ctx, p.budget)
	defer cancel()
	ipsCh := make(chan []string, 1)
	go func() { ipsCh <- p.resolve(attemptCtx, host) }()

	target := endpoint + "?probe=" + probeEndpointMarker()
	request, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, target, nil)
	if err != nil {
		<-ipsCh
		return nodeAttempt{endpoint: endpoint, errorCode: "invalid_request"}
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Cache-Control", "no-cache")
	request.Header.Set("User-Agent", "xcsave-node-probe/1")
	started := time.Now()
	response, err := p.client.Do(request)
	ips := <-ipsCh
	if err != nil {
		return nodeAttempt{endpoint: endpoint, ips: ips, errorCode: classifyProbeError(err)}
	}
	defer response.Body.Close()
	attempt := nodeAttempt{endpoint: endpoint, ips: ips, statusCode: response.StatusCode}
	if response.StatusCode != http.StatusOK {
		attempt.errorCode = "http_error"
		return attempt
	}
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
		attempt.errorCode = "invalid_response"
		return attempt
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err != nil {
		attempt.errorCode = "invalid_response"
		return attempt
	}
	var body struct {
		Status  string `json:"status"`
		Service string `json:"service"`
	}
	if json.Unmarshal(raw, &body) != nil || body.Status != "ok" || requireMarker && body.Service != Node2Service {
		attempt.errorCode = "invalid_response"
		return attempt
	}
	attempt.available = true
	attempt.latencyMS = time.Since(started).Milliseconds()
	if attempt.latencyMS < 0 {
		attempt.latencyMS = 0
	}
	return attempt
}

func probeFromAttempt(id string, attempt nodeAttempt, viaFallback bool) ServiceNodeProbe {
	result := ServiceNodeProbe{
		ID:          id,
		Available:   attempt.available,
		LatencyMS:   attempt.latencyMS,
		Endpoint:    attempt.endpoint,
		IP:          firstIP(attempt.ips),
		IPs:         attempt.ips,
		ViaFallback: viaFallback,
		Error:       attempt.errorCode,
		StatusCode:  attempt.statusCode,
	}
	if !result.Available {
		result.LatencyMS = 0
	}
	return result
}

func (p *serviceProbeClient) probeOfficial(ctx context.Context) ServiceNodeProbe {
	started := time.Now()
	primary := p.attempt(ctx, ServiceOrigin, "/v2/healthz", "api.xcsave.fun", false)
	if primary.available {
		attempt := primary
		attempt.latencyMS = time.Since(started).Milliseconds()
		return probeFromAttempt(ServiceNodeOfficial, attempt, false)
	}
	fallback := p.attempt(ctx, WebsiteOrigin, WebsiteAPIPath+"healthz", "xcsave.fun", false)
	if fallback.available {
		attempt := fallback
		attempt.latencyMS = time.Since(started).Milliseconds()
		return probeFromAttempt(ServiceNodeOfficial, attempt, true)
	}
	// Report the route that was tried last; it is the one the client would use
	// if node 1 were selected now.
	return probeFromAttempt(ServiceNodeOfficial, fallback, false)
}

func (p *serviceProbeClient) probeNode2(ctx context.Context) ServiceNodeProbe {
	attempt := p.attempt(ctx, Node2Origin, Node2APIPath+"/healthz", Node2Host, true)
	return probeFromAttempt(ServiceNodeEdgeOne, attempt, false)
}
