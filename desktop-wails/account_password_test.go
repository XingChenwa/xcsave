package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAccountPasswordNativeLoginAndReset(t *testing.T) {
	const supplied = "native test account passphrase"
	token := strings.Repeat("t", 43)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]any
		_ = json.NewDecoder(r.Body).Decode(&q)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/auth/password/login":
			if q["password"] != supplied {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":"bad credentials"}`))
				return
			}
			if q["email"] != "native@example.test" {
				t.Error("email lost")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "user": AccountUser{ID: "10000008", Name: "直接登录", Email: "native@example.test"}, "permissions": []string{}})
		case "/v1/auth/password/reset":
			if q["code"] != "123456" || q["password"] != supplied {
				t.Error("reset proof or password lost")
			}
			_, _ = w.Write([]byte(`{"updated":true}`))
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := &accountClient{httpClient: server.Client(), baseURL: server.URL, dataDir: t.TempDir(), version: "test", openBrowser: func(string) error { t.Fatal("password auth opened OAuth browser"); return nil }}
	c.load()
	d := &Desktop{account: c}
	if _, err := d.AccountPasswordLogin("native@example.test", "incorrect"); err == nil || !strings.Contains(err.Error(), "密码不正确") {
		t.Fatal("wrong password not explained", err)
	}
	if err := d.AccountPasswordReset(strings.Repeat("c", 43), "123456", supplied); err != nil {
		t.Fatal(err)
	}
	status, err := d.AccountPasswordLogin("native@example.test", supplied)
	if err != nil || !status.SignedIn {
		t.Fatal(status, err)
	}
	raw, _ := json.Marshal(status)
	if strings.Contains(string(raw), token) || strings.Contains(string(raw), supplied) {
		t.Fatal("secret exposed to frontend status")
	}
	for _, name := range []string{c.sessionPath()} {
		bytes, _ := os.ReadFile(name)
		if strings.Contains(string(bytes), supplied) {
			t.Fatal("password persisted")
		}
	}
}
