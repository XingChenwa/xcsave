package main

import (
	"os"
	"syscall"
)

// os.SameFile opens both files again on Windows to fetch their file IDs.
// Discovery caches need only the already returned file generation metadata;
// launch and installation always validate the actual package independently.
func sameModuleFileIdentity(previous, current os.FileInfo) bool {
	a, okA := previous.Sys().(*syscall.Win32FileAttributeData)
	b, okB := current.Sys().(*syscall.Win32FileAttributeData)
	return okA && okB && a.CreationTime == b.CreationTime
}
