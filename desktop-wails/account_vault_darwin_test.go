//go:build darwin && !ios

package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func init() {
	key := make([]byte, macVaultKeySize)
	rand.Read(key)
	openMacVault = func() (macVault, error) {
		return macVault{read: func() ([]byte, error) { return bytes.Clone(key), nil }}, nil
	}
}

// Exercise the native CoreFoundation ABI on macOS while replacing both
// SecItem calls, so even this test never reads or modifies a login keychain.
func TestMacVaultFrameworkBindings(t *testing.T) {
	api, err := macKeychain()
	if err != nil {
		t.Fatal(err)
	}
	s := *api
	key := bytes.Repeat([]byte{42}, macVaultKeySize)
	s.find = func(query uintptr, response *uintptr) int32 {
		if query == 0 || response == nil {
			t.Fatal("invalid lookup arguments")
		}
		*response = s.dataCreate(0, key, len(key))
		return 0
	}
	s.insert = func(query uintptr, response *uintptr) int32 {
		if query == 0 || response != nil {
			t.Fatal("invalid insertion arguments")
		}
		return -25299
	}
	got, err := s.read()
	if err != nil || !bytes.Equal(got, key) {
		t.Fatal("could not read test data")
	}
	if err := s.add(key); !errors.Is(err, errMacKeyExists) {
		t.Fatal("duplicate key not detected")
	}
}
