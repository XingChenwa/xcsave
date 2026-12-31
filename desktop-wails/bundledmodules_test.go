package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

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
	manifest := []byte(`{"schemaVersion":1,"apiVersion":2,"id":"synthetic-editor","version":"1.0.0","name":"Synthetic editor","authors":[{"name":"Test fixture"}],"platforms":["ps5"],"hosts":["windows","darwin","linux","ios","android"],"minHostVersion":"1.0.47","ui":"form","entry":{"type":"wasm","command":"main.wasm"}}`)
	files := map[string][]byte{"module.json": manifest, "main.wasm": []byte("\x00asm\x01\x00\x00\x00")}
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	entry := bundledModule{Manifest: manifest, Package: "packages/synthetic-editor.zip", Files: map[string]bundledModuleFile{}}
	for name, data := range files {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
		entry.Files[name] = bundledModuleFile{SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data))}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	entry.Size = int64(buffer.Len())
	entry.SHA256 = fmt.Sprintf("%x", sha256.Sum256(buffer.Bytes()))
	source := fstest.MapFS{entry.Package: &fstest.MapFile{Data: buffer.Bytes()}}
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
