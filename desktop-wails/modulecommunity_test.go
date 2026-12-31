package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"xcsave/modulehub"
)

func TestModuleCommunityGuestAndAccountActions(t *testing.T) {
	var received []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = append(received, r.Method+" "+r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/community") {
			if r.URL.Query().Get("cursor") != "" && r.URL.Query().Get("cursor") != "123."+strings.Repeat("a", 48) {
				t.Error("cursor was not preserved")
			}
			_ = json.NewEncoder(w).Encode(modulehub.ModuleCommunity{SignedIn: r.Header.Get("Authorization") == "Bearer test-token", Rating: modulehub.ModuleRating{Average: 4.5, Count: 2}, Reviews: []modulehub.ModuleReview{}, Publisher: &modulehub.CommunityProfile{ID: "10000009", Name: "作者", Followers: 7}})
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing session on mutation")
		}
		if strings.HasSuffix(r.URL.Path, "/review") {
			var body struct {
				Rating        int
				Body, Version string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Rating != 4 || body.Body != "使用体验" || body.Version != "1.2.0" {
				t.Error("review payload changed", err, body)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	d := &Desktop{storeOverride: server.URL}
	guest, err := d.ModuleCommunity("demo-editor", "")
	if err != nil || guest.SignedIn || guest.Rating.Count != 2 || guest.Publisher.Followers != 7 {
		t.Fatal(guest, err)
	}
	if err = d.SaveModuleReview("demo-editor", "1.2.0", 4, "使用体验"); err == nil {
		t.Fatal("guest mutation was accepted")
	}
	if err = d.DeleteModuleReview("demo-editor"); err == nil {
		t.Fatal("guest delete was accepted")
	}
	c := newAccountClient()
	c.baseURL = server.URL
	c.token = "test-token"
	d.account = c
	member, err := d.ModuleCommunity("demo-editor", "123."+strings.Repeat("a", 48))
	if err != nil || !member.SignedIn {
		t.Fatal(member, err)
	}
	if err = d.SaveModuleReview("demo-editor", "1.2.0", 4, "使用体验"); err != nil {
		t.Fatal(err)
	}
	if err = d.DeleteModuleReview("demo-editor"); err != nil {
		t.Fatal(err)
	}
	count := len(received)
	for _, id := range []string{"../secret", "x?bad", "\x00bad"} {
		if _, err = d.ModuleCommunity(id, ""); err == nil {
			t.Fatal("invalid module ID accepted")
		}
	}
	if err = d.SaveModuleReview("demo-editor", "1.2.0", 0, ""); err == nil {
		t.Fatal("invalid rating accepted")
	}
	if err = d.SaveModuleReview("demo-editor", "bad", 4, ""); err == nil {
		t.Fatal("invalid version accepted")
	}
	if count != len(received) {
		t.Fatal("invalid inputs reached the network")
	}
}
