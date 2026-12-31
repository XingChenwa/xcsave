//go:build !windows

package main

import "os"

func sameModuleFileIdentity(previous, current os.FileInfo) bool {
	return os.SameFile(previous, current)
}
