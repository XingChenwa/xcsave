package main

import (
	"golang.org/x/sys/windows"
	"path/filepath"
	"strings"
)

// A new backup directory may not exist yet. Query its closest existing parent.
func backupVolumeSpace(root string) (uint64, uint64) {
	if root == "" || strings.HasPrefix(root, `\\`) {
		return 0, 0
	}
	for {
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			return 0, 0
		}
		var total, available uint64
		err = windows.GetDiskFreeSpaceEx(p, &available, &total, nil)
		if err == nil {
			return total, available
		}
		parent := filepath.Dir(root)
		if parent == root || (err != windows.ERROR_PATH_NOT_FOUND && err != windows.ERROR_FILE_NOT_FOUND) {
			return 0, 0
		}
		root = parent
	}
}
