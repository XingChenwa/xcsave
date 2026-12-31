package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// buildEncryptedImageArchive packs the downloaded PS5 save images into one
// flat, deflated ZIP. Both save services accept a save ZIP directly, and
// their batch results keep each inner image name as the top-level
// folder. The names passed here are the same names later used to map that
// result back to the original images.
func buildEncryptedImageArchive(outputPath string, uploads []garlicJobFile) (int64, error) {
	if len(uploads) == 0 {
		return 0, fmt.Errorf("没有可打包的存档镜像")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return 0, err
	}
	temporary, err := os.CreateTemp(filepath.Dir(outputPath), ".encrypted-images-*")
	if err != nil {
		return 0, err
	}
	temporaryName := temporary.Name()
	success := false
	defer func() {
		_ = temporary.Close()
		if !success {
			_ = os.Remove(temporaryName)
		}
	}()
	writer := zip.NewWriter(temporary)
	seen := make(map[string]struct{}, len(uploads))
	for _, upload := range uploads {
		name := strings.TrimSpace(upload.Name)
		if name == "" || name == "." || name == ".." ||
			strings.ContainsAny(name, `/\`) || strings.Contains(name, ":") {
			return 0, fmt.Errorf("存档镜像名无效")
		}
		if _, exists := seen[name]; exists {
			return 0, fmt.Errorf("存档镜像名重复：%s", name)
		}
		seen[name] = struct{}{}
		info, err := os.Stat(upload.Path)
		if err != nil || info.IsDir() {
			return 0, fmt.Errorf("无法读取存档镜像：%s", name)
		}
		source, err := os.Open(upload.Path)
		if err != nil {
			return 0, fmt.Errorf("无法读取存档镜像：%s", name)
		}
		header := &zip.FileHeader{
			Name:     name,
			Method:   zip.Deflate,
			Modified: info.ModTime(),
		}
		target, createErr := writer.CreateHeader(header)
		if createErr != nil {
			_ = source.Close()
			return 0, createErr
		}
		if _, copyErr := io.Copy(target, source); copyErr != nil {
			_ = source.Close()
			return 0, fmt.Errorf("无法打包存档镜像：%s", name)
		}
		_ = source.Close()
	}
	if err := writer.Close(); err != nil {
		return 0, err
	}
	if err := temporary.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(temporaryName, outputPath); err != nil {
		return 0, err
	}
	success = true
	info, err := os.Stat(outputPath)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
