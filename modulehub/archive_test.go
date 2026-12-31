package modulehub

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const manifestFixture = `{"schemaVersion":1,"apiVersion":2,"id":"test-editor","version":"1.0.0","name":"Test","authors":[{"name":"Test author"}],"platforms":["ps5"],"entry":{"type":"external","command":"bin/editor.exe"}}`

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "module.zip")
	f, e := os.Create(filename)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	for name, data := range entries {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		_, _ = io.WriteString(w, data)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	_ = f.Close()
	return filename
}
func TestPackageInspectionExtractionAndAuthors(t *testing.T) {
	filename := makeZip(t, map[string]string{"editor/module.json": manifestFixture, "editor/bin/editor.exe": "binary"})
	info, e := InspectPackage(filename)
	if e != nil {
		t.Fatal(e)
	}
	if info.Manifest.Authors[0].Name != "Test author" || info.Prefix != "editor/" {
		t.Fatalf("%#v", info)
	}
	destination := filepath.Join(t.TempDir(), "installed")
	if e = ExtractPackage(filename, destination, info); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filepath.Join(destination, "bin", "editor.exe"))
	if e != nil || string(data) != "binary" {
		t.Fatalf("extraction = %q, %v", data, e)
	}
}
func TestPackageRejectsUnsafeAndAmbiguousPaths(t *testing.T) {
	for _, member := range []string{"../escaped", "/absolute", "C:/drive", "folder\\escaped", "CON", "folder/file.", "file:stream", "a?b", "a\x01b"} {
		t.Run(member, func(t *testing.T) {
			filename := makeZip(t, map[string]string{"module.json": manifestFixture, "bin/editor.exe": "binary", member: "bad"})
			if _, e := InspectPackage(filename); e == nil {
				t.Fatal("unsafe path accepted")
			}
		})
	}
	filename := makeZip(t, map[string]string{"module.json": manifestFixture, "bin/editor.exe": "a", "BIN/EDITOR.EXE": "b"})
	if _, e := InspectPackage(filename); e == nil {
		t.Fatal("case-colliding paths accepted")
	}
}
func TestArchiveCannotEscapeExtractionRoot(t *testing.T) {
	if e := Within(t.TempDir(), "C:/outside"); e == nil {
		t.Fatal("outside path accepted")
	}
	if _, e := InspectPackage(makeZip(t, map[string]string{"a/module.json": manifestFixture, "b/module.json": manifestFixture})); e == nil {
		t.Fatal("multiple roots accepted")
	}
}
func TestDownloadIntegrityAndLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "package-data") }))
	defer server.Close()
	filename := filepath.Join(t.TempDir(), "download")
	hash, size, e := Download(context.Background(), server.URL, filename, FetchOptions{AllowHTTP: true})
	if e != nil || size != 12 || !HashPattern.MatchString(hash) {
		t.Fatalf("download = %s %d %v", hash, size, e)
	}
	limited := filepath.Join(t.TempDir(), "limited")
	if _, _, e = Download(context.Background(), server.URL, limited, FetchOptions{AllowHTTP: true, Limit: 3}); e == nil {
		t.Fatal("size limit ignored")
	}
	if _, e = os.Stat(limited); !os.IsNotExist(e) {
		t.Fatal("failed download was retained")
	}
	if _, _, e = Download(context.Background(), server.URL, filepath.Join(t.TempDir(), "ssrf"), FetchOptions{AllowHTTP: true, PublicOnly: true}); e == nil || !strings.Contains(e.Error(), "内网") {
		t.Fatalf("private source accepted: %v", e)
	}
}
func TestSemverOrdering(t *testing.T) {
	for _, pair := range [][2]string{{"1.0.0-beta.9", "1.0.0-beta.10"}, {"1.0.0-beta.1", "1.0.0"}, {"0.9.9", "1.0.0"}} {
		c, e := CompareVersions(pair[0], pair[1])
		if e != nil || c >= 0 {
			t.Fatalf("%v: %d %v", pair, c, e)
		}
	}
	if _, e := ParseVersion("1.0.0-beta.01"); e == nil {
		t.Fatal("invalid numeric prerelease accepted")
	}
}

func TestDownloadParallelRanges(t *testing.T) {
	payload := bytes.Repeat([]byte("range-data-"), 60<<10)
	var ranges, active, peak atomic.Int32
	gate := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		spec := strings.TrimPrefix(r.Header.Get("Range"), "bytes=")
		var start, end int
		if _, e := fmt.Sscanf(spec, "%d-%d", &start, &end); e != nil || start < 0 || end >= len(payload) || start > end {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		ranges.Add(1)
		if !(start == 0 && end == 0) {
			n := active.Add(1)
			defer active.Add(-1)
			for prior := peak.Load(); n > prior; prior = peak.Load() {
				if peak.CompareAndSwap(prior, n) {
					break
				}
			}
			if n == MaxDownloadConnections {
				close(gate)
			}
			select {
			case <-gate:
			case <-time.After(5 * time.Second):
			}
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start : end+1])
	}))
	defer server.Close()
	filename := filepath.Join(t.TempDir(), "ranged")
	hash, size, e := Download(context.Background(), server.URL, filename, FetchOptions{AllowHTTP: true})
	if e != nil || size != int64(len(payload)) || !HashPattern.MatchString(hash) {
		t.Fatalf("ranged download = %s %d %v", hash, size, e)
	}
	got, e := os.ReadFile(filename)
	if e != nil || !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch %v", e)
	}
	if ranges.Load() != 25 || peak.Load() != 24 {
		t.Fatalf("expected probe plus 24 concurrent ranges, got requests=%d peak=%d", ranges.Load(), peak.Load())
	}
}

func TestAuthenticatedDownloadDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed with a privileged download") }))
	defer target.Close()
	from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error("missing credential")
		}
		http.Redirect(w, r, target.URL, 302)
	}))
	defer from.Close()
	if _, _, e := Download(context.Background(), from.URL, filepath.Join(t.TempDir(), "module.zip"), FetchOptions{AllowHTTP: true, Authorization: "Bearer local-test"}); e == nil {
		t.Fatal("unexpected redirect success")
	}
}
