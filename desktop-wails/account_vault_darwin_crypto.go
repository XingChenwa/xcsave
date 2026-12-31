//go:build darwin && !ios

package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

// Store a single random key in the login keychain. Each account or receipt
// remains an independent, authenticated file with its own random nonce.
const (
	macVaultKeySize = 32
	macVaultHeader  = "xcsave-keychain-v1\x00"
)

var (
	errMacKeyMissing = errors.New("xcsave keychain item not found")
	errMacKeyExists  = errors.New("xcsave keychain item already exists")
	errMacKeyInvalid = errors.New("invalid xcsave keychain item")
	errMacEnvelope   = errors.New("invalid macOS account file, please sign in again")
)

type macVault struct {
	// read returns an owned copy. add must not replace an existing item.
	read func() ([]byte, error)
	add  func([]byte) error
}

func (v macVault) cipher(create bool) (cipher.AEAD, error) {
	key, err := v.read()
	if create && errors.Is(err, errMacKeyMissing) {
		key = make([]byte, macVaultKeySize)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		err = v.add(key)
		if errors.Is(err, errMacKeyExists) {
			// Another process won the first-write race. Use its key.
			clear(key)
			key, err = v.read()
		}
	}
	defer clear(key)
	if err != nil {
		return nil, err
	}
	if len(key) != macVaultKeySize {
		return nil, errMacKeyInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (v macVault) protect(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errMacEnvelope
	}
	aead, err := v.cipher(true)
	if err != nil {
		return nil, err
	}
	header := []byte(macVaultHeader)
	return aead.Seal(header, nil, raw, header), nil
}

func (v macVault) unprotect(sealed []byte) ([]byte, error) {
	// Do not silently import plaintext from older development builds.
	body, ok := bytes.CutPrefix(sealed, []byte(macVaultHeader))
	if !ok || len(body) == 0 {
		return nil, errMacEnvelope
	}
	aead, err := v.cipher(false)
	if err != nil {
		return nil, err
	}
	raw, err := aead.Open(nil, nil, body, []byte(macVaultHeader))
	if err != nil || len(raw) == 0 {
		return nil, errMacEnvelope
	}
	return raw, nil
}
