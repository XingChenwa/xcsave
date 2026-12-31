package ps5format

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	ps5UploadMaxPackFiles  = 4096
	ps5UploadMaxPackBytes  = int64(1 << 30)
	ps5UploadMaxImageBytes = int64(512 * 1024 * 1024)
)

// Workspace is the console upload staging archive extracted from an edited
// GTA VI save pack. Account is the raw ACCOUNT_ID from sce_sys/param.sfo; the
// module has already checked it against the expected download account.
type Workspace struct {
	Path       string
	Account    string
	SHA256     string
	StoryFiles []string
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

// BuildUploadWorkspace extracts one changed savedata image from the edited pack
// into the workspace format expected by the GarlicSaves encryption service.
// GTA VI stories must be JSAV, chives.dat/param.sfo are kept as-is, and the SFO
// account must match expectedAccount when one is supplied.
func BuildUploadWorkspace(editedPackPath, prefix, leaf, outputPath, expectedAccount string) (Workspace, error) {
	reader, err := zip.OpenReader(editedPackPath)
	if err != nil {
		return Workspace{}, fmt.Errorf("无法读取编辑后的存档包：%v", err)
	}
	defer reader.Close()
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		return Workspace{}, err
	}
	temporary, err := os.CreateTemp(filepath.Dir(outputPath), ".xcsave-workspace-*")
	if err != nil {
		return Workspace{}, err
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
	var (
		sfo          []byte
		stories      []string
		selected     int
		totalWritten int64
	)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			return Workspace{}, fmt.Errorf("编辑后的存档包含不支持的符号链接")
		}
		parts, err := validatePS5UploadZipName(entry.Name)
		if err != nil {
			return Workspace{}, err
		}
		if len(parts) < 2 || parts[0] != prefix {
			continue
		}
		if parts[1] != leaf {
			return Workspace{}, fmt.Errorf("存档镜像目录与下载记录不一致：%s", prefix)
		}
		if len(parts) < 3 {
			return Workspace{}, fmt.Errorf("存档镜像目录结构无效：%s", prefix)
		}
		relative := strings.Join(parts[2:], "/")
		stream, err := entry.Open()
		if err != nil {
			return Workspace{}, fmt.Errorf("无法读取编辑后的存档成员：%s", relative)
		}
		header := &zip.FileHeader{
			Name:     leaf + "/" + relative,
			Method:   zip.Deflate,
			Modified: entry.Modified,
		}
		target, err := writer.CreateHeader(header)
		if err != nil {
			_ = stream.Close()
			return Workspace{}, err
		}
		leafName := parts[len(parts)-1]
		if asavStoryLeafPattern.MatchString(leafName) {
			buffered := bufio.NewReader(stream)
			filePrefix, _ := buffered.Peek(4)
			if bytes.Equal(filePrefix, []byte("ASAV")) {
				_ = stream.Close()
				return Workspace{}, fmt.Errorf("当前版本的 Go 引擎不重新加密 ASAV 存档（%s）", leafName)
			}
			stories = append(stories, leafName)
			if _, err := io.Copy(target, buffered); err != nil {
				_ = stream.Close()
				return Workspace{}, fmt.Errorf("无法写入上传工作区：%s", relative)
			}
		} else if strings.EqualFold(relative, "sce_sys/param.sfo") {
			if sfo != nil {
				_ = stream.Close()
				return Workspace{}, fmt.Errorf("存档镜像包含多个 param.sfo")
			}
			raw, err := io.ReadAll(io.LimitReader(stream, 1<<20))
			if err != nil {
				_ = stream.Close()
				return Workspace{}, fmt.Errorf("无法读取账号信息：%s", relative)
			}
			sfo = raw
			if _, err := target.Write(raw); err != nil {
				_ = stream.Close()
				return Workspace{}, err
			}
		} else {
			if _, err := io.Copy(target, stream); err != nil {
				_ = stream.Close()
				return Workspace{}, fmt.Errorf("无法写入上传工作区：%s", relative)
			}
		}
		_ = stream.Close()
		selected++
		totalWritten += int64(entry.UncompressedSize64)
		if totalWritten > ps5UploadMaxImageBytes {
			return Workspace{}, fmt.Errorf("上传工作区过大")
		}
	}
	if selected == 0 {
		return Workspace{}, fmt.Errorf("编辑后的存档中找不到镜像 %s", prefix)
	}
	if len(stories) == 0 {
		return Workspace{}, fmt.Errorf("存档镜像中没有可重新加密的 JSAV 文件：%s", leaf)
	}
	if len(sfo) == 0 {
		return Workspace{}, fmt.Errorf("存档镜像缺少账号信息（sce_sys/param.sfo）")
	}
	if err := writer.Close(); err != nil {
		return Workspace{}, err
	}
	if err := temporary.Close(); err != nil {
		return Workspace{}, err
	}
	account, err := parsePS5UploadSFOAccount(sfo)
	if err != nil {
		return Workspace{}, fmt.Errorf("无法读取存档账号：%v", err)
	}
	if expectedAccount != "" && !ps5UploadAccountMatches(account, expectedAccount) {
		return Workspace{}, fmt.Errorf("存档账号与下载记录不一致")
	}
	if err := os.Chmod(temporaryName, 0o600); err != nil {
		return Workspace{}, err
	}
	if err := os.Rename(temporaryName, outputPath); err != nil {
		return Workspace{}, err
	}
	success = true
	hash, err := sha256PS5UploadFile(outputPath)
	if err != nil {
		return Workspace{}, err
	}
	sort.Strings(stories)
	return Workspace{
		Path:       outputPath,
		Account:    account,
		SHA256:     hash,
		StoryFiles: stories,
	}, nil
}

