package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAccountLoginPreservesManualLinkWhenBrowserUnavailable(t *testing.T) {
	for _, mode := range []string{"failure", "panic", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			var starts, deletes, opens atomic.Int32
			pollToken := strings.Repeat("p", 43)
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost && r.URL.Path == "/v1/auth/start" {
					starts.Add(1)
					json.NewEncoder(w).Encode(map[string]any{"loginId": strings.Repeat("e", 32), "pollToken": pollToken, "browserUrl": server.URL + "/v1/auth/browser/" + strings.Repeat("c", 43), "expiresAt": time.Now().Add(5 * time.Minute).Unix(), "interval": 3})
					return
				}
				if r.Method == http.MethodDelete {
					deletes.Add(1)
					w.Write([]byte(`{"ok":true}`))
					return
				}
				http.NotFound(w, r)
			}))
			defer server.Close()
			release := make(chan struct{})
			defer close(release)
			client := &accountClient{httpClient: server.Client(), baseURL: server.URL, dataDir: t.TempDir(), version: "test", openBrowser: func(string) error {
				opens.Add(1)
				switch mode {
				case "panic":
					panic("private browser detail")
				case "timeout":
					<-release
					return nil
				default:
					return errors.New("browser unavailable")
				}
			}}
			client.load()
			defer client.cancelLogin(context.Background())
			started := time.Now()
			info, err := client.startLogin(context.Background())
			if err != nil || info.BrowserURL == "" || info.BrowserOpened {
				t.Fatal("manual login unavailable", err)
			}
			if time.Since(started) > 3*time.Second {
				t.Fatal("browser handler blocked login link")
			}
			if !client.accountStatus().Waiting || client.pending == nil || client.pending.receiver == nil {
				t.Fatal("pending login receiver discarded")
			}
			again, err := client.startLogin(context.Background())
			if err != nil || again.BrowserURL != info.BrowserURL || starts.Load() != 1 || opens.Load() != 1 || deletes.Load() != 0 {
				t.Fatal("cached login did not recover without a new ticket", err, starts.Load(), opens.Load(), deletes.Load())
			}
			public, _ := json.Marshal(info)
			if strings.Contains(string(public), pollToken) || strings.Contains(string(public), "private browser detail") {
				t.Fatal("private login material exposed")
			}
		})
	}
}
