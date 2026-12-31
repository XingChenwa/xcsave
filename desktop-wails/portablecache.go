package main

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/tetratelabs/wazero"
)

type portableCacheKey struct {
	profile string
	code    [32]byte
	pages   uint32
}

type portableCacheEntry struct {
	compileMu sync.Mutex
	compiled  wazero.CompiledModule
	cache     wazero.CompilationCache
	users     int
	used      uint64
}

// Retaining the validated module also avoids decoding and validating the same
// binary on every cache hit. A failed/cancelled preparation is never cached.
func (entry *portableCacheEntry) compile(ctx context.Context, r wazero.Runtime, code []byte) (wazero.CompiledModule, error) {
	entry.compileMu.Lock()
	defer entry.compileMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if entry.compiled == nil {
		compiled, err := r.CompileModule(ctx, code)
		if err != nil {
			return nil, err
		}
		entry.compiled = compiled
	}
	return entry.compiled, nil
}

// Only compiled instructions are shared. Each session still owns its memory,
// WASI instance, filesystem roots, environment, credentials and cancellation.
// Retain at most one unused engine; active sessions keep their own leases.
type portableCachePool struct {
	mu      sync.Mutex
	clock   uint64
	entries map[portableCacheKey]*portableCacheEntry
}

var portableCodeCache portableCachePool

func (pool *portableCachePool) acquire(profile string, code []byte, pages uint32) (*portableCacheEntry, func()) {
	key := portableCacheKey{profile: profile, code: sha256.Sum256(code), pages: pages}
	pool.mu.Lock()
	if pool.entries == nil {
		pool.entries = make(map[portableCacheKey]*portableCacheEntry)
	}
	entry := pool.entries[key]
	if entry == nil {
		cache := wazero.NewCompilationCache()
		// iOS keeps interpreted instructions in memory only, with no JIT or
		// executable disk cache. Other hosts can reuse compilation after restart.
		if runtime.GOOS != "ios" {
			dir := filepath.Join(profile, "cache", "wasm")
			if err := os.MkdirAll(dir, 0700); err == nil {
				// Windows inherits the profile's ACL; Unix also checks mode bits.
				if info, err := os.Lstat(dir); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && (runtime.GOOS == "windows" || info.Mode().Perm()&0077 == 0) {
					if disk, err := wazero.NewCompilationCacheWithDir(dir); err == nil {
						cache = disk
					}
				}
			}
		}
		entry = &portableCacheEntry{cache: cache}
		pool.entries[key] = entry
	}
	pool.clock++
	entry.used = pool.clock
	entry.users++
	pool.mu.Unlock()
	return entry, sync.OnceFunc(func() {
		pool.mu.Lock()
		entry.users--
		var oldest *portableCacheEntry
		var oldestKey portableCacheKey
		idle := 0
		for k, candidate := range pool.entries {
			if candidate.users == 0 {
				idle++
				if oldest == nil || candidate.used < oldest.used {
					oldest, oldestKey = candidate, k
				}
			}
		}
		if idle > 1 {
			delete(pool.entries, oldestKey)
		} else {
			oldest = nil
		}
		pool.mu.Unlock()
		if oldest != nil {
			_ = oldest.cache.Close(context.Background())
		}
	})
}
