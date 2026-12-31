package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVodkaDetectionPrefersAppDataAndRecoversStaleSelection(t *testing.T) {
	pcFixture(t)
	roaming := t.TempDir()
	t.Setenv("APPDATA", roaming)
	standard := filepath.Join(roaming, "app.skuza.vodka", "data")
	manual := t.TempDir()
	old := t.TempDir()
	for _, base := range []string{standard, manual, old} {
		if err := os.MkdirAll(filepath.Join(base, "7952987A", "saves"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LARP_DATA_DIR", old)
	if err := os.WriteFile(filepath.Join(roaming, "app.skuza.vodka", "launcher-config.json"), []byte(`{"paths":{"dataDir":"invalid-old-path"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(standard)
	if err != nil {
		t.Fatal(err)
	}
	for _, saved := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		got, auto := vodkaDetectedFolder(saved)
		if !auto || !strings.EqualFold(got, expected) {
			t.Fatal("default detection", got, auto)
		}
	}
	got, auto := vodkaDetectedFolder(manual)
	manual, _ = filepath.EvalSymlinks(manual)
	if auto || !strings.EqualFold(got, manual) {
		t.Fatal("explicit working selection lost", got, auto)
	}
}
