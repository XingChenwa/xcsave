package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"xcsave/modulehub"
)

var (
	storeThemeKey     = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
	errThemeNetwork   = errors.New("themeNetwork")
	errThemeIntegrity = errors.New("themeIntegrity")
)

// All store resources use immutable release keys on the configured hub. Never
// accept a download URL, redirect or local path from a third-party manifest.
func (d *Desktop) themeResource(path string, limit int, timeout time.Duration) ([]byte, error) {
	client := &http.Client{Transport: modulehub.ServiceTransport(nil), Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	base := d.ModuleStoreSettings().URL
	req, err := http.NewRequest(http.MethodGet, modulehub.APIBase(base)+"/themes"+path, nil)
	if err != nil {
		return nil, errThemeNetwork
	}
	auth := ""
	if strings.HasSuffix(path, "/download") {
		auth = d.accountAuthorization()
		if auth == "" {
			return nil, errors.New("下载主题前请先登录 xcsave")
		}
		if strings.TrimRight(base, "/") != strings.TrimRight(d.account.baseURL, "/") {
			return nil, errThemeNetwork
		}
		req.Header.Set("Authorization", auth)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errThemeNetwork
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized && auth != "" {
		d.expireAuthorization(auth)
		return nil, errors.New("登录已过期，请重新登录")
	}
	if res.StatusCode != http.StatusOK {
		return nil, errThemeNetwork
	}
	if res.ContentLength > int64(limit) {
		return nil, errThemeIntegrity
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(data) == 0 || len(data) > limit {
		return nil, errThemeIntegrity
	}
	return data, nil
}

func (d *Desktop) ThemeStoreCatalog() (string, error) {
	data, err := d.themeResource("", 3<<20, 8*time.Second)
	if err != nil {
		return "", err
	}
	if !json.Valid(data) {
		return "", errThemeIntegrity
	}
	return string(data), nil
}

func (d *Desktop) ThemeStoreCover(key string) (string, error) {
	if !storeThemeKey.MatchString(key) {
		return "", errThemeIntegrity
	}
	data, err := d.themeResource("/"+key+"/cover", themeImageLimit, 12*time.Second)
	if err != nil {
		return "", err
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/jpeg", "image/webp", "image/png":
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
	}
	return "", errThemeImage
}

func (d *Desktop) ThemeStorePackage(key, digest string, size int, format string) (string, error) {
	if !storeThemeKey.MatchString(key) || len(digest) != 64 || size <= 0 || size > themeArchiveLimit ||
		(format != "zip" && format != "json") || (format == "json" && size > themeManifestLimit) {
		return "", errThemeIntegrity
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", errThemeIntegrity
	}
	data, err := d.themeResource("/"+key+"/download", size, 45*time.Second)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	if len(data) != size || !strings.EqualFold(hex.EncodeToString(sum[:]), digest) {
		return "", errThemeIntegrity
	}
	if format == "zip" {
		return decodeThemePackage(data)
	}
	source := strings.TrimPrefix(string(data), "\uFEFF")
	if err := checkThemeSource(source); err != nil {
		return "", err
	}
	result, err := json.Marshal(themeArchive{Source: source, Assets: map[string]string{}})
	return string(result), err
}
