package modulehub

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func mustURL(raw string) *url.URL {
	parsed, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return parsed
}

func TestServiceRouteEdgeOneReadUsesOnlyNode2API(t *testing.T) {
	calls := []string{}
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Host+r.URL.Path+"?"+r.URL.RawQuery)
		if r.URL.Host != Node2Host || r.URL.Path != Node2APIPath+"/modules" || r.URL.RawQuery != "tag=test" {
			t.Fatal("unexpected node 2 target", r.URL)
		}
		if r.Host != Node2Host || r.Header.Get("Authorization") != "Bearer private-token" || r.Header.Get("Range") != "bytes=0-9" || r.Header.Get("Cookie") != "" {
			t.Fatal("node 2 headers were not isolated", r.Host, r.Header)
		}
		return serviceReply(r, 200, `{"modules":[]}`), nil
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	req := serviceTestRequest(t, "GET", "modules?tag=test", "")
	req.Header.Set("Authorization", "Bearer private-token")
	req.Header.Set("Range", "bytes=0-9")
	req.Header.Set("Cookie", "api-only=private")
	response, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.Request != req || req.URL.Host != "api.xcsave.fun" || len(calls) != 1 {
		t.Fatal("node 2 read changed the original request or made extra calls", calls)
	}
}

func TestServiceRouteEdgeOneWriteVerifiesMarkerBeforeSendingBody(t *testing.T) {
	calls := []string{}
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Host+r.URL.Path)
		switch r.URL.Path {
		case Node2APIPath + "/healthz":
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Fatal("node 2 probe carried credentials")
			}
			if !strings.Contains(r.URL.RawQuery, "probe=") {
				t.Fatal("node 2 probe did not bypass cache with a unique query")
			}
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case Node2APIPath + "/auth/start":
			if r.URL.Host != Node2Host || r.Header.Get("Authorization") != "Bearer private-token" || r.Header.Get("Cookie") != "" {
				t.Fatal("node 2 write headers were not isolated")
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"deviceId":"sample"}` {
				t.Fatal("request body changed")
			}
			return serviceReply(r, 200, `{"ok":true}`), nil
		default:
			t.Fatal("unexpected request", r.URL)
		}
		return nil, resetError()
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	req := serviceTestRequest(t, "POST", "auth/start", `{"deviceId":"sample"}`)
	req.Header.Set("Authorization", "Bearer private-token")
	req.Header.Set("Cookie", "api-only=private")
	response, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if len(calls) != 2 || calls[0] != "GET "+Node2Host+Node2APIPath+"/healthz" || calls[1] != "POST "+Node2Host+Node2APIPath+"/auth/start" {
		t.Fatal("node 2 write did not verify health first", calls)
	}
}

func TestServiceRouteEdgeOneRejectsUnrelatedHealthAndFallsBack(t *testing.T) {
	node2Health, node2Writes := 0, 0
	officialHealth, officialWrites := 0, 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v2/healthz":
			officialHealth++
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case Node2APIPath + "/healthz":
			node2Health++
			// savecdn.uuze.cn hosts another service at "/". A 200 JSON health
			// without xcsave's marker must not be accepted as node 2.
			return serviceReply(r, 200, `{"status":"ok","service":"savenexus"}`), nil
		case Node2APIPath + "/auth/start":
			node2Writes++
			t.Fatal("write sent to an unverified node 2")
		case "/v2/auth/start":
			officialWrites++
			return serviceReply(r, 200, `{"ok":true}`), nil
		default:
			t.Fatal("unexpected request", r.URL)
		}
		return nil, resetError()
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	req := serviceTestRequest(t, "POST", "auth/start", `{"deviceId":"sample"}`)
	response, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if node2Health != 1 || node2Writes != 0 || officialHealth != 1 || officialWrites != 1 {
		t.Fatalf("unexpected fallback counts: node2 health=%d writes=%d, official health=%d writes=%d", node2Health, node2Writes, officialHealth, officialWrites)
	}
}

func TestServiceRouteEdgeOneReadFailureFallsBackToOfficial(t *testing.T) {
	calls := []string{}
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.Host+r.URL.Path)
		switch {
		case r.URL.Host == Node2Host:
			return nil, resetError()
		case r.URL.Path == "/v2/healthz":
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case r.URL.Path == "/v2/modules":
			return serviceReply(r, 200, `{"modules":[]}`), nil
		default:
			t.Fatal("unexpected request", r.URL)
		}
		return nil, resetError()
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	req := serviceTestRequest(t, "GET", "modules", "")
	req.Header.Set("Authorization", "Bearer private-token")
	response, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	want := []string{"GET savecdn.uuze.cn/v3/modules", "GET api.xcsave.fun/v2/healthz", "GET api.xcsave.fun/v2/modules"}
	if len(calls) != len(want) {
		t.Fatal("unexpected calls", calls)
	}
	for index := range want {
		if calls[index] != want[index] {
			t.Fatal("unexpected calls", calls)
		}
	}
}

func TestServiceRouteNodeSelectionOrdersRoutesWithoutReplacingOriginal(t *testing.T) {
	for preference, want := range map[string][]string{
		ServiceNodeAuto:     {routeOfficial, routeWebsite, routeEdgeOne},
		ServiceNodeOfficial: {routeOfficial, routeWebsite, routeEdgeOne},
		ServiceNodeEdgeOne:  {routeEdgeOne, routeOfficial, routeWebsite},
	} {
		if got := routeOrder(preference); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s route order = %v, want %v", preference, got, want)
		}
	}
}

func htmlReply(r *http.Request, status int, body string) *http.Response {
	response := serviceReply(r, status, body)
	response.Header.Set("Content-Type", "text/html")
	return response
}

func TestNode2ResponseFailureClassification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		ctype  string
		marker string
		fail   bool
	}{
		{"marked-404", 404, "application/json", "edgeone", false},
		{"marked-503", 503, "text/html", "edgeone", false},
		{"json-404-no-marker", 404, "application/json", "", false},
		{"json-401-no-marker", 401, "application/json", "", false},
		{"json-429-no-marker", 429, "application/json", "", false},
		{"html-404-no-marker", 404, "text/html", "", true},
		{"html-403-no-marker", 403, "text/html", "", true},
		{"html-522-no-marker", 522, "text/html", "", true},
		{"html-429-no-marker", 429, "text/html", "", true},
		{"redirect-no-marker", 302, "text/html", "", true},
		{"ok-no-marker", 200, "application/octet-stream", "", false},
		{"empty-204-no-marker", 204, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &http.Request{Method: http.MethodGet, URL: mustURL("https://savecdn.uuze.cn/v3/test")}
			response := &http.Response{StatusCode: tc.status, Header: make(http.Header), Request: r}
			if tc.ctype != "" {
				response.Header.Set("Content-Type", tc.ctype)
			}
			if tc.marker != "" {
				response.Header.Set(Node2ResponseHeader, tc.marker)
			}
			if got := node2ResponseFailure(response); got != tc.fail {
				t.Fatalf("node2ResponseFailure = %v, want %v", got, tc.fail)
			}
		})
	}
}

func TestServiceRouteEdgeOneInvalidHTTPResponseFallsBackBeforeCaching(t *testing.T) {
	calls := []string{}
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Host+r.URL.Path)
		switch r.URL.Host {
		case Node2Host:
			return htmlReply(r, 404, `<html>SaveNexus nginx 404</html>`), nil
		case "api.xcsave.fun":
			switch r.URL.Path {
			case "/v2/healthz":
				return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
			case "/v2/modules":
				return serviceReply(r, 200, `{"modules":[]}`), nil
			}
		}
		t.Fatal("unexpected request", r.URL)
		return nil, resetError()
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		response, err := tr.RoundTrip(serviceTestRequest(t, "GET", "modules", ""))
		if err != nil {
			t.Fatalf("read %d: %v", attempt, err)
		}
		response.Body.Close()
		if response.StatusCode != 200 {
			t.Fatalf("read %d: status=%d", attempt, response.StatusCode)
		}
	}
	want := []string{"savecdn.uuze.cn/v3/modules", "api.xcsave.fun/v2/healthz", "api.xcsave.fun/v2/modules", "api.xcsave.fun/v2/modules"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("node 2 bad HTTP response was cached or not retried: %v", calls)
	}
	_, active, _, known := tr.routes.state()
	if !known || active != routeOfficial {
		t.Fatalf("active route after fallback = %q known=%v", active, known)
	}
}

func TestServiceRouteEdgeOneGenuineAPIErrorIsNotRetried(t *testing.T) {
	node2Calls, officialCalls := 0, 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != Node2Host {
			officialCalls++
			t.Fatal("genuine node 2 API error was retried on another route")
		}
		node2Calls++
		response := serviceReply(r, 404, `{"error":"资源不存在"}`)
		response.Header.Set(Node2ResponseHeader, Node2ResponseValue)
		return response, nil
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		response, err := tr.RoundTrip(serviceTestRequest(t, "GET", "saves/missing", ""))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 404 {
			t.Fatalf("status = %d", response.StatusCode)
		}
	}
	if node2Calls != 2 || officialCalls != 0 {
		t.Fatalf("node2Calls=%d officialCalls=%d", node2Calls, officialCalls)
	}
	_, active, _, known := tr.routes.state()
	if !known || active != routeEdgeOne {
		t.Fatalf("genuine node 2 response was not cached: %q known=%v", active, known)
	}
}

func TestServiceRouteEdgeOneInvalidWriteResponseIsNotReplayed(t *testing.T) {
	node2Writes, officialHealth, officialWrites := 0, 0, 0
	tr := testServiceTransport(serviceTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == Node2Host {
			node2Writes++
			return htmlReply(r, 502, `<html>bad gateway</html>`), nil
		}
		if r.URL.Host != "api.xcsave.fun" {
			t.Fatal("unexpected fallback host", r.URL.Host)
		}
		switch r.URL.Path {
		case "/v2/healthz":
			officialHealth++
			return serviceReply(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case "/v2/auth/start":
			officialWrites++
			return serviceReply(r, 200, `{"ok":true}`), nil
		}
		t.Fatal("unexpected official request", r.URL)
		return nil, resetError()
	}))
	if err := tr.routes.selectNode(ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	_, _, generation, _ := tr.routes.state()
	tr.routes.remember(routeEdgeOne, generation)

	if _, err := tr.RoundTrip(serviceTestRequest(t, "POST", "auth/start", `{"deviceId":"sample"}`)); err == nil {
		t.Fatal("invalid node 2 write response was not reported as a failure")
	}
	if node2Writes != 1 || officialHealth != 1 || officialWrites != 0 {
		t.Fatalf("write replay or missing route recovery: node2=%d officialHealth=%d officialWrites=%d", node2Writes, officialHealth, officialWrites)
	}
	_, active, _, known := tr.routes.state()
	if !known || active != routeOfficial {
		t.Fatalf("next retry did not use official route: %q known=%v", active, known)
	}
	response, err := tr.RoundTrip(serviceTestRequest(t, "POST", "auth/start", `{"deviceId":"sample"}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if node2Writes != 1 || officialWrites != 1 {
		t.Fatalf("next user retry did not move to official: node2=%d official=%d", node2Writes, officialWrites)
	}
}
