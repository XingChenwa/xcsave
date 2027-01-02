package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"

	"xcsave/modulehub"
)

func TestLoginReceiver(t *testing.T) {
	r, err := newLoginReceiver()
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	r.serve("abc", hubBaseURL, "")
	client := newAccountClient().httpClient
	proof := strings.Repeat("a", 43)
	for _, path := range []string{"/other?proof=" + proof, "/xcsave/abc?proof=bad", "/xcsave/abc?proof=" + proof} {
		resp, e := client.Get("http://" + r.listener.Addr().String() + path)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode == 404 && r.value() == "" {
			continue
		}
		if resp.StatusCode != 303 || r.value() != proof || resp.Header.Get("Location") != "https://xcsave.fun/auth/complete" {
			t.Fatal("bad receipt")
		}
	}
	if r.value() != proof {
		t.Fatal("no proof")
	}
}

func TestLoginReceiverReturnsToNode2Completion(t *testing.T) {
	r, err := newLoginReceiver()
	if err != nil {
		t.Fatal(err)
	}
	defer r.close()
	complete := modulehub.Node2Origin + modulehub.Node2APIPath + "/auth/complete"
	r.serve("abc", hubBaseURL, complete)
	client := newAccountClient().httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	proof := strings.Repeat("a", 43)
	resp, err := client.Get("http://" + r.listener.Addr().String() + "/xcsave/abc?proof=" + proof)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 303 || resp.Header.Get("Location") != complete || r.value() != proof {
		t.Fatalf("node 2 receipt: %d %q proof=%q", resp.StatusCode, resp.Header.Get("Location"), r.value())
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "xcsave-desktop-tests-*")
	if err == nil {
		_ = os.Setenv("XCSAVE_DATA_DIR", dir)
		defer os.RemoveAll(dir)
	}
	os.Exit(m.Run())
}

func TestHubIgnoresLegacySettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dir)
	t.Setenv("XCSAVE_ACCOUNT_BASE_URL", "https://other.example")
	t.Setenv("XCSAVE_MODULE_STORE_URL", "https://other.example")
	for _, file := range []string{"account.json", "module-store.json"} {
		if err := os.WriteFile(dir+"/"+file, []byte("{\"url\":\"https://other.example\"}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := newAccountClient()
	if c.baseURL != "https://api.xcsave.fun" || (&Desktop{}).ModuleStoreSettings().URL != c.baseURL || c.lastError != "" || c.token != "" {
		t.Fatal("legacy configuration or session loaded")
	}
}

func TestAccountBrowserLoginFlow(t *testing.T) {
	token := strings.Repeat("a", 43)
	pollToken := strings.Repeat("b", 43)
	browserToken := strings.Repeat("c", 43)
	userID := "100012"
	sessionPolls := 0
	loggedOut := false
	var server *httptest.Server
	var browserOpened string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/auth/start":
			if !strings.HasPrefix(r.Header.Get("User-Agent"), "xcsaveps5/") {
				t.Errorf("missing user agent: %q", r.Header.Get("User-Agent"))
			}
			var body struct {
				DeviceID string `json:"deviceId"`
				Website  bool   `json:"website"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !accountDeviceIDPattern.MatchString(body.DeviceID) || !body.Website {
				t.Errorf("invalid deviceId: %#v err=%v", body.DeviceID, err)
				http.Error(w, `{"error":"设备标识无效"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"loginId":"` + strings.Repeat("e", 32) + `","pollToken":"` + pollToken +
				`","browserUrl":"` + server.URL + `/v1/auth/browser/` + browserToken +
				`","expiresAt":` + `9999999999` + `,"interval":3}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/auth/poll/"):
			if r.Header.Get("Authorization") != "Bearer "+pollToken {
				http.Error(w, `{"error":"登录已失效"}`, http.StatusUnauthorized)
				return
			}
			sessionPolls++
			if sessionPolls == 1 {
				_, _ = w.Write([]byte(`{"status":"pending"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"complete","token":"` + token + `","user":{"id":"` + userID +
				`","name":"测试用户","email":"user@example.com","avatar":"https://example.com/avatar.png"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/auth/me":
			if r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, `{"error":"请登录个人账号"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"user":{"id":"` + userID + `","name":"测试用户","email":"user@example.com","avatar":"https://example.com/avatar.png"},"permissions":["experimental_progress","experimental_import","unknown"]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/auth/logout":
			loggedOut = true
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	})
	server = httptest.NewServer(handler)
	defer server.Close()
	client := &accountClient{
		httpClient: server.Client(),
		baseURL:    server.URL,
		dataDir:    t.TempDir(),
		openBrowser: func(target string) error {
			browserOpened = target
			return nil
		},
		version: "test",
	}
	client.load()
	if status := client.accountStatus(); status.SignedIn {
		t.Fatalf("new account unexpectedly signed in")
	}
	start, err := client.startLogin(context.Background())
	if err != nil {
		t.Fatalf("startLogin: %v", err)
	}
	if browserOpened != start.BrowserURL || start.Interval != 3 {
		t.Fatalf("browser/opened mismatch: %#v opened=%q", start, browserOpened)
	}
	first, err := client.pollLogin(context.Background())
	if err != nil || first.Status != "pending" || !first.Account.Waiting {
		t.Fatalf("pending poll: %#v err=%v", first, err)
	}
	second, err := client.pollLogin(context.Background())
	if err != nil {
		t.Fatalf("complete poll: %v", err)
	}
	if second.Status != "complete" || !second.Account.SignedIn || second.Account.User == nil {
		t.Fatalf("complete poll: %#v", second)
	}
	if second.Account.User.Name != "测试用户" || len(second.Account.Permissions) != 2 {
		t.Fatalf("account fields: %#v", second.Account)
	}
	if status := client.accountStatus(); !status.SignedIn || status.Waiting {
		t.Fatalf("status after login: %#v", status)
	}
	if runtime.GOOS == "windows" {
		sealed, err := os.ReadFile(client.sessionPath())
		if err != nil {
			t.Fatalf("read encrypted session: %v", err)
		}
		if strings.Contains(string(sealed), token) || strings.Contains(string(sealed), userID) {
			t.Fatal("session file contains plaintext credentials")
		}
	}
	// A new process should restore the session from disk without exposing the token.
	reloaded := &accountClient{
		httpClient:  server.Client(),
		baseURL:     server.URL,
		dataDir:     client.dataDir,
		openBrowser: client.openBrowser,
		version:     "test",
	}
	reloaded.load()
	restored := reloaded.accountStatus()
	if !restored.SignedIn || restored.User == nil || restored.User.ID != userID {
		t.Fatalf("restored session: %#v", restored)
	}
	if out := reloaded.logout(context.Background()); out.SignedIn || loggedOut != true {
		t.Fatalf("logout: %#v loggedOut=%v", out, loggedOut)
	}
	if _, err := os.Stat(reloaded.sessionPath()); !os.IsNotExist(err) {
		t.Fatalf("session file still exists after logout: %v", err)
	}
}

func TestAccountRejectsForeignBrowserURL(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/auth/start" {
			_, _ = w.Write([]byte(`{"loginId":"` + strings.Repeat("e", 32) + `","pollToken":"` + strings.Repeat("b", 43) +
				`","browserUrl":"https://attacker.example/v1/auth/browser/` + strings.Repeat("c", 43) +
				`","expiresAt":9999999999,"interval":3}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	client := &accountClient{
		httpClient: server.Client(),
		baseURL:    server.URL,
		dataDir:    t.TempDir(),
		openBrowser: func(string) error {
			t.Fatal("browser must not open for a foreign login URL")
			return nil
		},
		version: "test",
	}
	client.load()
	if _, err := client.startLogin(context.Background()); err == nil {
		t.Fatal("startLogin accepted a browser URL from a different origin")
	}
}

func TestProductionSignInLinkIsOnWebsite(t *testing.T) {
	ticket := strings.Repeat("c", 43)
	for link, want := range map[string]bool{
		"https://xcsave.fun/auth/browser/" + ticket:              true,
		"https://savecdn.uuze.cn/v3/auth/browser/" + ticket:        true,
		"https://savecdn.q2.hk/v3/auth/browser/" + ticket:      false,
		"https://savecdn.uuze.cn/auth/browser/" + ticket:           false,
		"https://savecdn.uuze.cn/v2/auth/browser/" + ticket:        false,
		"https://savecdn.uuze.cn/v3/auth/browser/" + ticket + "?x": false,
		"http://savecdn.uuze.cn/v3/auth/browser/" + ticket:         false,
		"https://legacy-site.example/auth/browser/" + ticket:     false,
		"https://legacy-api.example/v1/auth/browser/" + ticket:   false,
		"https://api.xcsave.fun/v2/auth/browser/" + ticket:       false,
		"https://savexq.xcsave.fun/auth/browser/" + ticket:       false,
		"https://xcsave.fun/v2/auth/browser/" + ticket:           false,
		"https://xcsave.fun/auth/browser/" + ticket + "?x":       false,
		"http://xcsave.fun/auth/browser/" + ticket:               false,
	} {
		if validBrowserURL(hubBaseURL, link) != want {
			t.Errorf("%s: want %v", link, want)
		}
	}
	for candidate, want := range map[string]string{
		"":                                       "https://xcsave.fun/auth/complete",
		"https://xcsave.fun/auth/complete":       "https://xcsave.fun/auth/complete",
		"https://savecdn.uuze.cn/v3/auth/complete": "https://savecdn.uuze.cn/v3/auth/complete",
		"https://savecdn.q2.hk/v3/auth/complete": "",
		"https://savecdn.uuze.cn/auth/complete":    "",
		"https://savecdn.uuze.cn/v3/auth/browser/" + ticket:            "",
		"https://evil.example/auth/complete":                         "",
		"https://xcsave.fun/auth/complete?next=https://evil.example": "",
		"javascript:alert(1)":                                        "",
	} {
		if got := validCompleteURL(hubBaseURL, candidate); got != want {
			t.Errorf("validCompleteURL(%q) = %q, want %q", candidate, got, want)
		}
	}
}

// Explicit opt-in smoke test. No real OAuth code or account is used.
func TestLiveDesktopPairing(t *testing.T) {
	if os.Getenv("XCSAVE_LIVE_PAIRING") != "1" {
		t.Skip("set XCSAVE_LIVE_PAIRING=1 for a public pairing check")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	c := newAccountClient()
	ctx := context.Background()
	c.openBrowser = func(string) error { return nil }
	start, e := c.startLogin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer c.cancelLogin(ctx)
	p, e := c.pollLogin(ctx)
	if e != nil || p.Status != "pending" {
		t.Fatal("initial poll failed", e)
	}
	browser := *c.httpClient
	browser.Jar, _ = cookiejar.New(nil)
	visit := func(method, address string, form url.Values, want int) *http.Response {
		t.Helper()
		req, e := http.NewRequest(method, address, strings.NewReader(form.Encode()))
		if e != nil {
			t.Fatal("invalid URL")
		}
		if method == "POST" {
			req.Header.Set("Origin", hubBaseURL)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		resp, e := browser.Do(req)
		if e != nil {
			t.Fatal("browser request failed")
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatal(fmt.Sprintf("%s returned %d instead of %d", method, resp.StatusCode, want))
		}
		return resp
	}
	// The provider still has the original callback registered. The new
	// sign-in page and the existing callback both hand off to the v2 API.
	const site = modulehub.WebsiteOrigin
	handoff, e := visit("GET", start.BrowserURL, nil, 303).Location()
	if e != nil || !strings.HasPrefix(start.BrowserURL, site+"/auth/browser/") || handoff.String() != hubBaseURL+"/v2"+strings.TrimPrefix(start.BrowserURL, site) {
		t.Fatal("sign-in link was not handed to the API")
	}
	redirect := visit("GET", handoff.String(), nil, 303)
	u, e := redirect.Location()
	if e != nil {
		t.Fatal("bad OAuth redirect")
	}
	callback := u.Query().Get("redirect_uri")
	if u.Scheme != "https" || u.Host != "account.uuze.cn" || u.Path != "/oauth/authorize" || u.Query().Get("scope") != "user_id user_email" || !strings.HasPrefix(callback, "https://") || !strings.HasSuffix(callback, "/oauth/callback") || u.Query().Get("client_secret") != "" {
		t.Fatal("bad OAuth redirect")
	}
	denied, e := visit("GET", callback+"?error=access_denied&state="+url.QueryEscape(u.Query().Get("state")), nil, 303).Location()
	if e != nil || !strings.HasPrefix(denied.String(), hubBaseURL+"/v2/oauth/callback?") {
		t.Fatal("callback was not handed to the API")
	}
	visit("GET", denied.String(), nil, 403)
	p, e = c.pollLogin(ctx)
	if e != nil || p.Status != "error" || p.Account.SignedIn || !strings.Contains(p.Message, "授权") {
		t.Fatal("denial did not reach desktop", e, p.Status)
	}
}
