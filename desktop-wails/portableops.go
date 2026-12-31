package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// Pure byte search avoids repeatedly interpreting large standard-library
// scanning loops. SHA-256 uses Go's established implementation for existing
// file-integrity checks. All buffers remain inside bounded guest memory.
func registerPortableByteOps(ctx context.Context, r wazero.Runtime) error {
	_, err := r.NewHostModuleBuilder("xcsave").NewFunctionBuilder().WithFunc(
		func(_ context.Context, module api.Module, haystack, size, pattern, patternSize uint32) int32 {
			data, ok := module.Memory().Read(haystack, size)
			if !ok {
				return -1
			}
			needle, ok := module.Memory().Read(pattern, patternSize)
			if !ok {
				return -1
			}
			return int32(bytes.Index(data, needle))
		}).Export("bytes_index").NewFunctionBuilder().WithFunc(
		func(_ context.Context, module api.Module, offset, size, destination uint32) uint32 {
			data, ok := module.Memory().Read(offset, size)
			if !ok {
				return 1
			}
			digest := sha256.Sum256(data)
			if !module.Memory().Write(destination, digest[:]) {
				return 1
			}
			return 0
		}).Export("sha256").NewFunctionBuilder().WithFunc(
		func(_ context.Context, m api.Module, keyAt, keySize, ivAt, dataAt, size, skip, outAt uint32) uint32 {
			if size > 32<<20 || skip > 32<<20 {
				return 1
			}
			key, ok := m.Memory().Read(keyAt, keySize)
			if !ok {
				return 1
			}
			iv, ok := m.Memory().Read(ivAt, aes.BlockSize)
			if !ok {
				return 1
			}
			data, ok := m.Memory().Read(dataAt, size)
			if !ok {
				return 1
			}
			block, err := aes.NewCipher(key)
			if err != nil {
				return 1
			}
			stream := cipher.NewCTR(block, iv)
			// Advance using the standard library, retaining no secret state
			// across calls. This also supports split update() calls.
			if skip > 0 {
				discard := make([]byte, skip)
				stream.XORKeyStream(discard, discard)
			}
			out := make([]byte, len(data))
			stream.XORKeyStream(out, data)
			if !m.Memory().Write(outAt, out) {
				return 1
			}
			return 0
		}).Export("aes_ctr").Instantiate(ctx)
	return err
}
