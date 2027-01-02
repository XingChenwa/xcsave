package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"xcsave/modulehub"
)

func TestLiveAccountAndCatalogWebsiteFallback(t *testing.T) {
	if os.Getenv("XCSAVE_VERIFY_SERVICE_FALLBACK") != "1" {
		t.Skip("opt-in official website check")
	}
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	starts := 0
	deleted := false
	http.DefaultTransport = hubTransportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.xcsave.fun" {
			return nil, &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}
		}
		if strings.HasSuffix(r.URL.Path, "/auth/start") {
			starts++
		}
		response, err := previous.RoundTrip(r)
		if r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/auth/poll/") && err == nil {
			deleted = response.StatusCode == 204 || response.StatusCode == 200
		}
		return response, err
	})
	client := newAccountClient()
	client.openBrowser = func(string) error { return errors.New("browser unavailable in test") }
	defer client.cancelLogin(context.Background())
	info, err := client.startLogin(context.Background())
	if err != nil || !strings.HasPrefix(info.BrowserURL, modulehub.WebsiteOrigin+"/auth/browser/") || info.BrowserOpened || !client.accountStatus().Waiting {
		t.Fatal("manual website login could not start", err)
	}
	pending, err := client.pollLogin(context.Background())
	if err != nil || pending.Status != "pending" {
		t.Fatal("website polling failed", err)
	}
	again, err := client.startLogin(context.Background())
	if err != nil || again.LoginID != info.LoginID || starts != 1 {
		t.Fatal("pending login repeated the start request")
	}
	var catalog struct {
		Modules []modulehub.Module `json:"modules"`
	}
	if err := storeJSON(context.Background(), modulehub.ServiceOrigin, "/modules?os=windows&arch=amd64&runtime=native", &catalog); err != nil {
		t.Fatal("catalog failed", err)
	}
	if len(catalog.Modules) == 0 {
		t.Fatal("expected published module catalog")
	}
	status := client.cancelLogin(context.Background())
	if status.Waiting || !deleted {
		t.Fatal("synthetic ticket cleanup failed")
	}
	t.Log("API hostname blocked: native account start/poll/manual link/cache/cancel and module catalogue passed through website; no user credentials used")
}
