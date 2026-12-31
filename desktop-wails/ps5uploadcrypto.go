package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"xcsavebeta/ps5"
)

type ps5UploadEncryptedImage struct {
	Index  int
	Path   string
	Size   int64
	SHA256 string
}

type ps5UploadPreparedFile struct {
	Record     ps5DownloadFileRecord
	EntryID    int64
	ImageIndex int
	Path       string
	Size       int64
	SHA256     string
	Header     []byte
}

func validatePS5UploadZipName(name string) ([]string, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) ||
		strings.Contains(name, ":") || strings.ContainsAny(name, "\x00") {
		return nil, fmt.Errorf("存档包含无效路径")
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, fmt.Errorf("存档包含无效路径")
		}
	}
	return parts, nil
}

func sha256PS5UploadFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func stagePS5UploadEncryptedImage(resultPath, targetPath string) (int64, string, error) {
	reader, err := zip.OpenReader(resultPath)
	if err != nil {
		return 0, "", fmt.Errorf("存档服务返回的加密结果不是有效的 ZIP：%v", err)
	}
	defer reader.Close()
	var file *zip.File
	count := 0
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			return 0, "", fmt.Errorf("存档服务加密结果包含符号链接")
		}
		if _, err := validatePS5UploadZipName(entry.Name); err != nil {
			return 0, "", fmt.Errorf("存档服务加密结果路径无效")
		}
		count++
		if count > 1 {
			return 0, "", fmt.Errorf("存档服务加密结果必须只包含一个存档镜像")
		}
		file = entry
	}
	if file == nil {
		return 0, "", fmt.Errorf("存档服务加密结果为空")
	}
	if int64(file.UncompressedSize64) < ps5UploadMinEncryptedLen ||
		int64(file.UncompressedSize64) > ps5UploadMaxImageBytes {
		return 0, "", fmt.Errorf("存档服务返回的加密镜像大小无效")
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		return 0, "", err
	}
	temporary, err := os.CreateTemp(filepath.Dir(targetPath), ".xcsave-image-*")
	if err != nil {
		return 0, "", err
	}
	temporaryName := temporary.Name()
	success := false
	defer func() {
		_ = temporary.Close()
		if !success {
			_ = os.Remove(temporaryName)
		}
	}()
	stream, err := file.Open()
	if err != nil {
		return 0, "", err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(stream, ps5UploadMaxImageBytes+1))
	_ = stream.Close()
	if copyErr != nil {
		return 0, "", fmt.Errorf("无法写入加密后的存档镜像：%v", copyErr)
	}
	if written > ps5UploadMaxImageBytes {
		return 0, "", fmt.Errorf("加密后的存档镜像过大")
	}
	if written != int64(file.UncompressedSize64) {
		return 0, "", fmt.Errorf("加密后的存档镜像大小不一致")
	}
	if written < ps5UploadMinEncryptedLen {
		return 0, "", fmt.Errorf("加密后的存档镜像过小")
	}
	if err := temporary.Sync(); err != nil {
		return 0, "", err
	}
	if err := temporary.Close(); err != nil {
		return 0, "", err
	}
	if err := os.Chmod(temporaryName, 0o600); err != nil {
		return 0, "", err
	}
	if err := os.Rename(temporaryName, targetPath); err != nil {
		return 0, "", err
	}
	success = true
	return written, hex.EncodeToString(hash.Sum(nil)), nil
}

