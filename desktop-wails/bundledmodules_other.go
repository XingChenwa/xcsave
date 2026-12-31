//go:build !ios

package main

import "io/fs"

func bundledModuleSource() fs.FS { return nil }