func parsePS5UploadSFOAccount(raw []byte) (string, error) {
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(raw[at : at+4]) }
	if len(raw) < 20 || u32(0) != 0x46535000 {
		return "", fmt.Errorf("param.sfo 标识无效")
	}
	keys, data, count := int(u32(8)), int(u32(12)), int(u32(16))
	if count > 1024 || 20+count*16 > keys || keys >= data || data > len(raw) {
		return "", fmt.Errorf("param.sfo 结构无效")
	}
	account := ""
	for index := 0; index < count; index++ {
		at := 20 + index*16
		nameStart := keys + int(binary.LittleEndian.Uint16(raw[at:at+2]))
		length := int(u32(at + 4))
		capacity := int(u32(at + 8))
		start := data + int(u32(at+12))
		if nameStart < 0 || nameStart >= data || nameStart >= len(raw) {
			return "", fmt.Errorf("param.sfo 字段名无效")
		}
		endOffset := bytes.IndexByte(raw[nameStart:data], 0)
		if endOffset < 0 {
			return "", fmt.Errorf("param.sfo 字段名无效")
		}
		name := string(raw[nameStart : nameStart+endOffset])
		if length > capacity || start < 0 || start > len(raw) || capacity > len(raw)-start {
			return "", fmt.Errorf("param.sfo 字段大小无效")
		}
		if name == "ACCOUNT_ID" {
			if length != 8 || account != "" {
				return "", fmt.Errorf("param.sfo 中缺少有效的 ACCOUNT_ID")
			}
			account = hex.EncodeToString(raw[start : start+8])
		}
	}
	if account == "" || account == "0000000000000000" {
		return "", fmt.Errorf("param.sfo 中缺少有效的 ACCOUNT_ID")
	}
	return account, nil
}

func reversePS5UploadAccount(account string) string {
	raw, err := hex.DecodeString(account)
	if err != nil || len(raw) != 8 {
		return ""
	}
	for left, right := 0, len(raw)-1; left < right; left, right = left+1, right-1 {
		raw[left], raw[right] = raw[right], raw[left]
	}
	return hex.EncodeToString(raw)
}

func ps5UploadAccountMatches(sfoAccount, metadataAccount string) bool {
	return sfoAccount == metadataAccount || reversePS5UploadAccount(sfoAccount) == metadataAccount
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
