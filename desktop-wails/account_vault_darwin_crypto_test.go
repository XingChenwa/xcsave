//go:build darwin && !ios

package main

import (
	"bytes"
	"errors"
	"testing"
)

// Exercise the file and key lifecycle without accessing anyone's keychain.
func TestMacVaultRestartAndTampering(t *testing.T) {
	var stored []byte
	creates := 0
	fake := func() macVault {
		return macVault{
			read: func() ([]byte, error) {
				if stored == nil {
					return nil, errMacKeyMissing
				}
				return bytes.Clone(stored), nil
			},
			add: func(key []byte) error {
				creates++
				stored = bytes.Clone(key)
				return nil
			},
		}
	}
	raw := []byte(`{"token":"test-only-mock-session"}`)
	first, err := fake().protect(raw)
	if err != nil {
		t.Fatal(err)
	}
	second, err := fake().protect(raw)
	if err != nil || creates != 1 || bytes.Equal(first, second) || bytes.Contains(first, raw) {
		t.Fatal("expected one key, distinct sealed files and no plaintext")
	}
	for _, sealed := range [][]byte{first, second} {
		got, err := fake().unprotect(sealed)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatal("saved session failed after restart")
		}
	}
	broken := bytes.Clone(first)
	broken[len(broken)-1] ^= 1
	for _, invalid := range [][]byte{nil, raw, broken, first[:len(first)-1]} {
		if plain, err := fake().unprotect(invalid); err == nil || plain != nil {
			t.Fatal("invalid envelope or legacy plaintext was accepted")
		}
	}
	stored = nil
	if _, err := fake().unprotect(first); !errors.Is(err, errMacKeyMissing) || creates != 1 {
		t.Fatal("loading a file must never replace a missing key")
	}
}

func TestMacVaultFailsClosed(t *testing.T) {
	cancelled := errors.New("cancelled")
	for _, failure := range []struct {
		key                   []byte
		readErr, addErr, want error
	}{
		{nil, cancelled, nil, cancelled},
		{nil, errMacKeyMissing, cancelled, cancelled},
		{[]byte("not a valid key"), nil, nil, errMacKeyInvalid},
	} {
		v := macVault{
			read: func() ([]byte, error) { return failure.key, failure.readErr },
			add: func([]byte) error {
				if failure.addErr == nil {
					t.Fatal("must not replace an inaccessible or malformed key")
				}
				return failure.addErr
			},
		}
		if got, err := v.protect([]byte("sample")); got != nil || !errors.Is(err, failure.want) {
			t.Fatal("keychain failure did not stop persistence")
		}
	}
}

func TestMacVaultFirstWriteRace(t *testing.T) {
	ready := false
	v := macVault{
		read: func() ([]byte, error) {
			if !ready {
				return nil, errMacKeyMissing
			}
			return bytes.Repeat([]byte{1}, macVaultKeySize), nil
		},
		add: func([]byte) error {
			ready = true
			return errMacKeyExists
		},
	}
	file, err := v.protect([]byte("sample"))
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := v.unprotect(file); err != nil || string(plain) != "sample" {
		t.Fatal("did not use key created by the other process")
	}
}
