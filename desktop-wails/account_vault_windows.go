//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

// account.json is encrypted with the Windows Data Protection API so the bearer
// token is not recoverable by simply copying the beta data directory. DPAPI
// binds the ciphertext to the current Windows user profile.

type cryptoDataBlob struct {
	size uint32
	data *byte
}

const cryptProtectUIForbidden = 0x1

var (
	crypt32DLL         = syscall.NewLazyDLL("crypt32.dll")
	kernel32DLL        = syscall.NewLazyDLL("kernel32.dll")
	cryptProtectData   = crypt32DLL.NewProc("CryptProtectData")
	cryptUnprotectData = crypt32DLL.NewProc("CryptUnprotectData")
	kernelLocalFree    = kernel32DLL.NewProc("LocalFree")
)

func protectAccountSecret(raw []byte) ([]byte, error) {
	return callDataProtection(cryptProtectData, raw)
}

func unprotectAccountSecret(raw []byte) ([]byte, error) {
	return callDataProtection(cryptUnprotectData, raw)
}

func callDataProtection(proc *syscall.LazyProc, raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty account payload")
	}
	in := cryptoDataBlob{
		size: uint32(len(raw)),
		data: &raw[0],
	}
	var out cryptoDataBlob
	// CryptProtectData / CryptUnprotectData share the same trailing seven
	// arguments. The optional description, entropy, reserved and prompt
	// pointers are all nil; the final argument is the output blob.
	r1, _, callErr := proc.Call(
		uintptr(unsafe.Pointer(&in)),
		0,
		0,
		0,
		0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("account data protection failed: %w", callErr)
	}
	defer kernelLocalFree.Call(uintptr(unsafe.Pointer(out.data)))
	result := append([]byte(nil), unsafe.Slice(out.data, int(out.size))...)
	return result, nil
}
