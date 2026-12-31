package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestMacUpdateFormat(t *testing.T) {
	archive := func(name string) []byte {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte("fixture")); e != nil {
			t.Fatal(e)
		}
		if e = z.Close(); e != nil {
			t.Fatal(e)
		}
		return buf.Bytes()
	}
	dmg := make([]byte, 640)
	copy(dmg[len(dmg)-512:], "koly")
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"universal", archive("xcsave.app/Contents/MacOS/xcsave"), ".zip"},
		{"installer", []byte("xar!fixture"), ".pkg"},
		{"disk-image", dmg, ".dmg"},
		{"windows", []byte("MZfixture"), ""},
		{"unrelated", archive("xcsave.exe"), ""},
		{"truncated", []byte("PK\x03\x04"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "opaque.bin")
			if e := os.WriteFile(p, tc.data, 0600); e != nil {
				t.Fatal(e)
			}
			got, e := macUpdateExtension(p)
			if got != tc.want || (e == nil) != (tc.want != "") {
				t.Fatalf("got %q, %v", got, e)
			}
		})
	}
}
