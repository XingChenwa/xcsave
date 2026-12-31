package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogMetadataAndArtworkRefreshAfterReplacement(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", `{"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0","name":"First","platforms":["ps5"],"entry":{"type":"external","url":"http://127.0.0.1:1/","openMode":"none"}}`, nil)
	dir := filepath.Join(root, "editor")
	first, err := loadCatalogModulePackage(dir)
	if err != nil || first.Manifest.Name.display() != "First" {
		t.Fatal(first, err)
	}
	if _, err = loadCatalogModulePackage(dir); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "module.json")
	raw, _ := os.ReadFile(manifest)
	if err = os.WriteFile(manifest, []byte(strings.ReplaceAll(string(raw), "First", "Replacement")), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := loadCatalogModulePackage(dir)
	if err != nil || next.Manifest.Name.display() != "Replacement" {
		t.Fatal("stale manifest", next, err)
	}
	cover := filepath.Join(dir, "cover.svg")
	if err = os.WriteFile(cover, []byte("<svg>first</svg>"), 0600); err != nil {
		t.Fatal(err)
	}
	image := externalAssetDataURL(dir, "cover.svg")
	if image == "" || externalAssetDataURL(dir, "cover.svg") != image {
		t.Fatal("artwork cache changed unchanged file")
	}
	if err = os.WriteFile(cover, []byte("<svg>replacement</svg>"), 0600); err != nil {
		t.Fatal(err)
	}
	if next := externalAssetDataURL(dir, "cover.svg"); next == "" || next == image {
		t.Fatal("stale artwork")
	}
	if err = os.Remove(cover); err != nil {
		t.Fatal(err)
	}
	if externalAssetDataURL(dir, "cover.svg") != "" {
		t.Fatal("deleted artwork remained visible")
	}
}

func TestCatalogCacheKeepsPreferencesLiveAndChecksWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	writeTestExternalModule(t, root, "editor", `{"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0","name":"Editor","platforms":["ps5"],"entry":{"type":"external","url":"http://127.0.0.1:1/","workingDir":"work","openMode":"none"}}`, nil)
	dir := filepath.Join(root, "editor")
	working := filepath.Join(dir, "work")
	if err := os.Mkdir(working, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XCSAVE_MODULES_DIR", root)
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	if entries := desktop.ModuleCatalog(); len(entries) != 1 || !entries[0].Compatible {
		t.Fatal("module did not load", entries)
	}
	if err := desktop.ManageModule("editor", "disable", ""); err != nil {
		t.Fatal(err)
	}
	if entries := desktop.ModuleCatalog(); len(entries) != 1 || !entries[0].Disabled || entries[0].Compatible {
		t.Fatal("cached metadata hid changed preference", entries)
	}
	if err := os.Remove(working); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCatalogModulePackage(dir); err == nil {
		t.Fatal("cached discovery accepted removed working directory")
	}
}

func BenchmarkCatalogModuleMetadata(b *testing.B) {
	dir := b.TempDir()
	raw := `{"schemaVersion":1,"apiVersion":2,"id":"editor","version":"1.0.0","name":"Editor","platforms":["ps5"],"entry":{"type":"external","url":"http://127.0.0.1:1/","openMode":"none"}}`
	writeTestExternalModule(b, filepath.Dir(dir), filepath.Base(dir), raw, nil)
	for _, cached := range []bool{false, true} {
		b.Run(fmt.Sprintf("cached=%t", cached), func(b *testing.B) {
			for b.Loop() {
				var err error
				if cached {
					_, err = loadCatalogModulePackage(dir)
				} else {
					_, err = loadExternalModulePackage(dir)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkModuleCatalogArtwork(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "cover.svg")
	if err := os.WriteFile(path, []byte("<svg>"+strings.Repeat(" ", 256<<10)+"</svg>"), 0600); err != nil {
		b.Fatal(err)
	}
	for _, cached := range []bool{false, true} {
		b.Run(fmt.Sprintf("cached=%t", cached), func(b *testing.B) {
			if externalAssetDataURL(dir, "cover.svg") == "" {
				b.Fatal("artwork did not load")
			}
			for b.Loop() {
				if !cached {
					moduleDiscoveryCache.Lock()
					moduleDiscoveryCache.bytes -= len(moduleDiscoveryCache.artwork[path].data)
					delete(moduleDiscoveryCache.artwork, path)
					moduleDiscoveryCache.Unlock()
				}
				if externalAssetDataURL(dir, "cover.svg") == "" {
					b.Fatal("artwork did not load")
				}
			}
		})
	}
}
