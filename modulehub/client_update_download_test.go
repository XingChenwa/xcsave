package modulehub

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type updateProbeTransport func(*http.Request) (*http.Response, error)

func (f updateProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestUpdateRoutesRankTransferSpeedAndRetainFallbacks(t *testing.T) {
	transport := updateProbeTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("credentials reached accelerator")
		}
		if r.Header.Get("Range") != "bytes=0-15" {
			t.Error(r.Header)
		}
		if r.URL.Host == "slow.test" {
			select {
			case <-time.After(30 * time.Millisecond):
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		if r.URL.Host == "bad.test" {
			return nil, fmt.Errorf("unavailable")
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": []string{"bytes 0-15/16"}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 16)))}, nil
	})
	got := rankClientUpdateRoutes(context.Background(), []string{"https://slow.test/a", "https://bad.test/a", "https://fast.test/a"}, 16, transport)
	if got[0] != "https://fast.test/a" || got[1] != "https://slow.test/a" || got[2] != "https://bad.test/a" {
		t.Fatal(got)
	}
}
func TestUpdateRoutesRejectErrorPagesAndWrongSize(t *testing.T) {
	transport := updateProbeTransport(func(r *http.Request) (*http.Response, error) {
		total := 16
		if r.URL.Host == "wrong.test" {
			total = 20
		}
		body := strings.Repeat("x", 16)
		if r.URL.Host == "html.test" {
			body = "error"
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": []string{fmt.Sprintf("bytes 0-15/%d", total)}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	got := rankClientUpdateRoutes(context.Background(), []string{"https://wrong.test/a", "https://html.test/a", "https://valid.test/a"}, 16, transport)
	if got[0] != "https://valid.test/a" {
		t.Fatal(got)
	}
}
func TestClientUpdateRejectsBusinessAndUntrustedURLs(t *testing.T) {
	for _, source := range []string{"https://api.xcsave.fun/v2/downloads/private", "https://github.com/other/repo/releases/download/v1.0.91/file", "https://github.com/XingChenwa/xcsave/releases/download/v1.0.91/file?token=secret"} {
		if _, _, err := DownloadClientUpdate(context.Background(), Release{Version: "1.0.91", DownloadURL: source, Size: 4, SHA256: strings.Repeat("a", 64)}, t.TempDir()+"/update", nil); err == nil {
			t.Fatal(source)
		}
	}
}

func TestClientUpdateFallsBackAfterDigestMismatch(t *testing.T) {
	destination := t.TempDir() + "/installer"
	count := 0
	release := Release{Size: 4, SHA256: strings.Repeat("a", 64)}
	fetch := func(ctx context.Context, source, path string, options FetchOptions) (string, int64, error) {
		count++
		if options.Authorization != "" || !options.PublicOnly || options.Limit != 4 {
			t.Fatal(options)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("failed package survived fallback")
		}
		if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			return strings.Repeat("b", 64), 4, nil
		}
		return release.SHA256, 4, nil
	}
	hash, size, err := fetchVerifiedClientUpdate(context.Background(), release, destination, nil, []string{"fast", "fallback"}, fetch)
	if err != nil || count != 2 || hash != release.SHA256 || size != 4 {
		t.Fatal(hash, size, err, count)
	}
}
