package ps5format

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	ps5ImportMaxFiles = 4096
	ps5ImportMaxBytes = 1 << 30
)

// BuildImportPack turns a decrypted GarlicSaves batch into the editable pack
// layout understood by the GTA VI module/upload diff: image-NNN/<leaf>/<file>.
// ASAV story/profile files are counted and skipped (the Go editor reads JSAV).
func BuildImportPack(batchPath, outputPath string, sourceNames, originalNames []string) (int, error) {
	if len(sourceNames) == 0 || len(sourceNames) != len(originalNames) {
		return 0, fmt.Errorf("解密批次与上传镜像数量不一致")
	}
	reader, err := zip.OpenReader(batchPath)
	if err != nil {
		return 0, fmt.Errorf("无法读取解密批次：%v", err)
	}
	defer reader.Close()
	if len(reader.File) > ps5ImportMaxFiles {
		return 0, fmt.Errorf("解密批次文件过多")
	}
	outputDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return 0, err
	}
	temporary, err := os.CreateTemp(outputDir, ".import-*")
	if err != nil {
		return 0, err
	}
	temporaryName := temporary.Name()
	success := false
	defer func() {
		if !success {
			_ = temporary.Close()
			_ = os.Remove(temporaryName)
		}
	}()
	writer := zip.NewWriter(temporary)
	seen := make(map[string]struct{})
	total := int64(0)
	written := 0
	skipped := 0
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := entry.Name
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) ||
			strings.Contains(name, ":") || entry.Mode()&os.ModeSymlink != 0 {
			return 0, fmt.Errorf("解密批次包含无效路径")
		}
		parts := strings.Split(name, "/")
		for _, part := range parts {
			if part == "" || part == "." || part == ".." {
				return 0, fmt.Errorf("解密批次包含无效路径")
			}
		}
		lowerName := strings.ToLower(name)
		if _, exists := seen[lowerName]; exists {
			return 0, fmt.Errorf("解密批次包含重复文件")
		}
		seen[lowerName] = struct{}{}
		total += int64(entry.UncompressedSize64)
		if total > ps5ImportMaxBytes {
			return 0, fmt.Errorf("解密批次过大")
		}
		root := parts[0]
		index := -1
		for i, source := range sourceNames {
			stripped := strings.TrimPrefix(source, "sdimg_")
			if root == source || root == stripped {
				index = i
				break
			}
		}
		if index < 0 && len(sourceNames) == 1 {
			index = 0
		}
		if index < 0 {
			return 0, fmt.Errorf("解密批次无法映射到已上传的存档镜像")
		}
		stripped := strings.TrimPrefix(sourceNames[index], "sdimg_")
		rootMatched := root == sourceNames[index] || root == stripped
		relative := name
		if rootMatched {
			relative = strings.Join(parts[1:], "/")
		}
		if relative == "" {
			continue
		}
		memberName := fmt.Sprintf("image-%03d/%s/%s", index, originalNames[index], relative)
		source, err := entry.Open()
		if err != nil {
			return 0, fmt.Errorf("无法读取解密批次文件：%v", err)
		}
		prefix := make([]byte, 4)
		prefixLength, prefixErr := io.ReadFull(source, prefix)
		if prefixErr != nil && prefixErr != io.EOF && prefixErr != io.ErrUnexpectedEOF {
			_ = source.Close()
			return 0, fmt.Errorf("无法读取解密批次文件：%v", prefixErr)
		}
		if prefixLength == 4 && string(prefix) == "ASAV" {
			skipped++
			_ = source.Close()
			continue
		}
		header := &zip.FileHeader{
			Name:     memberName,
			Method:   zip.Deflate,
			Modified: entry.Modified,
		}
		target, err := writer.CreateHeader(header)
		if err != nil {
			_ = source.Close()
			return 0, err
		}
		if prefixLength > 0 {
			if _, err := target.Write(prefix[:prefixLength]); err != nil {
				_ = source.Close()
				return 0, fmt.Errorf("无法写入导入存档包：%v", err)
			}
		}
		if _, err := io.Copy(target, source); err != nil {
			_ = source.Close()
			return 0, fmt.Errorf("无法写入导入存档包：%v", err)
		}
		_ = source.Close()
		written++
	}
	if written == 0 {
		return 0, fmt.Errorf("解密批次为空")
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
	return skipped, nil
}

// CountASAVBatchEntries reports how many ASAV files a decrypted batch contains.
func CountASAVBatchEntries(batchPath string) (int, error) {
	reader, err := zip.OpenReader(batchPath)
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	count := 0
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			return 0, err
		}
		var prefix [4]byte
		length, readErr := io.ReadFull(file, prefix[:])
		_ = file.Close()
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			return 0, readErr
		}
		if length == 4 && string(prefix[:]) == "ASAV" {
			count++
		}
	}
	return count, nil
}
