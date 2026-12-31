//go:build darwin && !ios

package main

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

// Use SecItem directly so no secret passes through a subprocess or argv.
// The default login keychain supports desktop builds without a provisioning
// profile. No iCloud synchronization or shared keychain group is requested.
type macSecurity struct {
	stringCreate func(uintptr, string, uint32) uintptr
	dataCreate   func(uintptr, []byte, int) uintptr
	dataLen      func(uintptr) int
	dataBytes    func(uintptr) *[macVaultKeySize]byte
	dictCreate   func(uintptr, []uintptr, []uintptr, int, uintptr, uintptr) uintptr
	release      func(uintptr)
	find         func(uintptr, *uintptr) int32
	insert       func(uintptr, *uintptr) int32

	keyCallbacks, valueCallbacks uintptr
	class, generic               uintptr
	service, account             uintptr
	returnData, valueData        uintptr
	trueValue                    uintptr
}

var errMacSecurity = errors.New("macOS Keychain is unavailable")

// Only cache the framework bindings. Ask the keychain for the key on each
// operation so the user's access decisions and keychain lock are respected.
var macKeychain = sync.OnceValues(func() (*macSecurity, error) {
	const mode = purego.RTLD_NOW | purego.RTLD_LOCAL
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", mode)
	if err != nil {
		return nil, errMacSecurity
	}
	sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", mode)
	if err != nil {
		return nil, errMacSecurity
	}
	s := new(macSecurity)
	// Exported CFStringRef and CFBooleanRef symbols are addresses of
	// pointers. Use a typed dlsym binding to read them without conversions.
	var symbol func(uintptr, string) *uintptr
	for _, f := range []struct {
		lib  uintptr
		name string
		fn   any
	}{
		{purego.RTLD_DEFAULT, "dlsym", &symbol},
		{cf, "CFStringCreateWithCString", &s.stringCreate},
		{cf, "CFDataCreate", &s.dataCreate},
		{cf, "CFDataGetLength", &s.dataLen},
		{cf, "CFDataGetBytePtr", &s.dataBytes},
		{cf, "CFDictionaryCreate", &s.dictCreate},
		{cf, "CFRelease", &s.release},
		{sec, "SecItemCopyMatching", &s.find},
		{sec, "SecItemAdd", &s.insert},
	} {
		addr, err := purego.Dlsym(f.lib, f.name)
		if err != nil {
			return nil, errMacSecurity
		}
		purego.RegisterFunc(f.fn, addr)
	}
	for name, target := range map[string]*uintptr{
		"kSecClass": &s.class, "kSecClassGenericPassword": &s.generic,
		"kSecAttrService": &s.service, "kSecAttrAccount": &s.account,
		"kSecReturnData": &s.returnData, "kSecValueData": &s.valueData,
	} {
		p := symbol(sec, name)
		if p == nil || *p == 0 {
			return nil, errMacSecurity
		}
		*target = *p
	}
	truth := symbol(cf, "kCFBooleanTrue")
	if truth == nil || *truth == 0 {
		return nil, errMacSecurity
	}
	s.trueValue = *truth
	// These two symbols are structs, not pointers.
	s.keyCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
	if err != nil {
		return nil, errMacSecurity
	}
	s.valueCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
	if err != nil {
		return nil, errMacSecurity
	}
	return s, nil
})

func (s *macSecurity) query(field, value uintptr) (uintptr, error) {
	const utf8 = 0x08000100
	service := s.stringCreate(0, betaProductID+".vault", utf8)
	if service == 0 {
		return 0, errMacSecurity
	}
	defer s.release(service)
	account := s.stringCreate(0, "profile-v1", utf8)
	if account == 0 {
		return 0, errMacSecurity
	}
	defer s.release(account)
	keys := []uintptr{s.class, s.service, s.account, field}
	values := []uintptr{s.generic, service, account, value}
	query := s.dictCreate(0, keys, values, len(keys), s.keyCallbacks, s.valueCallbacks)
	if query == 0 {
		return 0, errMacSecurity
	}
	return query, nil
}

func (s *macSecurity) read() ([]byte, error) {
	query, err := s.query(s.returnData, s.trueValue)
	if err != nil {
		return nil, err
	}
	defer s.release(query)
	var data uintptr
	switch status := s.find(query, &data); status {
	case -25300: // errSecItemNotFound
		return nil, errMacKeyMissing
	case 0:
	default:
		return nil, fmt.Errorf("macOS Keychain read failed (%d)", status)
	}
	if data == 0 {
		return nil, errMacKeyInvalid
	}
	defer s.release(data)
	if s.dataLen(data) != macVaultKeySize {
		return nil, errMacKeyInvalid
	}
	p := s.dataBytes(data)
	if p == nil {
		return nil, errMacKeyInvalid
	}
	return bytes.Clone(p[:]), nil
}

func (s *macSecurity) add(key []byte) error {
	data := s.dataCreate(0, key, len(key))
	if data == 0 {
		return errMacSecurity
	}
	defer s.release(data)
	query, err := s.query(s.valueData, data)
	if err != nil {
		return err
	}
	defer s.release(query)
	switch status := s.insert(query, nil); status {
	case -25299: // errSecDuplicateItem
		return errMacKeyExists
	case 0:
		return nil
	default:
		return fmt.Errorf("macOS Keychain save failed (%d)", status)
	}
}

// Desktop integration tests replace this factory to avoid writing into the
// developer's actual login keychain.
var openMacVault = func() (macVault, error) {
	s, err := macKeychain()
	if err != nil {
		return macVault{}, err
	}
	return macVault{read: s.read, add: s.add}, nil
}

func protectAccountSecret(raw []byte) ([]byte, error) {
	v, err := openMacVault()
	if err != nil {
		return nil, err
	}
	return v.protect(raw)
}

func unprotectAccountSecret(raw []byte) ([]byte, error) {
	v, err := openMacVault()
	if err != nil {
		return nil, err
	}
	return v.unprotect(raw)
}
