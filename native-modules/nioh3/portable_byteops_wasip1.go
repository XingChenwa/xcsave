//go:build wasip1

package nioh3

import (
	"bytes"
	"runtime"
	"unsafe"
)

//go:wasmimport xcsave bytes_index
func portableHostBytesIndex(haystack, size, needle, needleSize uint32) int32

//go:wasmimport xcsave sha256
func portableHostSHA256(data, size, destination uint32) uint32

func portableSHA256Sum256(data []byte) (digest [32]byte) {
	status := portableHostSHA256(uint32(uintptr(unsafe.Pointer(unsafe.SliceData(data)))), uint32(len(data)), uint32(uintptr(unsafe.Pointer(&digest[0]))))
	runtime.KeepAlive(data)
	if status != 0 {
		panic("invalid guest SHA-256 buffer")
	}
	return digest
}

func portableBytesIndex(data, needle []byte) int {
	if len(data) < 4096 {
		return bytes.Index(data, needle)
	}
	if len(needle) == 0 {
		return 0
	}
	if len(needle) > len(data) {
		return -1
	}
	value := portableHostBytesIndex(uint32(uintptr(unsafe.Pointer(unsafe.SliceData(data)))), uint32(len(data)), uint32(uintptr(unsafe.Pointer(unsafe.SliceData(needle)))), uint32(len(needle)))
	runtime.KeepAlive(data)
	runtime.KeepAlive(needle)
	return int(value)
}
func portableBytesContains(data, needle []byte) bool { return portableBytesIndex(data, needle) >= 0 }
