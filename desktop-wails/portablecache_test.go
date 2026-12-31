package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"xcsave/modulehub"
)

func TestPortableCompilationCacheLeasesAndEviction(t *testing.T) {
	var pool portableCachePool
	profile := t.TempDir()
	one, releaseOne := pool.acquire(profile, []byte("one"), 2048)
	again, releaseAgain := pool.acquire(profile, []byte("one"), 2048)
	if one != again {
		t.Fatal("identical code was not reused")
	}
	two, releaseTwo := pool.acquire(profile, []byte("two"), 2048)
	if one == two {
		t.Fatal("changed code reused previous instructions")
	}
	releaseOne()
	releaseOne() // Runtime cancellation and explicit stop may both close a guest.
	releaseTwo()
	if len(pool.entries) != 2 {
		t.Fatal("active lease was evicted")
	}
	releaseAgain()
	if len(pool.entries) != 1 {
		t.Fatal("multiple idle engines retained")
	}
	other, releaseOther := pool.acquire(t.TempDir(), []byte("two"), 2048)
	if other == two {
		t.Fatal("profile cache shared across storage roots")
	}
	releaseOther()
	large, releaseLarge := pool.acquire(profile, []byte("two"), 4096)
	if large == two {
		t.Fatal("different memory limits reused the same validated module")
	}
	releaseLarge()
	for _, entry := range pool.entries {
		_ = entry.cache.Close(context.Background())
	}
}

func TestPortableSharedCodeKeepsSessionsIsolated(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	dir := t.TempDir()
	code, err := os.ReadFile("testdata/portable-stream.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "module.wasm"), code, 0600); err != nil {
		t.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{ID: "shared-startup", Version: "1.0.0", Entry: externalModuleEntry{Type: "wasm", Command: "module.wasm", Transport: modulehub.PortableStreamTransport}}}
	start := func() *portableModule {
		t.Helper()
		p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.close)
		return p
	}
	readCounter := func(p *portableModule, expected int) {
		t.Helper()
		req, _ := http.NewRequest("GET", "http://module.invalid/xcsave/editor", nil)
		response, err := p.request(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var result struct{ Counter int }
		if err = json.NewDecoder(response.Body).Decode(&result); err != nil || result.Counter != expected {
			t.Fatalf("session state leaked or reset: counter=%d expected=%d error=%v", result.Counter, expected, err)
		}
	}
	first, second := start(), start()
	readCounter(first, 1)
	readCounter(first, 2)
	readCounter(second, 1)
	first.close()
	readCounter(second, 2)
	third := start()
	readCounter(third, 1)
	readCounter(second, 3)
}
