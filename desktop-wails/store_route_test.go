package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBusinessDownloadRoutesRequireOfficialService(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dir)
	d := &Desktop{}
	for _, legacy := range []string{"github", "hk.gh-proxy.org", "evil.test"} {
		if err := os.WriteFile(filepath.Join(dir, "store-download-route"), []byte(legacy), 0600); err != nil {
			t.Fatal(err)
		}
		if d.StoreDownloadRoute() != "official" {
			t.Fatal("legacy public route remained active")
		}
		if err := d.SetStoreDownloadRoute(legacy); err == nil {
			t.Fatal("public route accepted")
		}
		if _, err := clientPackageRoute("https://github.com/o/r/releases/download/v1/a.zip", legacy); err == nil {
			t.Fatal("public package route accepted")
		}
	}
	if err := d.SetStoreDownloadRoute("official"); err != nil {
		t.Fatal(err)
	}
}
