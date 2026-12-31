package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func themeStoreTestClient(t *testing.T, handler http.HandlerFunc) *Desktop {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	d := &Desktop{storeOverride: server.URL, account: &accountClient{}}
	d.account.baseURL = server.URL
	d.account.token = strings.Repeat("a", 43)
	return d
}

func themeStoreDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func TestThemeStoreCatalogCoverAndPackages(t *testing.T) {
	const source = "{\"schema\":1,\"id\":\"author.sky\",\"name\":\"星空\"}"
	png, err := base64.StdEncoding.DecodeString(themeTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	zipped, err := base64.StdEncoding.DecodeString(themeTestZIP(t,
		themeTestEntry{"theme.json", source}, themeTestEntry{"images/sky.png", string(png)},
	))
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("\uFEFF" + source)
	catalog := fmt.Sprintf("{\"themes\":[{\"key\":\"Sky-1_a\",\"sha256\":\"%s\",\"size\":%d,\"format\":\"zip\"}]}",
		themeStoreDigest(zipped), len(zipped))
	replies := map[string][]byte{
		"/v1/themes":                  []byte(catalog),
		"/v1/themes/Sky-1_a/cover":    png,
		"/v1/themes/Sky-1_a/download": zipped,
		"/v1/themes/basic/download":   plain,
	}
	host := themeStoreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		payload, ok := replies[r.RequestURI]
		if !ok || r.Method != http.MethodGet {
			t.Errorf("unexpected theme request %s %s", r.Method, r.RequestURI)
			http.NotFound(w, r)
			return
		}
		w.Write(payload)
	})
	if got, err := host.ThemeStoreCatalog(); err != nil || got != catalog {
		t.Fatalf("catalog = %q, %v", got, err)
	}
	cover := "data:image/png;base64," + themeTestPNG
	if got, err := host.ThemeStoreCover("Sky-1_a"); err != nil || got != cover {
		t.Fatalf("cover = %q, %v", got, err)
	}
	for _, tc := range []struct {
		key, format string
		data        []byte
		assets      map[string]string
	}{
		{"basic", "json", plain, map[string]string{}},
		{"Sky-1_a", "zip", zipped, map[string]string{"images/sky.png": cover}},
	} {
		t.Run(tc.format, func(t *testing.T) {
			got, err := host.ThemeStorePackage(tc.key, strings.ToUpper(themeStoreDigest(tc.data)), len(tc.data), tc.format)
			if err != nil {
				t.Fatal(err)
			}
			var pkg themeArchive
			if err := json.Unmarshal([]byte(got), &pkg); err != nil {
				t.Fatal(err)
			}
			if pkg.Source != source || pkg.Assets == nil || !maps.Equal(pkg.Assets, tc.assets) {
				t.Fatalf("unexpected theme contents: %+v", pkg)
			}
		})
	}
}

func TestThemeStoreIntegrity(t *testing.T) {
	data := []byte("{\"schema\":1}")
	host := themeStoreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/themes":
			w.Write([]byte("{"))
		case "/v1/themes/bad/cover":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("<html>not an image</html>"))
		case "/v1/themes/stream/download":
			w.(http.Flusher).Flush() // No Content-Length. The body must still be bounded.
			w.Write(data)
		case "/v1/themes/normal/download":
			w.Write(data)
		default:
			http.NotFound(w, r)
		}
	})
	if _, err := host.ThemeStoreCatalog(); !errors.Is(err, errThemeIntegrity) {
		t.Fatalf("malformed catalog: %v", err)
	}
	if _, err := host.ThemeStoreCover("bad"); !errors.Is(err, errThemeImage) {
		t.Fatalf("non-image: %v", err)
	}
	digest := themeStoreDigest(data)
	for _, tc := range []struct {
		name, key, digest, format string
		size                      int
		want                      error
	}{
		{"digest", "normal", strings.Repeat("0", 64), "json", len(data), errThemeIntegrity},
		{"short", "normal", digest, "json", len(data) + 1, errThemeIntegrity},
		{"large", "normal", digest, "json", len(data) - 1, errThemeIntegrity},
		{"chunked", "stream", digest, "json", len(data) - 1, errThemeIntegrity},
		{"bad zip", "normal", digest, "zip", len(data), errThemeArchive},
		{"missing", "missing", digest, "json", len(data), errThemeNetwork},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := host.ThemeStorePackage(tc.key, tc.digest, tc.size, tc.format)
			if !errors.Is(err, tc.want) || got != "" {
				t.Fatalf("got %q, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestThemeStoreRejectsInvalidInputBeforeNetwork(t *testing.T) {
	host := themeStoreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid theme request reached server: %s", r.RequestURI)
		http.NotFound(w, r)
	})
	digest := themeStoreDigest([]byte("{}"))
	for _, key := range []string{"", "../other", "a/b", "x?draft=1", "https://example.invalid", "a%2fb", strings.Repeat("x", 129)} {
		if _, err := host.ThemeStoreCover(key); !errors.Is(err, errThemeIntegrity) {
			t.Errorf("cover key %q: %v", key, err)
		}
		if _, err := host.ThemeStorePackage(key, digest, 2, "json"); !errors.Is(err, errThemeIntegrity) {
			t.Errorf("package key %q: %v", key, err)
		}
	}
	for _, tc := range []struct {
		digest, format string
		size           int
	}{
		{"short", "json", 2}, {strings.Repeat("z", 64), "json", 2},
		{digest, "json", 0}, {digest, "zip", -1}, {digest, "other", 2},
		{digest, "json", themeManifestLimit + 1}, {digest, "zip", themeArchiveLimit + 1},
	} {
		if _, err := host.ThemeStorePackage("name", tc.digest, tc.size, tc.format); !errors.Is(err, errThemeIntegrity) {
			t.Errorf("invalid package metadata %+v: %v", tc, err)
		}
	}
}

func TestThemeStoreRejectsRedirects(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		w.Write([]byte("{}"))
	}))
	defer target.Close()
	host := themeStoreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	if _, err := host.ThemeStoreCatalog(); !errors.Is(err, errThemeNetwork) {
		t.Errorf("catalog redirect: %v", err)
	}
	if _, err := host.ThemeStoreCover("item"); !errors.Is(err, errThemeNetwork) {
		t.Errorf("cover redirect: %v", err)
	}
	if _, err := host.ThemeStorePackage("item", themeStoreDigest([]byte("{}")), 2, "json"); !errors.Is(err, errThemeNetwork) {
		t.Errorf("package redirect: %v", err)
	}
	if n := redirected.Load(); n != 0 {
		t.Fatalf("followed %d redirects", n)
	}
}

func TestThemePackageUsesAccountOnlyAtItsOrigin(t *testing.T) {
	calls := 0
	host := themeStoreTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") == "" {
			t.Error("missing account")
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	token := host.account.token
	host.account.token = ""
	if _, err := host.ThemeStorePackage("sky", strings.Repeat("a", 64), 10, "json"); err == nil || !strings.Contains(err.Error(), "登录") {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("guest downloaded theme")
	}
	host.account.token = token
	host.account.baseURL = "https://other.invalid"
	if _, err := host.ThemeStorePackage("sky", strings.Repeat("a", 64), 10, "json"); err == nil {
		t.Fatal("credential origin mismatch accepted")
	}
	if calls != 0 {
		t.Fatal("account token sent to wrong origin")
	}
	host.account.baseURL = host.storeOverride
	if _, err := host.ThemeStorePackage("sky", strings.Repeat("a", 64), 10, "json"); err == nil || host.accountAuthorization() != "" {
		t.Fatal("expired theme session remained valid", err)
	}
}
