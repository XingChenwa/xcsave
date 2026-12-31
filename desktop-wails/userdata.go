package main

import (
	"os"
	"path/filepath"
	"strings"
)

// Use a dedicated profile even if a previous build wrote files directly
// under the product ID. Never probe, merge, rename or clean other profiles.
func accountDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("XCSAVE_DATA_DIR")); dir != "" {
		return dir
	}
	if dir := mobileStoragePath(); dir != "" {
		return filepath.Join(dir, "profile")
	}
	parent, err := os.UserConfigDir()
	if err != nil || parent == "" {
		parent = os.TempDir()
	}
	return filepath.Join(parent, betaProductID, "profile")
}

// The executable name is shared with earlier Windows clients. Letting
// WebView2 pick its default would also share cookies and local storage.
func webviewDataDir() string {
	return filepath.Join(accountDataDir(), "webview")
}
