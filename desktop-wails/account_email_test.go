package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAccountEmailNativeSessionBoundary(t *testing.T) {
	token, challenge := strings.Repeat("t", 43), strings.Repeat("c", 43)
	confirmed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/auth/email/code":
			var q map[string]string
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q["email"] != "player@example.test" || q["purpose"] != "register" {
				t.Error("wrong email request")
			}
			fmt.Fprintf(w, `{"challengeId":%q,"expiresAt":%d,"retryAfter":60}`, challenge, time.Now().Unix()+600)
		case "/v1/auth/email/verify":
			var q struct {
				ChallengeID, Code, Purpose, Name string
				AcceptedTerms                    bool
			}
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q.ChallengeID != challenge || q.Code != "123456" || q.Purpose != "register" || !q.AcceptedTerms {
				t.Error("registration lost verification or consent")
			}
			fmt.Fprintf(w, `{"token":%q,"user":{"id":"10000001","name":"移动玩家","email":"player@example.test"},"permissions":[]}`, token)
		case "/v1/auth/account":
			if r.Method != "DELETE" || r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("deletion not authenticated")
			}
			fmt.Fprintf(w, `{"deleted":%t}`, confirmed)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &accountClient{httpClient: server.Client(), baseURL: server.URL, dataDir: t.TempDir(), version: "test", openBrowser: func(string) error { t.Fatal("email login opened browser"); return nil }}
	client.load()
	d := &Desktop{account: client}
	proof, err := d.AccountEmailCode("player@example.test", "register")
	if err != nil || proof.ChallengeID != challenge {
		t.Fatal(proof, err)
	}
	status, err := d.AccountEmailVerify(challenge, "123456", "register", "移动玩家", true)
	if err != nil || !status.SignedIn {
		t.Fatal(status, err)
	}
	public, _ := json.Marshal(status)
	if strings.Contains(string(public), token) {
		t.Fatal("bearer token crossed UI boundary")
	}
	restored := &accountClient{httpClient: server.Client(), baseURL: server.URL, dataDir: client.dataDir}
	restored.load()
	if !restored.accountStatus().SignedIn {
		t.Fatal("email session not restored from secure storage")
	}
	if _, err := d.AccountDelete(challenge, "123456"); err == nil || !client.accountStatus().SignedIn {
		t.Fatal("unconfirmed deletion cleared local account")
	}
	confirmed = true
	status, err = d.AccountDelete(challenge, "123456")
	if err != nil || status.SignedIn {
		t.Fatal(status, err)
	}
	if _, err := os.Stat(client.sessionPath()); !os.IsNotExist(err) {
		t.Fatal("deleted account session persisted")
	}
}
