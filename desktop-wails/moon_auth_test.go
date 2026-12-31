package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMoonRememberedDeadlineAndSessionOnly(t *testing.T) {
	for _, remember := range []bool{true, false} {
		t.Run(fmt.Sprint(remember), func(t *testing.T) {
			renews := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/device/start":
					var in struct{ Remember bool }
					if json.NewDecoder(r.Body).Decode(&in) != nil || in.Remember != remember {
						t.Error("remember choice not sent")
					}
					fmt.Fprint(w, `{"user_code":"ABCDE-12345","device_code":"private-device-code","expires_in":600,"interval":3}`)
				case "/device/token":
					ttl := 3600
					if remember {
						ttl = 604800
					}
					fmt.Fprintf(w, `{"state":"approved","token":"test-remembered-token","expires_in":%d}`, ttl)
				case "/me":
					fmt.Fprint(w, `{"user":"demo"}`)
				case "/renew":
					renews++
					fmt.Fprint(w, `{"token":"rotated-session-token","expires_in":3600}`)
				default:
					t.Error("unexpected request", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer api.Close()
			m := newMoonService(t.TempDir())
			m.base = api.URL
			if _, err := m.start(context.Background(), &garlicClient{openBrowser: func(string) error { return nil }}, remember); err != nil {
				t.Fatal(err)
			}
			m.next = 0
			if _, err := m.poll(context.Background()); err != nil {
				t.Fatal(err)
			}
			deadline := m.account.ExpiresAt
			if remember {
				if deadline-time.Now().Unix() < 604790 {
					t.Fatal("seven-day deadline shortened")
				}
				restored := newMoonService(m.dir)
				restored.base = api.URL
				if !restored.status().SignedIn || restored.account.ExpiresAt != deadline {
					t.Fatal("grant was not restored with its fixed deadline")
				}
				if _, err := restored.token(context.Background()); err != nil || renews != 0 {
					t.Fatal("remembered grant was rotated early", err)
				}
				restored.account.ExpiresAt = time.Now().Unix() - 1
				if _, err := restored.token(context.Background()); err == nil || !strings.Contains(err.Error(), "重新连接") {
					t.Fatal("expired grant accepted", err)
				}
				if _, err := os.Stat(m.file()); !os.IsNotExist(err) {
					t.Fatal("expired grant remained on disk")
				}
			} else {
				if _, err := os.Stat(m.file()); !os.IsNotExist(err) {
					t.Fatal("session-only grant persisted")
				}
				m.account.RenewAt = time.Now().Unix() - 1
				if _, err := m.token(context.Background()); err != nil || renews != 1 {
					t.Fatal("short grant did not renew", err)
				}
				if newMoonService(m.dir).status().SignedIn {
					t.Fatal("session-only login survived restart")
				}
			}
		})
	}
}

func TestMoonExpired400ClearsAuthorizationWithoutClearingBusinessErrors(t *testing.T) {
	for _, code := range []string{"expired", "authorize_device", "no_quota"} {
		t.Run(code, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400); fmt.Fprintf(w, `{"error":%q}`, code) }))
			defer api.Close()
			m := newMoonService(t.TempDir())
			m.base = api.URL
			m.account = moonAccount{Token: "test-expired-token", Remember: true, RenewAt: time.Now().Add(time.Hour).Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix()}
			if code == "expired" {
				m.account.RenewAt = time.Now().Unix() - 1
				if _, err := m.token(context.Background()); err == nil || !strings.Contains(err.Error(), "重新连接") {
					t.Fatal(err)
				}
				if m.status().SignedIn {
					t.Fatal("expired HTTP 400 retained token")
				}
			} else if code == "authorize_device" {
				_, _, _, err := m.call(context.Background(), "POST", "/slot/api/v1/dt/handshake", nil, "")
				if err == nil || !strings.Contains(err.Error(), "重新连接") || m.status().SignedIn {
					t.Fatal("DT auth failure was not explained", err)
				}
			} else {
				status, _, _, err := m.call(context.Background(), "GET", "/slot/check", nil, "")
				if err != nil || status != 400 || !m.status().SignedIn {
					t.Fatal("business error removed authorization", err)
				}
			}
		})
	}
}

func TestMoonPollUsesTokenUsernameAndKeepsGrantIfProfileFails(t *testing.T) {
	for _, test := range []struct {
		name, tokenBody, meBody string
		meStatus                int
		want                    string
	}{
		{name: "token-username", tokenBody: `{"state":"approved","token":"test-remembered-token","username":"from-token","expires_in":3600}`, want: "from-token"},
		{name: "profile-login", tokenBody: `{"state":"approved","token":"test-remembered-token","expires_in":3600}`, meBody: `{"user":{"login":"from-login"}}`, meStatus: 200, want: "from-login"},
		{name: "profile-outage", tokenBody: `{"state":"approved","token":"test-remembered-token","expires_in":3600}`, meStatus: 503, want: "SaveNexus(CN) 用户"},
	} {
		t.Run(test.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/device/start":
					fmt.Fprint(w, `{"user_code":"ABCDE-12345","device_code":"private-device-code","expires_in":600,"interval":3}`)
				case "/device/token":
					fmt.Fprint(w, test.tokenBody)
				case "/me":
					if test.name == "token-username" {
						t.Error("profile lookup should be skipped")
					}
					if test.meStatus != 0 && test.meStatus != 200 {
						w.WriteHeader(test.meStatus)
						return
					}
					fmt.Fprint(w, test.meBody)
				default:
					t.Error("unexpected request", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer api.Close()
			m := newMoonService(t.TempDir())
			m.base = api.URL
			if _, err := m.start(context.Background(), &garlicClient{openBrowser: func(string) error { return nil }}, false); err != nil {
				t.Fatal(err)
			}
			m.next = 0
			auth, err := m.poll(context.Background())
			if err != nil || auth.Status != "authorized" || auth.Account.Username != test.want {
				t.Fatal(auth, err)
			}
		})
	}
}

func TestMoonZeroRenewAtDoesNotRenew(t *testing.T) {
	renews := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/renew" {
			renews++
		}
		fmt.Fprint(w, `{"token":"rotated-session-token","expires_in":3600}`)
	}))
	defer api.Close()
	m := newMoonService(t.TempDir())
	m.base = api.URL
	m.account = moonAccount{Token: "test-session-token", RenewAt: 0, ExpiresAt: time.Now().Add(time.Hour).Unix()}
	token, err := m.token(context.Background())
	if err != nil || token != "test-session-token" || renews != 0 {
		t.Fatal(token, err, renews)
	}
}
