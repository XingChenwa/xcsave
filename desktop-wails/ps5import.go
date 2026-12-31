package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// buildDecryptImageUploads derives the upload names (disambiguating duplicate
// sdimg_* leaves) and resolves their paths within dir while retaining the
// original leaf names for batch import. This is generic PS5 image bookkeeping;
// game-specific decrypt-batch parsing lives in the module's PS5 adapter.
func buildDecryptImageUploads(dir string, files []ps5DownloadFileRecord) (uploads []garlicJobFile, sourceNames, originalNames []string, err error) {
	imageCount := 0
	for _, file := range files {
		if file.Image {
			imageCount++
		}
	}
	if imageCount == 0 {
		return nil, nil, nil, fmt.Errorf("下载目录中没有可解密的存档镜像")
	}
	duplicates := make(map[string]int)
	for _, file := range files {
		if !file.Image {
			continue
		}
		leaf := ps5UploadSafeLeaf(file.RemotePath)
		duplicates[leaf]++
	}
	index := 0
	for _, file := range files {
		if !file.Image {
			continue
		}
		leaf := ps5UploadSafeLeaf(file.RemotePath)
		name := leaf
		if duplicates[leaf] > 1 {
			name = fmt.Sprintf("sdimg_batch%03d_%s", index, strings.TrimPrefix(leaf, "sdimg_"))
		}
		uploads = append(uploads, garlicJobFile{Name: name, Path: filepath.Join(dir, filepath.FromSlash(file.Local))})
		sourceNames = append(sourceNames, name)
		originalNames = append(originalNames, leaf)
		index++
	}
	return uploads, sourceNames, originalNames, nil
}
