package modulehub

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type probeTestResolver struct {
	ips map[string][]string
	err map[string]error
}

func (r probeTestResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	if err := r.err[host]; err != nil {
		return nil, err
	}
	out := make([]net.IPAddr, 0, len(r.ips[host]))
	for _, raw := range r.ips[host] {
		if ip := net.ParseIP(raw); ip != nil {
			out = append(out, net.IPAddr{IP: ip})
		}
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return out, nil
}

func probeTestTransport(t *testing.T, handle func(*http.Request) (*http.Response, error)) serviceTestTransport {
	t.Helper()
	return serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("health probe carried method or credentials")
		}
		if !strings.Contains(r.URL.RawQuery, "probe=") || r.Header.Get("Cache-Control") != "no-cache" {
			t.Fatal("health probe did not bypass intermediary caches")
		}
		return handle(r)
	})
}

func TestProbeServiceNodesMeasuresBothAndSelectsFastest(t *testing.T) {
	if err := SetServiceNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetServiceNode(ServiceNodeAuto) })
	transport := probeTestTransport(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v2/healthz":
			time.Sleep(25 * time.Millisecond)
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case "/v3/healthz":
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		default:
			t.Fatal("unexpected probe target", r.URL)
		}
		return nil, nil
	})
	resolver := probeTestResolver{ips: map[string][]string{
		"api.xcsave.fun":  {"203.0.113.10"},
		"savecdn.uuze.cn": {"203.0.113.20"},
	}}
	report := probeServiceNodes(context.Background(), newServiceProbeClient(transport, resolver, time.Second))
	if report.Selected != ServiceNodeEdgeOne || report.Fastest != ServiceNodeEdgeOne || report.ProbedAt == 0 {
		t.Fatalf("unexpected selection report: %+v", report)
	}
	if len(report.Nodes) != 2 || report.Nodes[0].ID != ServiceNodeOfficial || report.Nodes[1].ID != ServiceNodeEdgeOne {
		t.Fatalf("unexpected node order: %+v", report.Nodes)
	}
	official, node2 := report.Nodes[0], report.Nodes[1]
	if !official.Available || official.ViaFallback || official.Endpoint != ServiceOrigin+"/v2/healthz" || official.IP != "203.0.113.10" {
		t.Fatalf("unexpected official probe: %+v", official)
	}
	if !node2.Available || node2.ViaFallback || node2.Endpoint != Node2Origin+"/v3/healthz" || node2.IP != "203.0.113.20" {
		t.Fatalf("unexpected node 2 probe: %+v", node2)
	}
	if official.LatencyMS < 20 || node2.LatencyMS > official.LatencyMS {
		t.Fatalf("latency did not distinguish the nodes: official=%d node2=%d", official.LatencyMS, node2.LatencyMS)
	}
}

func TestProbeOfficialUsesWebsiteFallbackOnlyWhenAPIUnreachable(t *testing.T) {
	transport := probeTestTransport(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "api.xcsave.fun":
			return nil, &net.DNSError{Err: "no such host", Name: r.URL.Host, IsNotFound: true}
		case "xcsave.fun":
			if r.URL.Path != WebsiteAPIPath+"healthz" {
				t.Fatal("fallback probe used the wrong gateway path", r.URL)
			}
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case Node2Host:
			return serviceReply(r, 404, `not found`), nil
		default:
			t.Fatal("unexpected host", r.URL.Host)
		}
		return nil, nil
	})
	resolver := probeTestResolver{
		ips: map[string][]string{"xcsave.fun": {"203.0.113.30"}, "savecdn.uuze.cn": {"203.0.113.40"}},
		err: map[string]error{"api.xcsave.fun": &net.DNSError{Err: "no such host", Name: "api.xcsave.fun", IsNotFound: true}},
	}
	report := probeServiceNodes(context.Background(), newServiceProbeClient(transport, resolver, time.Second))
	official, node2 := report.Nodes[0], report.Nodes[1]
	if !official.Available || !official.ViaFallback || official.Endpoint != WebsiteOrigin+WebsiteAPIPath+"healthz" || official.IP != "203.0.113.30" {
		t.Fatalf("official website fallback not reported: %+v", official)
	}
	if node2.Available || node2.Error != "http_error" || node2.StatusCode != 404 {
		t.Fatalf("node 2 HTTP error not reported: %+v", node2)
	}
	if report.Fastest != ServiceNodeOfficial {
		t.Fatalf("fastest = %q", report.Fastest)
	}
}

