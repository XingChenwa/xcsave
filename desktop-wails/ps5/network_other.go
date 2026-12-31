//go:build !android

package ps5

func bindAndroidSocket(uint64, uintptr) error { return nil }
