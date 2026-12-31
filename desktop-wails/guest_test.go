package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuestCanBrowseButNotTransfer(t *testing.T) {
	f := newStoreFixture(t)
	d := f.desktop
	d.account.token = ""
	if rows, e := d.AvailableModules(); e != nil || len(rows) != 1 {
		t.Fatalf("guest catalog %v %v", rows, e)
	}
	if _, e := d.StartModuleInstall(f.manifest.ID, f.manifest.Version); e == nil || !strings.Contains(e.Error(), "登录") {
		t.Fatal("module download should require login", e)
	}
	if _, e := d.StartPS5Download("owner", decryptAll, ""); e == nil || !strings.Contains(e.Error(), "登录") {
		t.Fatal("PS5 download should require login", e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/v1/saves" || r.Method != "GET" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected guest request %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte("[]"))
	}))
	defer server.Close()
	d.account.baseURL = server.URL
	if _, e := d.SharedSaves(false); e != nil {
		t.Fatal(e)
	}
	if _, e := d.SharedSaves(true); e == nil {
		t.Fatal("personal saves accessible")
	}
	if _, e := d.DownloadSharedSave(strings.Repeat("a", 48), ""); e == nil || !strings.Contains(e.Error(), "登录") {
		t.Fatal(e)
	}
	if e := d.saveRequest(http.MethodPost, "", "", nil, nil); e == nil {
		t.Fatal("anonymous submission")
	}
	if _, e := d.Messages(); e == nil {
		t.Fatal("anonymous inbox")
	}
}

func TestModuleDownloadUsesDesktopSessionOnly(t *testing.T) {
	f := newStoreFixture(t)
	d := f.desktop
	token := d.account.token
	d.account.baseURL = "https://other.invalid"
	if _, err := d.StartModuleInstall(f.manifest.ID, f.manifest.Version); err == nil {
		t.Fatal("token origin mismatch")
	}
	d.account.baseURL = d.storeOverride
	f.servePackage = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing desktop session")
		}
		http.Error(w, "expired", 401)
	}
	if _, e := d.StartModuleInstall(f.manifest.ID, f.manifest.Version); e != nil {
		t.Fatal(e)
	}
	if result := waitTransferFinished(t, d); result.State != "failed" || d.accountAuthorization() != "" || !strings.Contains(result.Error, "登录") {
		t.Fatalf("session not expired: %+v", result)
	}
	d.account.token = strings.Repeat("b", 43)
	d.expireAuthorization("Bearer " + token)
	if d.accountAuthorization() == "" {
		t.Fatal("old response revoked new session")
	}
}