func TestProbeNode2RequiresXcsaveMarkerAndClassifiesFailures(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		content    string
		transport  error
		wantError  string
		wantStatus int
	}{
		{name: "other-service", status: 200, body: `{"status":"ok","service":"savenexus"}`, wantError: "invalid_response", wantStatus: 200},
		{name: "invalid-json", status: 200, body: `<html>not json</html>`, content: "text/html", wantError: "invalid_response", wantStatus: 200},
		{name: "http-404", status: 404, body: `not found`, wantError: "http_error", wantStatus: 404},
		{name: "dns", transport: &net.DNSError{Err: "no such host", Name: Node2Host, IsNotFound: true}, wantError: "dns_failed"},
	}
	for _, row := range cases {
		t.Run(row.name, func(t *testing.T) {
			transport := probeTestTransport(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == Node2Host {
					if row.transport != nil {
						return nil, row.transport
					}
					response := serviceReply(r, row.status, row.body)
					if row.content != "" {
						response.Header.Set("Content-Type", row.content)
					}
					return response, nil
				}
				return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
			})
			resolver := probeTestResolver{ips: map[string][]string{
				"api.xcsave.fun":  {"203.0.113.10"},
				"savecdn.uuze.cn": {"203.0.113.20"},
			}}
			report := probeServiceNodes(context.Background(), newServiceProbeClient(transport, resolver, time.Second))
			node2 := report.Nodes[1]
			if node2.Available || node2.Error != row.wantError || node2.StatusCode != row.wantStatus {
				t.Fatalf("node 2 result = %+v", node2)
			}
			if node2.LatencyMS != 0 {
				t.Fatalf("unavailable node kept a latency: %+v", node2)
			}
		})
	}
}

func TestProbeNode2TimeoutIsReported(t *testing.T) {
	transport := probeTestTransport(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == Node2Host {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
	})
	resolver := probeTestResolver{ips: map[string][]string{
		"api.xcsave.fun":  {"203.0.113.10"},
		"savecdn.uuze.cn": {"203.0.113.20"},
	}}
	started := time.Now()
	report := probeServiceNodes(context.Background(), newServiceProbeClient(transport, resolver, 40*time.Millisecond))
	node2 := report.Nodes[1]
	if node2.Available || node2.Error != "timeout" {
		t.Fatalf("node 2 timeout result = %+v", node2)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("probe budget was not enforced: %s", elapsed)
	}
}

func TestLiveServiceNodeProbeOptIn(t *testing.T) {
	if os.Getenv("XCSAVE_VERIFY_SERVICE_NODES") != "1" {
		t.Skip("opt-in live service node probe")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	report := ProbeServiceNodes(ctx)
	t.Logf("live node report: %+v", report)
	if len(report.Nodes) != 2 || !report.Nodes[0].Available || report.Nodes[0].Error != "" {
		t.Fatalf("official node unavailable: %+v", report.Nodes)
	}
	if os.Getenv("XCSAVE_VERIFY_NODE2") == "1" && (!report.Nodes[1].Available || report.Nodes[1].Error != "") {
		t.Fatalf("node 2 unavailable: %+v", report.Nodes[1])
	}
}

func TestServiceNodeSelectionValidation(t *testing.T) {
	t.Cleanup(func() { _ = SetServiceNode(ServiceNodeAuto) })
	if err := SetServiceNode("invalid"); err == nil {
		t.Fatal("invalid node accepted")
	}
	for _, id := range []string{ServiceNodeOfficial, ServiceNodeEdgeOne, ServiceNodeAuto} {
		if err := SetServiceNode(id); err != nil || SelectedServiceNode() != id {
			t.Fatalf("select %q: %v, selected=%q", id, err, SelectedServiceNode())
		}
	}
	options := ServiceNodeOptions()
	if len(options) != 2 || options[0].BaseURL != "https://api.xcsave.fun/v2" || options[0].FallbackURL != "https://xcsave.fun/client-api/v2" || options[1].BaseURL != "https://savecdn.uuze.cn/v3" {
		t.Fatalf("unexpected node options: %+v", options)
	}
}
