//go:build !wasip1

package nioh3

import (
	"bytes"
	"crypto/sha256"
)

func portableBytesIndex(data, needle []byte) int     { return bytes.Index(data, needle) }
func portableBytesContains(data, needle []byte) bool { return bytes.Contains(data, needle) }
func portableSHA256Sum256(data []byte) [32]byte      { return sha256.Sum256(data) }
