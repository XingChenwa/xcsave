package main

import (
	"path/filepath"
	"testing"
)

func TestDarwinBackupVolumeSpace(t *testing.T) {
	dir := t.TempDir()
	total, free := backupVolumeSpace(dir)
	if total == 0 || free > total {
		t.Fatalf("invalid volume space %d/%d", free, total)
	}
	if n, f := backupVolumeSpace(filepath.Join(dir, "missing", "save")); n != total || f > n {
		t.Fatalf("invalid parent volume space %d/%d", f, n)
	}
	if n, f := backupVolumeSpace(""); n != 0 || f != 0 {
		t.Fatalf("unexpected space for empty path %d/%d", f, n)
	}
}
