package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tetratelabs/wazero"
)

// Supply a packaged runtime to measure preparation only; no guest code or
// game-specific parser is executed by these benchmarks.
func benchmarkModuleCode(b *testing.B) []byte {
	b.Helper()
	path := os.Getenv("XCSAVE_BENCH_WASM")
	if path == "" {
		b.Skip("set XCSAVE_BENCH_WASM to a representative WASI runtime")
	}
	code, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	return code
}

func BenchmarkPortableModuleStartup(b *testing.B) {
	code := benchmarkModuleCode(b)
	b.Setenv("XCSAVE_DATA_DIR", b.TempDir())
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "module.wasm"), code, 0600); err != nil {
		b.Fatal(err)
	}
	pkg := externalModulePackage{Dir: dir, Manifest: externalModuleManifest{ID: "startup-bench", Version: "1.0.0", Entry: externalModuleEntry{Type: "wasm", Command: "module.wasm"}}}
	b.ResetTimer()
	for b.Loop() {
		p, err := newPortableModule(context.Background(), pkg, RawWorkspaceManifest{}, ModulePreferences{})
		if err != nil {
			b.Fatal(err)
		}
		p.close()
	}
}

func BenchmarkPortableInterpreterPreparation(b *testing.B) {
	code := benchmarkModuleCode(b)
	for _, reuse := range []bool{false, true} {
		name := "isolated"
		if reuse {
			name = "shared"
		}
		b.Run(name, func(b *testing.B) {
			cache := wazero.NewCompilationCache()
			defer cache.Close(context.Background())
			for b.Loop() {
				config := wazero.NewRuntimeConfigInterpreter().WithCloseOnContextDone(true)
				if reuse {
					config = config.WithCompilationCache(cache)
				}
				r := wazero.NewRuntimeWithConfig(context.Background(), config)
				if _, err := r.CompileModule(context.Background(), code); err != nil {
					b.Fatal(err)
				}
				_ = r.Close(context.Background())
			}
		})
	}
}

func BenchmarkPortableWarmPreparation(b *testing.B) {
	code := benchmarkModuleCode(b)
	for _, decoded := range []bool{false, true} {
		name := "engine-cache-only"
		if decoded {
			name = "validated-module-cache"
		}
		b.Run(name, func(b *testing.B) {
			var pool portableCachePool
			entry, release := pool.acquire(b.TempDir(), code, 2048)
			defer release()
			config := wazero.NewRuntimeConfig().WithMemoryLimitPages(2048).WithCloseOnContextDone(true).WithCompilationCache(entry.cache)
			prepare := func() {
				r := wazero.NewRuntimeWithConfig(context.Background(), config)
				var err error
				if decoded {
					_, err = entry.compile(context.Background(), r, code)
				} else {
					_, err = r.CompileModule(context.Background(), code)
				}
				if err != nil {
					b.Fatal(err)
				}
				_ = r.Close(context.Background())
			}
			prepare()
			b.ResetTimer()
			for b.Loop() {
				prepare()
			}
		})
	}
}
