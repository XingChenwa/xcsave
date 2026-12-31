package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestGarlicSavesDeviceAuthorization(t *testing.T) {
	workerKey := strings.Repeat("k", 32)
	installationID := "install-123"
	polls := 0
	var browserOpened string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/device/code":
			var payload struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Name != "xcsaveps5" {
				http.Error(w, `{"message":"bad client name"}`, http.StatusBadRequest)
				return
			}
			if !strings.HasPrefix(r.Header.Get("User-Agent"), "xcsaveps5/") {
				http.Error(w, `{"message":"missing user agent"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"device_code":"device-code-1","user_code":"ABCD-EFGH","expires_in":600,"interval":3,"verification_uri":"https://garlicsaves.com/device?code=ABCD-EFGH"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/device/token":
			var payload struct {
				DeviceCode string `json:"device_code"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.DeviceCode != "device-code-1" {
				http.Error(w, `{"error":"invalid device code"}`, http.StatusBadRequest)
				return
			}
			polls++
			if polls == 1 {
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"status":"authorization_pending"}`))
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"authorized","worker_key":"` + workerKey +
				`","installation_id":"` + installationID + `","username":"Tester\u0001"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &garlicClient{
		httpClient: server.Client(),
		baseURL:    server.URL,
		dataDir:    t.TempDir(),
		openBrowser: func(target string) error {
			browserOpened = target
			return nil
		},
		version: "test",
	}
	start, err := client.startAuth(context.Background())
	if err != nil {
		t.Fatalf("startAuth: %v", err)
	}
	if browserOpened != start.VerificationURL || start.UserCode != "ABCD-EFGH" || start.Interval != 3 {
		t.Fatalf("unexpected auth start: %#v opened=%q", start, browserOpened)
	}
	first, err := client.pollAuth(context.Background())
	if err != nil || first.Status != "pending" || !first.Account.Waiting {
		t.Fatalf("pending poll: %#v err=%v", first, err)
	}
	second, err := client.pollAuth(context.Background())
	if err != nil {
		t.Fatalf("authorized poll: %v", err)
	}
	if second.Status != "authorized" || !second.Account.SignedIn || second.Account.Waiting {
		t.Fatalf("authorized poll: %#v", second)
	}
	if second.Account.Username != "Tester" {
		t.Fatalf("username = %q", second.Account.Username)
	}
	if key, installation, ok := client.credentials(); !ok || key != workerKey || installation != installationID {
		t.Fatalf("credentials = %q / %q / %v", key, installation, ok)
	}
	if runtime.GOOS == "windows" {
		sealed, err := os.ReadFile(client.credentialsPath())
		if err != nil {
			t.Fatalf("read encrypted credentials: %v", err)
		}
		if strings.Contains(string(sealed), workerKey) {
			t.Fatal("worker key persisted in plaintext")
		}
	}
	reloaded := &garlicClient{
		httpClient: server.Client(),
		baseURL:    server.URL,
		dataDir:    client.dataDir,
		version:    "test",
	}
	reloaded.load()
	if status := reloaded.status(); !status.SignedIn || status.Username != "Tester" {
		t.Fatalf("reloaded status: %#v", status)
	}
	if out := reloaded.logout(); out.SignedIn {
		t.Fatalf("logout status: %#v", out)
	}
	if _, err := os.Stat(reloaded.credentialsPath()); !os.IsNotExist(err) {
		t.Fatalf("credentials file still exists: %v", err)
	}
}

func TestGarlicSavesDeriveKeysJob(t *testing.T) {
	workerKey := strings.Repeat("w", 32)
	installationID := "install-xyz"
	jobPolls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Worker-Key") != workerKey || r.Header.Get("X-Installation-Id") != installationID {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/jobs":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, `{"message":"bad multipart"}`, http.StatusBadRequest)
				return
			}
			if r.FormValue("operation") != "ppr_derive" || r.FormValue("platform") != "ps5" ||
				r.FormValue("client_value") != strings.Repeat("11", 16) ||
				r.FormValue("server_value") != strings.Repeat("22", 16) {
				http.Error(w, `{"message":"bad fields"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"job_id":"job-1","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/job-1":
			jobPolls++
			if jobPolls == 1 {
				_, _ = w.Write([]byte(`{"status":"queued","queue_position":1}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"done"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/job-1/result":
			_, _ = w.Write([]byte(`{"key1":"` + strings.Repeat("aa", 16) + `","key2":"` + strings.Repeat("bb", 16) +
				`","nonce1":"` + strings.Repeat("cc", 4) + `","nonce2":"` + strings.Repeat("dd", 4) + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &garlicClient{
		httpClient:     server.Client(),
		baseURL:        server.URL,
		dataDir:        t.TempDir(),
		version:        "test",
		workerKey:      workerKey,
		installationID: installationID,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	keys, err := client.deriveKeys(ctx, []byte(strings.Repeat("\x11", 16)), []byte(strings.Repeat("\x22", 16)))
	if err != nil {
		t.Fatalf("deriveKeys: %v", err)
	}
	if got, want := hex.EncodeToString(keys), strings.Repeat("aa", 16)+strings.Repeat("bb", 16)+strings.Repeat("cc", 4)+strings.Repeat("dd", 4); got != want {
		t.Fatalf("keys = %s, want %s", got, want)
	}
}
