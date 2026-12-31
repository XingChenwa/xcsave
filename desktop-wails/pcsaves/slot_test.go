package pcsaves

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, parent, name, value string) Snapshot {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(filepath.Join(dir, "v1"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"0", "1", "manifest"} {
		if err := os.WriteFile(filepath.Join(dir, "v1", part), []byte(value+part), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInstallRollback(t *testing.T) {
	for _, stage := range []string{"publish", "verify"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			name := "SARC0003~1234567890abcdef"
			old := fixture(t, dir, name, "old")
			replacement := fixture(t, t.TempDir(), name, "replacement")
			moved := false
			err := install(dir, old, replacement, func(src, dst string) error {
				_, e := os.Stat(dst)
				moved = os.IsNotExist(e)
				if stage == "publish" {
					return errors.New("simulated rename failure")
				}
				if e = os.Rename(src, dst); e != nil {
					t.Fatal(e)
				}
				return os.WriteFile(filepath.Join(dst, "v1", "0"), []byte("changed"), 0600)
			})
			if err == nil || !moved {
				t.Fatalf("did not reach rollback: %v", err)
			}
			if err = old.Verify(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPCSlotRejectsForeignLayout(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Player~1234567890abcdef", "SARC0001~other", "SARC00000", "SARC0001/../SARC0002", "SARC0001.bak"} {
		if IsSlot(n) {
			t.Fatal("accepted", n)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "SARC0001~other"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, e := Target(dir, "SARC0001"); e == nil {
		t.Fatal("missed ambiguous destination")
	}
}
