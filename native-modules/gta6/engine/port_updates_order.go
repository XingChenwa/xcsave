package xcengine

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The Dart engine iterates several decoded JSON maps in file order (phone text
// choices, flow unlocks, performance upgrades, garage properties). Go maps do
// not preserve order, so the updates port reads the few order-sensitive key
// lists straight from the bundled asset files and caches them.

type updatesKeyOrder struct {
	keys []string
	ok   bool
}

var updatesKeyOrderCache sync.Map // string -> updatesKeyOrder

func updatesSkipValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		for decoder.More() {
			if _, err := decoder.Token(); err != nil {
				return err
			}
			if err := updatesSkipValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case '[':
		for decoder.More() {
			if err := updatesSkipValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	}
	return nil
}

// updatesObjectKeys returns the keys of the JSON object the decoder is about
// to read, in file order, leaving the decoder after the closing brace.
func updatesObjectKeys(decoder *json.Decoder) ([]string, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("expected object")
	}
	var keys []string
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, fmt.Errorf("expected object key")
		}
		keys = append(keys, key)
		if err := updatesSkipValue(decoder); err != nil {
			return nil, err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	return keys, nil
}

func updatesKeysAt(decoder *json.Decoder, path []string) ([]string, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("expected object")
	}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, _ := keyToken.(string)
		if key == path[0] {
			if len(path) == 1 {
				return updatesObjectKeys(decoder)
			}
			return updatesKeysAt(decoder, path[1:])
		}
		if err := updatesSkipValue(decoder); err != nil {
			return nil, err
		}
	}
	_, _ = decoder.Token()
	return nil, fmt.Errorf("key %q not found", path[0])
}

// updatesOrderedKeys returns the keys of the object at path inside relPath
// (relative to the assets directory) in the order the asset file stores them.
// ok is false when the asset cannot be read or the path does not resolve; the
// caller then falls back to deterministic sorted map iteration.
func (ed *editor) updatesOrderedKeys(relPath string, path ...string) ([]string, bool) {
	assetsDir := ""
	if ed.engine != nil {
		assetsDir = ed.engine.assetsDir
	}
	file := filepath.Join(assetsDir, relPath)
	cacheKey := file + "\x00" + strings.Join(path, "\x1f")
	if cached, ok := updatesKeyOrderCache.Load(cacheKey); ok {
		entry := cached.(updatesKeyOrder)
		return entry.keys, entry.ok
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		updatesKeyOrderCache.Store(cacheKey, updatesKeyOrder{})
		return nil, false
	}
	var reader io.Reader = bytes.NewReader(raw)
	if strings.HasSuffix(strings.ToLower(file), ".gz") {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			updatesKeyOrderCache.Store(cacheKey, updatesKeyOrder{})
			return nil, false
		}
		defer gz.Close()
		reader = gz
	}
	decoder := json.NewDecoder(reader)
	keys, err := updatesKeysAt(decoder, path)
	if err != nil {
		updatesKeyOrderCache.Store(cacheKey, updatesKeyOrder{})
		return nil, false
	}
	updatesKeyOrderCache.Store(cacheKey, updatesKeyOrder{keys: keys, ok: true})
	return keys, true
}

// updatesOrderedMapKeys returns the asset order for a map when available,
// otherwise sorted keys so output stays deterministic.
func (ed *editor) updatesOrderedMapKeys(relPath string, path []string, fallback map[string]any) []string {
	if keys, ok := ed.updatesOrderedKeys(relPath, path...); ok {
		return keys
	}
	return sortedKeys(fallback)
}
