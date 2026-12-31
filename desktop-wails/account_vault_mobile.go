//go:build android || ios

package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

const mobileVaultPrefix = "xcsave-mobile-v1:"

func protectAccountSecret(raw []byte) ([]byte, error) {
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	key := mobileVaultPrefix + hex.EncodeToString(random[:])
	if err := mobileSecureSet(key, base64.StdEncoding.EncodeToString(raw)); err != nil {
		return nil, err
	}
	return []byte(key), nil
}

func unprotectAccountSecret(raw []byte) ([]byte, error) {
	key := string(raw)
	if !strings.HasPrefix(key, mobileVaultPrefix) {
		return nil, errors.New("登录信息未保存在系统安全存储中，请重新登录")
	}
	value, found, err := mobileSecureGet(key)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errors.New("系统安全存储中的登录信息已失效，请重新登录")
	}
	return base64.StdEncoding.DecodeString(value)
}
