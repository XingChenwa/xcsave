package main

import (
	"archive/zip"
	"errors"
	"os"
	"strings"
)

// macUpdateExtension identifies the container for Finder. The downloader
// validates the length and SHA-256 first. It never executes or extracts it.
func macUpdateExtension(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	var marker [4]byte
	if _, err := f.ReadAt(marker[:], 0); err == nil {
		switch string(marker[:]) {
		case "xar!":
			return ".pkg", nil
		case "PK\x03\x04":
			if z, err := zip.NewReader(f, info.Size()); err == nil {
				for _, file := range z.File {
					if file.Mode().IsRegular() && strings.HasSuffix(file.Name, ".app/Contents/MacOS/xcsave") {
						return ".zip", nil
					}
				}
			}
		}
	}
	if info.Size() >= 512 {
		if _, err := f.ReadAt(marker[:], info.Size()-512); err == nil && string(marker[:]) == "koly" {
			return ".dmg", nil
		}
	}
	return "", errors.New("无法识别 macOS 更新包，请检查下载版本")
}
