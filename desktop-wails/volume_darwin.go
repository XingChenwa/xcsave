package main

import (
	"errors"
	"math"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// The backup folder need not exist yet. Do not report free space on the
// system disk when a removable volume under /Volumes is disconnected.
func backupVolumeSpace(root string) (uint64, uint64) {
	if !filepath.IsAbs(root) {
		return 0, 0
	}
	for dir := filepath.Clean(root); ; dir = filepath.Dir(dir) {
		var fs unix.Statfs_t
		err := unix.Statfs(dir, &fs)
		if err == nil {
			blockSize := uint64(fs.Bsize)
			if blockSize == 0 || fs.Blocks > math.MaxUint64/blockSize {
				return 0, 0
			}
			total := fs.Blocks * blockSize
			if fs.Bavail > fs.Blocks {
				return total, 0
			}
			return total, fs.Bavail * blockSize
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, unix.ENOENT) || parent == dir || parent == "/Volumes" {
			return 0, 0
		}
	}
}