func preparePS5UploadFiles(linkage ps5UploadLinkage, changed map[int]ps5UploadChangedImage, encrypted map[int]ps5UploadEncryptedImage) ([]ps5UploadPreparedFile, ps5UploadTotals, error) {
	for index := range changed {
		if _, exists := encrypted[index]; !exists {
			return nil, ps5UploadTotals{}, fmt.Errorf("修改的镜像尚未重新加密：image-%03d", index)
		}
	}
	for index := range encrypted {
		if _, exists := changed[index]; !exists {
			return nil, ps5UploadTotals{}, fmt.Errorf("加密结果包含未修改的镜像：image-%03d", index)
		}
	}
	entryTitle := make(map[int64]string)
	for _, entry := range linkage.Record.Entries {
		entryTitle[entry.ID] = strings.ToUpper(strings.TrimSpace(entry.TitleID))
	}
	prepared := make([]ps5UploadPreparedFile, 0, len(linkage.Record.Files))
	totals := ps5UploadTotals{EntrySizes: make(map[int64]int64), TitleSizes: make(map[string]int64)}
	seenEncrypted := make(map[int]bool)
	for _, file := range linkage.Record.Files {
		rawPath, ok := safePS5UploadJoin(linkage.DownloadDir, file.Local)
		if !ok {
			return nil, ps5UploadTotals{}, fmt.Errorf("下载记录中的文件路径无效")
		}
		imageIndex := -1
		if linkage.Record.editableImage(file) {
			index, exists := linkage.ImageIndex[file.Local]
			if !exists {
				return nil, ps5UploadTotals{}, fmt.Errorf("下载记录中的存档镜像序号无效")
			}
			imageIndex = index
		}
		header, err := decodePS5UploadFileHeader(file.Header, file.EntryID, file.Size, false)
		if err != nil {
			return nil, ps5UploadTotals{}, fmt.Errorf("下载记录的文件头损坏：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		servingPath := rawPath
		size := file.Size
		sha := strings.ToLower(file.SHA256)
		if imageIndex >= 0 {
			if _, isChanged := changed[imageIndex]; isChanged {
				output, exists := encrypted[imageIndex]
				if !exists {
					return nil, ps5UploadTotals{}, fmt.Errorf("修改的镜像尚未重新加密：image-%03d", imageIndex)
				}
				if output.Index != imageIndex || !ps5UploadSHA256RE.MatchString(strings.ToLower(output.SHA256)) {
					return nil, ps5UploadTotals{}, fmt.Errorf("加密镜像信息无效：image-%03d", imageIndex)
				}
				info, statErr := os.Stat(output.Path)
				if statErr != nil || info.IsDir() || info.Size() != output.Size {
					return nil, ps5UploadTotals{}, fmt.Errorf("加密镜像缺失或大小不一致：image-%03d", imageIndex)
				}
				actual, hashErr := sha256PS5UploadFile(output.Path)
				if hashErr != nil || actual != strings.ToLower(output.SHA256) {
					return nil, ps5UploadTotals{}, fmt.Errorf("加密镜像校验失败：image-%03d", imageIndex)
				}
				servingPath = output.Path
				size = output.Size
				sha = strings.ToLower(output.SHA256)
				binary.LittleEndian.PutUint64(header[240:248], uint64(size))
				seenEncrypted[imageIndex] = true
			}
		}
		if header[274] != 0 ||
			binary.LittleEndian.Uint32(header[0:4]) != 0x35504647 ||
			binary.LittleEndian.Uint32(header[4:8]) != uint32(file.EntryID) ||
			binary.LittleEndian.Uint64(header[240:248]) != uint64(size) {
			return nil, ps5UploadTotals{}, fmt.Errorf("上传文件头无效：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		info, err := os.Stat(servingPath)
		if err != nil || info.IsDir() || info.Size() != size {
			return nil, ps5UploadTotals{}, fmt.Errorf("待上传文件缺失或大小不一致：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		prepared = append(prepared, ps5UploadPreparedFile{
			Record:     file,
			EntryID:    file.EntryID,
			ImageIndex: imageIndex,
			Path:       servingPath,
			Size:       size,
			SHA256:     sha,
			Header:     header,
		})
		totals.EntrySizes[file.EntryID] += size
		totals.TitleSizes[entryTitle[file.EntryID]] += size
	}
	for index := range changed {
		if !seenEncrypted[index] {
			return nil, ps5UploadTotals{}, fmt.Errorf("找不到修改镜像 %s 对应的下载文件", changed[index].Prefix)
		}
	}
	for _, entry := range linkage.Record.Entries {
		if totals.EntrySizes[entry.ID] <= 0 {
			return nil, ps5UploadTotals{}, fmt.Errorf("存档条目缺少文件：%s", entry.TitleID)
		}
	}
	return prepared, totals, nil
}

func ps5UploadSafeLeaf(name string) string {
	clean := strings.ReplaceAll(name, `\`, "/")
	if index := strings.LastIndex(clean, "/"); index >= 0 {
		clean = clean[index+1:]
	}
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "save.dat"
	}
	return clean
}

func ps5UploadSlotMatches(pattern, leaf string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return true
	}
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}
	return matcher.MatchString(leaf)
}

func buildPS5UploadSourcePayload(linkage ps5UploadLinkage, prepared []ps5UploadPreparedFile, metadata []byte) (ps5.UploadSourcePayload, error) {
	if len(metadata) == 0 {
		return ps5.UploadSourcePayload{}, fmt.Errorf("上传 metadata 为空")
	}
	byEntry := make(map[int64][]ps5UploadPreparedFile)
	for _, file := range prepared {
		byEntry[file.EntryID] = append(byEntry[file.EntryID], file)
	}
	payload := ps5.UploadSourcePayload{
		Metadata:   append([]byte(nil), metadata...),
		Entries:    make(map[uint32]ps5.UploadSourceEntry, len(linkage.Record.Entries)),
		Registries: make(map[uint32][]byte, len(linkage.Registries)),
		Logins:     make(map[uint32]string, len(linkage.Logins)),
	}
	for userID, value := range linkage.Registries {
		payload.Registries[userID] = append([]byte(nil), value...)
	}
	for userID, login := range linkage.Logins {
		payload.Logins[userID] = login
	}
	for _, entry := range linkage.Record.Entries {
		if entry.ID <= 0 || entry.ID > 4294967295 {
			return ps5.UploadSourcePayload{}, fmt.Errorf("存档条目编号无效")
		}
		finalHeader, exists := linkage.FinalHeaders[entry.ID]
		if !exists || len(finalHeader) != ps5UploadFileHeaderSize {
			return ps5.UploadSourcePayload{}, fmt.Errorf("存档条目缺少结束文件头：%s", entry.TitleID)
		}
		files := byEntry[entry.ID]
		if len(files) == 0 {
			return ps5.UploadSourcePayload{}, fmt.Errorf("存档条目没有文件：%s", entry.TitleID)
		}
		seenNames := make(map[string]struct{})
		sourceFiles := make([]ps5.UploadSourceFile, 0, len(files))
		for _, file := range files {
			name := strings.TrimSpace(file.Record.RemotePath)
			if name == "" {
				return ps5.UploadSourcePayload{}, fmt.Errorf("上传文件缺少远程路径")
			}
			if _, duplicate := seenNames[name]; duplicate {
				return ps5.UploadSourcePayload{}, fmt.Errorf("上传条目包含重复文件")
			}
			seenNames[name] = struct{}{}
			if len(file.Header) != ps5UploadFileHeaderSize ||
				binary.LittleEndian.Uint64(file.Header[240:248]) != uint64(file.Size) {
				return ps5.UploadSourcePayload{}, fmt.Errorf("上传文件头与大小不一致")
			}
			sourceFiles = append(sourceFiles, ps5.UploadSourceFile{
				Name:   name,
				Header: append([]byte(nil), file.Header...),
				Path:   file.Path,
				Size:   file.Size,
			})
		}
		payload.Entries[uint32(entry.ID)] = ps5.UploadSourceEntry{
			Files:       sourceFiles,
			FinalHeader: append([]byte(nil), finalHeader...),
		}
	}
	return payload, nil
}
