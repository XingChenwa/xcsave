package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"xcsave/modulehub"
)

func TestBundledIOSPublishedPackages(t *testing.T) {
	index, err := readBundledModuleIndex(os.DirFS("iosmodules"))
	if os.IsNotExist(err) {
		t.Skip("full iOS bundle is not present in this checkout")
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Modules) != 49 {
		t.Fatalf("expected all 49 pinned modules, got %d", len(index.Modules))
	}
	for _, entry := range index.Modules {
		var m externalModuleManifest
		if err = json.Unmarshal(entry.Manifest, &m); err != nil {
			t.Fatal(err)
		}
		t.Run(m.ID, func(t *testing.T) {
			info, err := modulehub.InspectPackage(filepath.Join("iosmodules", filepath.FromSlash(entry.Package)))
			if err != nil {
				t.Fatal(err)
			}
			if info.SHA256 != entry.SHA256 || info.Size != entry.Size || info.Manifest.ID != m.ID || info.Manifest.Version != m.Version {
				t.Fatal("pinned package mismatch")
			}
			if err = modulehub.ModuleHostCompatible(info.Manifest.Entry, info.Manifest.Hosts, "ios"); err != nil {
				t.Fatal(err)
			}
			if err = modulehub.ModuleHostCompatible(info.Manifest.Entry, info.Manifest.Hosts, "android"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBundledModuleRejectsChangedMissingAndInjectedFiles(t *testing.T) {
	source := os.DirFS("iosmodules")
	index, err := readBundledModuleIndex(source)
	if err != nil {
		t.Fatal(err)
	}
	entry := index.Modules[0]
	root := t.TempDir()
	pkg, err := prepareBundledModule(source, entry, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = prepareBundledModule(source, entry, root); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(pkg.Dir, "module.json")
	original, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, append(original, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareBundledModule(source, entry, root); err == nil {
		t.Fatal("changed signed file accepted")
	}
	if err = os.WriteFile(name, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(pkg.Dir, "injected.js"), []byte("injected"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareBundledModule(source, entry, root); err == nil {
		t.Fatal("injected code accepted")
	}
	if err = os.Remove(filepath.Join(pkg.Dir, "injected.js")); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareBundledModule(source, entry, root); err == nil {
		t.Fatal("missing signed file accepted")
	}
	entry.SHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err = prepareBundledModule(source, entry, t.TempDir()); err == nil {
		t.Fatal("wrong package digest accepted")
	}
}
