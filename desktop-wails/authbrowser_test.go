package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthBrowserFailureAndTimeoutAreRecoverable(t *testing.T) {
	if tryAuthBrowser(func(string) error { panic("private authorization link") }, "https://example.invalid/") {
		t.Fatal("browser panic reported success")
	}
	if tryAuthBrowser(func(string) error { return errors.New("OS handler rejected request") }, "https://example.invalid/") {
		t.Fatal("failed browser reported success")
	}
	release := make(chan struct{})
	started := time.Now()
	if tryAuthBrowser(func(string) error { <-release; return nil }, "https://example.invalid/") {
		t.Fatal("blocked browser reported success")
	}
	close(release)
	if time.Since(started) > 2*time.Second {
		t.Fatal("browser blocked auth response")
	}
	if !tryAuthBrowser(func(string) error { return nil }, "https://example.invalid/") {
		t.Fatal("successful browser rejected")
	}
}
func TestPendingAuthInfoNeverExposesDeviceSecret(t *testing.T) {
	p := &garlicPending{DeviceCode: "private-device-secret", UserCode: "ABCD-EFGH", VerificationURL: "https://example.invalid/device", Interval: 3, ExpiresAt: 42}
	info := pendingAuthInfo(p)
	if info.UserCode != p.UserCode || info.VerificationURL != p.VerificationURL || info.ExpiresAt != 42 {
		t.Fatal(info)
	}
}

func TestAuthStartRejectsBusyProviderWithoutBlocking(t *testing.T) {
	c := &garlicClient{}
	c.providerMu.Lock()
	defer c.providerMu.Unlock()
	started := time.Now()
	if _, err := (&Desktop{garlic: c}).GarlicAuthStart(true); err == nil {
		t.Fatal("busy provider accepted")
	}
	if time.Since(started) > time.Second {
		t.Fatal("busy provider blocked UI")
	}
}

func TestServiceAuthorizationRetainsManualLinkAfterBrowserFailure(t *testing.T) {
	for _, moon := range []bool{false, true} {
		t.Run(map[bool]string{false: "garlic", true: "moon"}[moon], func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				if moon {
					w.Write([]byte(`{"user_code":"ABCDE-12345","device_code":"private-test-device-code-value-123456","expires_in":600,"interval":3}`))
				} else {
					w.Write([]byte(`{"user_code":"ABCD-EFGH","device_code":"private-test-device-code","verification_uri":"https://example.invalid/device","expires_in":600,"interval":3}`))
				}
			}))
			defer server.Close()
			c := &garlicClient{baseURL: server.URL, httpClient: server.Client(), moon: &moonService{base: server.URL, http: server.Client()}, openBrowser: func(string) error { return errors.New("OS handler failed") }}
			c.moonEnabled.Store(moon)
			d := &Desktop{garlic: c}
			info, err := d.GarlicAuthStart(false)
			if err != nil || info.VerificationURL == "" || info.UserCode == "" || info.BrowserOpened {
				t.Fatal("manual authorization unavailable", info, err)
			}
			if !c.status().Waiting {
				t.Fatal("browser error discarded pending authorization")
			}
			again, err := d.GarlicAuthStart(false)
			if err != nil || calls != 1 || again.UserCode != info.UserCode {
				t.Fatal("pending authorization was not recoverable", again, err, calls)
			}
			encoded, _ := json.Marshal(info)
			if bytes.Contains(encoded, []byte("private-test-device-code")) {
				t.Fatal("device secret reached UI")
			}
		})
	}
}
