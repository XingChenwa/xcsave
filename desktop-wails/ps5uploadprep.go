package main

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite"

	"xcsavebeta/gamemodule"
)

const (
	ps5UploadFileHeaderSize  = 1304
	ps5UploadMaxPackFiles    = 4096
	ps5UploadMaxPackBytes    = int64(1 << 30)
	ps5UploadMaxImageBytes   = int64(512 * 1024 * 1024)
	ps5UploadMinEncryptedLen = int64(0x1000)
)

var (
	ps5UploadImagePrefixRE = regexp.MustCompile(`^image-(\d{3})$`)
	ps5UploadHostIDRE      = regexp.MustCompile(`^[0-9a-f]{12}$`)
	ps5UploadFirmwareRE    = regexp.MustCompile(`^[0-9a-f]{8}$`)
	ps5UploadOwnerRE       = regexp.MustCompile(`^[0-9a-f]{8}$`)
	ps5UploadAccountRE     = regexp.MustCompile(`^[0-9a-f]{16}$`)
	ps5UploadSHA256RE      = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// PS5UploadPreview is the read-only summary shown before any encryption or
// console connection. The user must explicitly confirm this summary before the
// upload can start.
type PS5UploadPreview struct {
	Provider          string                  `json:"provider"`
	PackPath          string                  `json:"packPath"`
	ModuleID          string                  `json:"moduleId,omitempty"`
	DownloadDir       string                  `json:"downloadDir"`
	BackupPath        string                  `json:"backupPath"`
	Host              string                  `json:"host"`
	HostID            string                  `json:"hostId"`
	Firmware          string                  `json:"firmware"`
	Name              string                  `json:"name,omitempty"`
	Owner             string                  `json:"owner"`
	OwnerName         string                  `json:"ownerName,omitempty"`
	Entries           []PS5UploadPreviewItem  `json:"entries"`
	ChangedImages     []PS5UploadPreviewImage `json:"changedImages"`
	ChangedSlots      []string                `json:"changedSlots"`
	TotalImages       int                     `json:"totalImages"`
	TotalFiles        int                     `json:"totalFiles"`
	TotalBytes        int64                   `json:"totalBytes"`
	BackupVerified    bool                    `json:"backupVerified"`
	DirectImport      bool                    `json:"directImport,omitempty"`
	ConfirmationToken string                  `json:"confirmationToken"`
	EditedHash        string                  `json:"-"`
}

type PS5UploadPreviewItem struct {
	ID        int64  `json:"id"`
	TitleID   string `json:"titleId"`
	TitleName string `json:"titleName,omitempty"`
	FileCount int    `json:"fileCount"`
	Size      int64  `json:"size"`
}

type PS5UploadPreviewImage struct {
	Index        int      `json:"index"`
	Prefix       string   `json:"prefix"`
	Name         string   `json:"name"`
	RemotePath   string   `json:"remotePath"`
	Size         int64    `json:"size"`
	ChangedSlots []string `json:"changedSlots,omitempty"`
}

type ps5UploadImageLink struct {
	Index   int
	Prefix  string
	File    ps5DownloadFileRecord
	Leaf    string
	RawPath string
	Header  []byte
}

type ps5UploadLinkage struct {
	PackPath     string
	DownloadDir  string
	RecordPath   string
	MetadataPath string
	WorkspaceDir string
	Record       ps5DownloadRecord
	Images       []ps5UploadImageLink
	ImageIndex   map[string]int
	FinalHeaders map[int64][]byte
	Registries   map[uint32][]byte
	Logins       map[uint32]string
	Account      string
}

type ps5UploadChangedImage struct {
	Index          int
	Prefix         string
	Leaf           string
	SlotPattern    string
	RemotePath     string
	RawPath        string
	Header         []byte
	OriginalSize   int64
	ChangedMembers []string
	ChangedSlots   []string
}

type ps5UploadPackImage struct {
	Leaf      string
	Files     map[string]string
	Encodings map[string]string
}

// loadPS5UploadLinkage verifies that packPath belongs to a completed console
// download, that the original encrypted backups are intact, and that a matching
// console metadata.db is retained next to the download.
func loadPS5UploadLinkage(packPath, dataDir string) (ps5UploadLinkage, error) {
	packPath = strings.TrimSpace(packPath)
	if packPath == "" {
		return ps5UploadLinkage{}, fmt.Errorf("尚未打开要传回的存档")
	}
	absolute, workspaceDir, err := normalizePS5PackInput(packPath)
	if err != nil {
		return ps5UploadLinkage{}, err
	}
	if !strings.EqualFold(filepath.Base(absolute), "imported.zip") ||
		!strings.EqualFold(filepath.Base(filepath.Dir(absolute)), "local") {
		return ps5UploadLinkage{}, fmt.Errorf("只能传回从 PS5 导入的存档包")
	}
	downloadDir := filepath.Dir(filepath.Dir(absolute))
	recordPath := filepath.Join(downloadDir, "download.json")
	raw, err := os.ReadFile(recordPath)
	if err != nil {
		return ps5UploadLinkage{}, fmt.Errorf("找不到这台 PS5 的下载记录，无法安全传回")
	}
	var record ps5DownloadRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录损坏，无法安全传回：%v", err)
	}
	if record.LocalOnly {
		return ps5UploadLinkage{}, fmt.Errorf("本地导入没有关联主机。请选择「导入到自己的 PS5」，连接主机并选择目标用户后再传回")
	}
	if record.DirectImport {
		record.Raw = true
	}
	linkage, err := validatePS5UploadRecord(packPath, absolute, downloadDir, recordPath, record)
	if err != nil {
		return ps5UploadLinkage{}, err
	}
	targetAccount := ""
	if workspaceDir != "" {
		if manifest, e := readRawWorkspaceManifest(workspaceDir); e == nil {
			targetAccount = manifest.TargetAccount
		}
	}
	metadataPath, account, err := resolvePS5UploadMetadata(dataDir, downloadDir, record, targetAccount)
	if err != nil {
		return ps5UploadLinkage{}, err
	}
	linkage.MetadataPath = metadataPath
	linkage.Account = account
	linkage.WorkspaceDir = workspaceDir
	// A legacy record keeps its old moduleId. Both preview and final upload
	// must use the edited files, never the retired built-in adapter.
	if workspaceDir != "" && fileExists(filepath.Join(workspaceDir, rawWorkspaceManifestName)) {
		linkage.Record.Raw = true
	}
	linkage.Logins = readPS5UploadLogins(metadataPath, record)
	return linkage, nil
}

// normalizePS5PackInput resolves a pack path, download directory or Raw
// workspace path into the canonical local/imported.zip plus (for Raw records)
// the workspace directory.
func normalizePS5PackInput(input string) (packPath, workspaceDir string, err error) {
	if workspace, pack, resolveErr := resolveRawWorkspacePaths(input); resolveErr == nil {
		return pack, workspace, nil
	}
	absolute, absErr := filepath.Abs(strings.TrimSpace(input))
	if absErr != nil {
		return "", "", absErr
	}
	absolute = filepath.Clean(absolute)
	if info, statErr := os.Stat(absolute); statErr == nil && info.IsDir() {
		candidate := filepath.Join(absolute, "local", "imported.zip")
		if candidateInfo, candidateErr := os.Stat(candidate); candidateErr == nil && !candidateInfo.IsDir() {
			return candidate, "", nil
		}
		return "", "", fmt.Errorf("找不到导入包：%s", absolute)
	}
	return absolute, "", nil
}

func validatePS5UploadRecord(requestedPack, packPath, downloadDir, recordPath string, record ps5DownloadRecord) (ps5UploadLinkage, error) {
	info, err := os.Stat(packPath)
	if err != nil || info.IsDir() {
		return ps5UploadLinkage{}, fmt.Errorf("导入存档包不存在")
	}
	if record.Schema < 1 {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录版本不受支持")
	}
	if net.ParseIP(strings.TrimSpace(record.Host)) == nil || net.ParseIP(strings.TrimSpace(record.Host)).To4() == nil {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录中的 PS5 地址无效")
	}
	record.Host = strings.TrimSpace(record.Host)
	record.HostID = strings.ToLower(strings.TrimSpace(record.HostID))
	record.Firmware = strings.ToLower(strings.TrimSpace(record.Firmware))
	record.Owner = strings.ToLower(strings.TrimSpace(record.Owner))
	if !ps5UploadHostIDRE.MatchString(record.HostID) ||
		!ps5UploadFirmwareRE.MatchString(record.Firmware) ||
		!ps5UploadOwnerRE.MatchString(record.Owner) {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录中的主机或用户信息无效")
	}
	record.Raw = record.Raw || strings.TrimSpace(record.ModuleID) == ""
	if len(record.Entries) == 0 || len(record.Files) == 0 {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录中没有可传回的存档")
	}
	entries := make(map[int64]PS5TransferSave, len(record.Entries))
	titles := make(map[string]struct{})
	for _, entry := range record.Entries {
		if entry.ID <= 0 || entry.ID > 4294967295 {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的存档条目无效")
		}
		if _, exists := entries[entry.ID]; exists {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录包含重复的存档条目")
		}
		entry.TitleID = strings.ToUpper(strings.TrimSpace(entry.TitleID))
		if entry.TitleID == "" {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的游戏标题无效")
		}
		if entry.Owner != "" && !strings.EqualFold(entry.Owner, record.Owner) {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的存档不属于所选用户")
		}
		entries[entry.ID] = entry
		titles[entry.TitleID] = struct{}{}
	}
	linkage := ps5UploadLinkage{
		PackPath:     packPath,
		DownloadDir:  downloadDir,
		RecordPath:   recordPath,
		Record:       record,
		ImageIndex:   make(map[string]int),
		FinalHeaders: make(map[int64][]byte, len(record.Entries)),
		Registries:   make(map[uint32][]byte),
		Logins:       make(map[uint32]string),
	}
	fileTotals := make(map[int64]int64)
	imageIndex := 0
	for _, file := range record.Files {
		_, exists := entries[file.EntryID]
		if !exists {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的文件不属于目标存档")
		}
		if file.Size < 0 {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的文件大小无效")
		}
		header, err := decodePS5UploadFileHeader(file.Header, file.EntryID, file.Size, false)
		if err != nil {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录的文件头损坏：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		local, ok := safePS5UploadJoin(downloadDir, file.Local)
		if !ok {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的文件路径无效")
		}
		if record.DirectImport && file.Image && file.Replace {
			fileTotals[file.EntryID] += file.Size
			leaf := ps5UploadSafeLeaf(file.RemotePath)
			if leaf == "" || leaf == "." || leaf == ".." {
				return ps5UploadLinkage{}, fmt.Errorf("下载记录中的存档镜像名称无效")
			}
			prefix := fmt.Sprintf("image-%03d", imageIndex)
			image := ps5UploadImageLink{
				Index:   imageIndex,
				Prefix:  prefix,
				File:    file,
				Leaf:    leaf,
				RawPath: local,
				Header:  header,
			}
			linkage.Images = append(linkage.Images, image)
			linkage.ImageIndex[file.Local] = imageIndex
			imageIndex++
			continue
		}
		rawInfo, err := os.Stat(local)
		if err != nil || rawInfo.IsDir() || rawInfo.Size() != file.Size {
			return ps5UploadLinkage{}, fmt.Errorf("原始备份缺失或大小已变化：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		if !ps5UploadSHA256RE.MatchString(strings.ToLower(file.SHA256)) {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的备份校验值无效：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		if err := verifyPS5UploadFileSHA256(local, strings.ToLower(file.SHA256)); err != nil {
			return ps5UploadLinkage{}, fmt.Errorf("原始备份校验失败：%s", ps5UploadSafeLeaf(file.RemotePath))
		}
		fileTotals[file.EntryID] += file.Size
		if record.editableImage(file) {
			leaf := ps5UploadSafeLeaf(file.RemotePath)
			if leaf == "" || leaf == "." || leaf == ".." {
				return ps5UploadLinkage{}, fmt.Errorf("下载记录中的存档镜像名称无效")
			}
			prefix := fmt.Sprintf("image-%03d", imageIndex)
			image := ps5UploadImageLink{
				Index:   imageIndex,
				Prefix:  prefix,
				File:    file,
				Leaf:    leaf,
				RawPath: local,
				Header:  header,
			}
			linkage.Images = append(linkage.Images, image)
			linkage.ImageIndex[file.Local] = imageIndex
			imageIndex++
		}
	}
	if len(linkage.Images) == 0 {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录中没有存档镜像")
	}
	for entryID := range entries {
		entry := entries[entryID]
		if fileTotals[entryID] != entry.Size && !record.DirectImport {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的存档大小不一致：%s", entry.TitleID)
		}
		for _, final := range record.FinalHeaders {
			if final.EntryID != entryID {
				continue
			}
			if _, exists := linkage.FinalHeaders[entryID]; exists {
				return ps5UploadLinkage{}, fmt.Errorf("下载记录包含重复的结束文件头")
			}
			decoded, err := decodePS5UploadFileHeader(final.Header, entryID, 0, true)
			if err != nil {
				return ps5UploadLinkage{}, fmt.Errorf("下载记录的结束文件头损坏：%s", entry.TitleID)
			}
			linkage.FinalHeaders[entryID] = decoded
		}
		if _, exists := linkage.FinalHeaders[entryID]; !exists {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录缺少结束文件头：%s", entry.TitleID)
		}
	}
	if len(linkage.FinalHeaders) != len(entries) {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录中的结束文件头数量不一致")
	}
	if len(record.FinalHeaders) != len(entries) {
		return ps5UploadLinkage{}, fmt.Errorf("下载记录中的结束文件头数量不一致")
	}
	for _, registry := range record.Registries {
		userID, err := strconv.ParseUint(strings.TrimSpace(registry.UserID), 16, 32)
		if err != nil {
			continue
		}
		if len(registry.Hex)%2 != 0 {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的用户注册表损坏")
		}
		value, err := hex.DecodeString(registry.Hex)
		if err != nil || len(value) > 4096 {
			return ps5UploadLinkage{}, fmt.Errorf("下载记录中的用户注册表损坏")
		}
		linkage.Registries[uint32(userID)] = value
	}
	return linkage, nil
}

func safePS5UploadJoin(root, relative string) (string, bool) {
	relative = strings.TrimSpace(relative)
	if relative == "" || filepath.IsAbs(relative) || strings.Contains(relative, ":") {
		return "", false
	}
	slash := filepath.ToSlash(relative)
	if strings.HasPrefix(slash, "/") || strings.Contains(slash, `\`) {
		return "", false
	}
	for _, part := range strings.Split(slash, "/") {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	joined := filepath.Join(root, filepath.FromSlash(slash))
	cleanRoot := filepath.Clean(root)
	cleanJoined := filepath.Clean(joined)
	rel, err := filepath.Rel(cleanRoot, cleanJoined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return cleanJoined, true
}

func verifyPS5UploadFileSHA256(path, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return fmt.Errorf("sha256 mismatch")
	}
	return nil
}

func decodePS5UploadFileHeader(value string, entryID, size int64, final bool) ([]byte, error) {
	value = strings.TrimSpace(value)
	raw, err := hex.DecodeString(value)
	if err != nil || len(raw) != ps5UploadFileHeaderSize {
		return nil, fmt.Errorf("文件头长度无效")
	}
	if binary.LittleEndian.Uint32(raw[0:4]) != 0x35504647 ||
		binary.LittleEndian.Uint32(raw[4:8]) != uint32(entryID) {
		return nil, fmt.Errorf("文件头标识无效")
	}
	if final {
		if raw[274] == 0 {
			return nil, fmt.Errorf("结束文件头标记无效")
		}
	} else {
		if raw[274] != 0 {
			return nil, fmt.Errorf("文件头结束标记无效")
		}
		if binary.LittleEndian.Uint64(raw[240:248]) != uint64(size) {
			return nil, fmt.Errorf("文件头大小无效")
		}
	}
	return raw, nil
}

func resolvePS5UploadMetadata(dataDir, downloadDir string, record ps5DownloadRecord, target ...string) (string, string, error) {
	var candidates []string
	if relative := strings.TrimSpace(record.Metadata); relative != "" {
		if path, ok := safePS5UploadJoin(downloadDir, relative); ok {
			candidates = append(candidates, path)
		}
	}
	localCopy := filepath.Join(downloadDir, "metadata.db")
	if len(candidates) == 0 || candidates[0] != localCopy {
		candidates = append(candidates, localCopy)
	}
	if sessionsDir := filepath.Join(ps5ConsoleDirectory(dataDir, record.HostID), "sessions"); true {
		if entries, err := os.ReadDir(sessionsDir); err == nil {
			type candidate struct {
				path    string
				modTime int64
			}
			var sessionCandidates []candidate
			for _, entry := range entries {
				if !entry.IsDir() {
					continue
				}
				path := filepath.Join(sessionsDir, entry.Name(), "metadata.db")
				info, err := os.Stat(path)
				if err != nil || info.IsDir() {
					continue
				}
				sessionCandidates = append(sessionCandidates, candidate{path: path, modTime: info.ModTime().UnixNano()})
			}
			sort.Slice(sessionCandidates, func(i, j int) bool {
				return sessionCandidates[i].modTime > sessionCandidates[j].modTime
			})
			for _, candidate := range sessionCandidates {
				candidates = append(candidates, candidate.path)
			}
		}
	}
	seen := make(map[string]struct{})
	var firstErr error
	fallback := ""
	if len(target) > 0 && target[0] != "" {
		var err error
		fallback, err = targetAccountHex(target[0])
		if err != nil {
			return "", "", err
		}
		localCopy = filepath.Join(downloadDir, "local", "target-metadata.db")
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(candidate))
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if fallback != "" {
			resolved, err := metadataWithTargetAccount(candidate, localCopy, record.Owner, fallback)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			candidate = resolved
		}
		info, err := inspectPS5UploadMetadata(candidate, record)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !strings.EqualFold(candidate, localCopy) {
			data, err := os.ReadFile(candidate)
			if err != nil {
				return "", "", fmt.Errorf("无法读取控制台存档目录：%v", err)
			}
			if err := writePS5UploadFileAtomic(localCopy, data, 0o600); err != nil {
				return "", "", fmt.Errorf("无法保存控制台存档目录副本：%v", err)
			}
		}
		return localCopy, info.Account, nil
	}
	if firstErr != nil {
		return "", "", fmt.Errorf("备份目录核对失败。%w", firstErr)
	}
	return "", "", fmt.Errorf("找不到与下载记录匹配的控制台存档目录，请重新读取存档目录")
}

func writePS5UploadFileAtomic(path string, data []byte, mode os.FileMode) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(directory, ".xcsave-upload-*")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func readPS5UploadPack(path string) (map[int]ps5UploadPackImage, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取存档包：%v", err)
	}
	defer reader.Close()
	if len(reader.File) > ps5UploadMaxPackFiles {
		return nil, fmt.Errorf("存档包文件过多")
	}
	result := make(map[int]ps5UploadPackImage)
	seen := make(map[string]struct{})
	var total int64
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("存档包含不支持的符号链接")
		}
		name := entry.Name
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
		lower := strings.ToLower(name)
		if _, exists := seen[lower]; exists {
			return nil, fmt.Errorf("存档包含重复文件")
		}
		seen[lower] = struct{}{}
		match := ps5UploadImagePrefixRE.FindStringSubmatch(parts[0])
		if len(match) != 2 {
			return nil, fmt.Errorf("存档包含未知目录：%s", parts[0])
		}
		index, err := strconv.Atoi(match[1])
		if err != nil {
			return nil, fmt.Errorf("存档镜像序号无效")
		}
		if len(parts) < 3 {
			return nil, fmt.Errorf("存档镜像目录结构无效")
		}
		leaf := parts[1]
		image, exists := result[index]
		if !exists {
			image = ps5UploadPackImage{Leaf: leaf, Files: make(map[string]string), Encodings: make(map[string]string)}
			result[index] = image
		} else if image.Leaf != leaf {
			return nil, fmt.Errorf("存档镜像包含多个根目录：%s", parts[0])
		}
		relative := strings.Join(parts[2:], "/")
		file := entry
		stream, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("无法读取存档成员：%s", name)
		}
		hash := sha256.New()
		var prefix [4]byte
		n, prefixErr := io.ReadFull(stream, prefix[:])
		if prefixErr != nil && prefixErr != io.EOF && prefixErr != io.ErrUnexpectedEOF {
			_ = stream.Close()
			return nil, fmt.Errorf("无法读取存档成员：%s", name)
		}
		_, _ = hash.Write(prefix[:n])
		written, copyErr := io.Copy(hash, io.LimitReader(stream, ps5UploadMaxPackBytes-total-int64(n)+1))
		written += int64(n)
		_ = stream.Close()
		if copyErr != nil {
			return nil, fmt.Errorf("无法读取存档成员：%s", name)
		}
		total += written
		if total > ps5UploadMaxPackBytes {
			return nil, fmt.Errorf("存档包解压后过大")
		}
		if int64(entry.UncompressedSize64) != written {
			return nil, fmt.Errorf("存档成员大小不一致：%s", name)
		}
		image.Files[relative] = hex.EncodeToString(hash.Sum(nil))
		image.Encodings[relative] = replacementEncoding(prefix[:n])
		result[index] = image
	}
	return result, nil
}

func diffPS5UploadPacks(linkage ps5UploadLinkage, editedPackPath string, manifest gamemodule.Manifest) (map[int]ps5UploadChangedImage, error) {
	original, err := readPS5UploadPack(linkage.PackPath)
	if err != nil {
		return nil, fmt.Errorf("读取原始存档包失败：%v", err)
	}
	edited, err := readPS5UploadPack(editedPackPath)
	if err != nil {
		return nil, fmt.Errorf("读取编辑后的存档包失败：%v", err)
	}
	expected := make(map[int]ps5UploadImageLink, len(linkage.Images))
	for _, image := range linkage.Images {
		expected[image.Index] = image
	}
	for index := range original {
		if _, exists := expected[index]; !exists {
			return nil, fmt.Errorf("原始存档包包含未知镜像 image-%03d", index)
		}
	}
	for index := range edited {
		if _, exists := expected[index]; !exists {
			return nil, fmt.Errorf("编辑后的存档包包含未知镜像 image-%03d", index)
		}
	}
	changed := make(map[int]ps5UploadChangedImage)
	for index, link := range expected {
		originalImage, hasOriginal := original[index]
		if !hasOriginal {
			return nil, fmt.Errorf("原始存档包缺少镜像 %s", link.Prefix)
		}
		if linkage.Record.DirectImport {
			if !link.File.Replace {
				continue
			}
			editedImage, hasEdited := edited[index]
			if !hasEdited {
				return nil, fmt.Errorf("编辑后的存档包缺少镜像 %s", link.Prefix)
			}
			if originalImage.Leaf != link.Leaf || editedImage.Leaf != link.Leaf {
				return nil, fmt.Errorf("存档镜像名称与下载记录不一致：%s", link.Prefix)
			}
			var changedMembers []string
			for name := range editedImage.Files {
				changedMembers = append(changedMembers, name)
			}
			sort.Strings(changedMembers)
			slots := make(map[string]struct{})
			for _, name := range changedMembers {
				leaf := name
				if slash := strings.LastIndex(name, "/"); slash >= 0 {
					leaf = name[slash+1:]
				}
				slots[leaf] = struct{}{}
			}
			changedSlots := make([]string, 0, len(slots))
			for slot := range slots {
				changedSlots = append(changedSlots, slot)
			}
			sort.Strings(changedSlots)
			changed[index] = ps5UploadChangedImage{
				Index:          index,
				Prefix:         link.Prefix,
				Leaf:           link.Leaf,
				SlotPattern:    manifest.SlotPattern,
				RemotePath:     link.File.RemotePath,
				RawPath:        link.RawPath,
				Header:         append([]byte(nil), link.Header...),
				OriginalSize:   link.File.Size,
				ChangedMembers: changedMembers,
				ChangedSlots:   changedSlots,
			}
			continue
		}
		editedImage, hasEdited := edited[index]
		if !hasEdited {
			return nil, fmt.Errorf("编辑后的存档包缺少镜像 %s", link.Prefix)
		}
		if originalImage.Leaf != link.Leaf || editedImage.Leaf != link.Leaf {
			return nil, fmt.Errorf("存档镜像名称与下载记录不一致：%s", link.Prefix)
		}
		members := make(map[string]struct{})
		for name := range originalImage.Files {
			members[name] = struct{}{}
		}
		for name := range editedImage.Files {
			members[name] = struct{}{}
		}
		var changedMembers []string
		for name := range members {
			if originalImage.Files[name] != editedImage.Files[name] {
				if err := validateReplacementEncoding(name, originalImage.Encodings[name], editedImage.Encodings[name]); err != nil {
					return nil, err
				}
				changedMembers = append(changedMembers, name)
			}
		}
		if len(changedMembers) == 0 {
			continue
		}
		sort.Strings(changedMembers)
		slots := make(map[string]struct{})
		for _, name := range changedMembers {
			leaf := name
			if slash := strings.LastIndex(name, "/"); slash >= 0 {
				leaf = name[slash+1:]
			}
			if manifest.SlotPattern != "" {
				if manifest.MatchesSlotPattern(leaf) {
					slots[leaf] = struct{}{}
				}
			} else {
				// Modules without a declared slot pattern still get a useful
				// changed-file list; they can add slotPattern to narrow it.
				slots[leaf] = struct{}{}
			}
		}
		changedSlots := make([]string, 0, len(slots))
		for slot := range slots {
			changedSlots = append(changedSlots, slot)
		}
		sort.Strings(changedSlots)
		changed[index] = ps5UploadChangedImage{
			Index:          index,
			Prefix:         link.Prefix,
			Leaf:           link.Leaf,
			SlotPattern:    manifest.SlotPattern,
			RemotePath:     link.File.RemotePath,
			RawPath:        link.RawPath,
			Header:         append([]byte(nil), link.Header...),
			OriginalSize:   link.File.Size,
			ChangedMembers: changedMembers,
			ChangedSlots:   changedSlots,
		}
	}
	return changed, nil
}

func buildPS5UploadPreview(linkage ps5UploadLinkage, changed map[int]ps5UploadChangedImage, editedHash string) PS5UploadPreview {
	preview := PS5UploadPreview{
		PackPath:       linkage.PackPath,
		ModuleID:       linkage.Record.ModuleID,
		DownloadDir:    linkage.DownloadDir,
		BackupPath:     filepath.Join(linkage.DownloadDir, "files"),
		Host:           linkage.Record.Host,
		HostID:         linkage.Record.HostID,
		Firmware:       linkage.Record.Firmware,
		Name:           linkage.Record.Name,
		Owner:          linkage.Record.Owner,
		OwnerName:      linkage.Record.OwnerName,
		TotalImages:    len(linkage.Images),
		TotalFiles:     len(linkage.Record.Files),
		BackupVerified: true,
		DirectImport:   linkage.Record.DirectImport,
		EditedHash:     editedHash,
	}
	fileCounts := make(map[int64]int)
	for _, file := range linkage.Record.Files {
		fileCounts[file.EntryID]++
		preview.TotalBytes += file.Size
	}
	for _, entry := range linkage.Record.Entries {
		preview.Entries = append(preview.Entries, PS5UploadPreviewItem{
			ID:        entry.ID,
			TitleID:   entry.TitleID,
			TitleName: entry.TitleName,
			FileCount: fileCounts[entry.ID],
			Size:      entry.Size,
		})
	}
	slotSet := make(map[string]struct{})
	indices := make([]int, 0, len(changed))
	for index := range changed {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		image := changed[index]
		preview.ChangedImages = append(preview.ChangedImages, PS5UploadPreviewImage{
			Index:        image.Index,
			Prefix:       image.Prefix,
			Name:         image.Leaf,
			RemotePath:   image.RemotePath,
			Size:         image.OriginalSize,
			ChangedSlots: append([]string(nil), image.ChangedSlots...),
		})
		for _, slot := range image.ChangedSlots {
			slotSet[slot] = struct{}{}
		}
	}
	for slot := range slotSet {
		preview.ChangedSlots = append(preview.ChangedSlots, slot)
	}
	sort.Strings(preview.ChangedSlots)
	return preview
}

/* ---------- metadata.db inspection and upload filtering ---------- */

type ps5UploadMetadataInfo struct {
	Account string
}

type ps5UploadTotals struct {
	EntrySizes map[int64]int64
	TitleSizes map[string]int64
}

func ps5UploadOriginalTotals(record ps5DownloadRecord) ps5UploadTotals {
	entrySizes := make(map[int64]int64)
	titleSizes := make(map[string]int64)
	entryTitle := make(map[int64]string)
	for _, entry := range record.Entries {
		entryTitle[entry.ID] = strings.ToUpper(strings.TrimSpace(entry.TitleID))
	}
	for _, file := range record.Files {
		entrySizes[file.EntryID] += file.Size
		titleSizes[entryTitle[file.EntryID]] += file.Size
	}
	return ps5UploadTotals{EntrySizes: entrySizes, TitleSizes: titleSizes}
}

// readPS5UploadLogins returns the target user's login_id for the B5 registry
// request used by newer consoles. It is optional and never blocks an upload.
func readPS5UploadLogins(metadataPath string, record ps5DownloadRecord) map[uint32]string {
	result := make(map[uint32]string)
	owner, err := strconv.ParseUint(record.Owner, 16, 32)
	if err != nil {
		return result
	}
	db, err := sql.Open("sqlite", metadataPath)
	if err != nil {
		return result
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	rows, err := db.Query("SELECT user_id, login_id FROM user_info_tbl WHERE (user_id & 4294967295) = ?", int64(owner))
	if err != nil {
		return result
	}
	defer rows.Close()
	for rows.Next() {
		var userID int64
		var login sql.NullString
		if err := rows.Scan(&userID, &login); err != nil {
			continue
		}
		if login.Valid && strings.TrimSpace(login.String) != "" {
			result[uint32(uint64(userID)&0xffffffff)] = strings.TrimSpace(login.String)
		}
	}
	return result
}

func sqliteTableExists(db *sql.DB, table string) (bool, error) {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count)
	return count > 0, err
}

// savemeta.Load derives TitleID from the directory in dir_entry_info_tbl.
// Some catalogues store a separate application ID in users_savedata_tbl.
// Select, filter and resize by the same directory key, never by size alone.
// Return only fixed SQL expressions. All values are still bound parameters.
func ps5SaveDirectoryKeySQL(db *sql.DB) (string, error) {
	columns, err := sqliteColumnNames(db, "users_savedata_tbl")
	if err != nil {
		return "", err
	}
	for _, name := range columns {
		if strings.EqualFold(name, "path_to_title_id") {
			return `CASE WHEN UPPER(TRIM(path_to_title_id)) GLOB '[A-Z][A-Z][A-Z][A-Z][0-9][0-9][0-9][0-9][0-9]'
                THEN UPPER(TRIM(path_to_title_id)) ELSE UPPER(TRIM(title_id)) END`, nil
		}
	}
	return "UPPER(TRIM(title_id))", nil
}

func inspectPS5UploadMetadata(path string, record ps5DownloadRecord) (ps5UploadMetadataInfo, error) {
	return inspectPS5UploadMetadataWithTotals(path, record, ps5UploadOriginalTotals(record), false)
}

func inspectPS5UploadMetadataWithTotals(path string, record ps5DownloadRecord, totals ps5UploadTotals, filtered bool) (ps5UploadMetadataInfo, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ps5UploadMetadataInfo{}, fmt.Errorf("metadata.db 不存在")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return ps5UploadMetadataInfo{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		return ps5UploadMetadataInfo{}, fmt.Errorf("无法打开 metadata.db：%v", err)
	}
	owner, err := strconv.ParseUint(record.Owner, 16, 32)
	if err != nil {
		return ps5UploadMetadataInfo{}, fmt.Errorf("用户标识无效")
	}
	var actualUserID int64
	var accountValue int64
	if err := db.QueryRow("SELECT user_id, account_id FROM user_info_tbl WHERE (user_id & 4294967295) = ?", int64(owner)).Scan(&actualUserID, &accountValue); err != nil {
		return ps5UploadMetadataInfo{}, fmt.Errorf("metadata.db 中没有目标用户")
	}
	account := fmt.Sprintf("%016x", uint64(accountValue))
	if !ps5UploadAccountRE.MatchString(account) || account == "0000000000000000" {
		return ps5UploadMetadataInfo{}, fmt.Errorf("metadata.db 中的账号无效")
	}
	for _, entry := range record.Entries {
		var actualPath string
		var actualSize, transferSize, requiredSize int64
		err := db.QueryRow(
			"SELECT path, actual_size, transfer_size, required_size FROM dir_entry_info_tbl WHERE id = ?",
			entry.ID,
		).Scan(&actualPath, &actualSize, &transferSize, &requiredSize)
		if err != nil {
			return ps5UploadMetadataInfo{}, fmt.Errorf("metadata.db 缺少存档条目 %d", entry.ID)
		}
		if !strings.EqualFold(strings.TrimSpace(actualPath), strings.TrimSpace(entry.Path)) {
			return ps5UploadMetadataInfo{}, fmt.Errorf("metadata.db 的存档路径与下载记录不一致")
		}
		expected := totals.EntrySizes[entry.ID]
		if actualSize != expected || transferSize != expected || requiredSize != expected {
			return ps5UploadMetadataInfo{}, &catalogProblem{fmt.Errorf("%s 的目录条目 %d 与原始备份大小不符。目录大小为 %d / %d / %d 字节，原始备份为 %d 字节", entry.TitleID, entry.ID, actualSize, transferSize, requiredSize, expected), returnDiagnostic{Reason: "entry_size", Scope: record.DecryptScope, Files: len(record.Files), Title: entry.TitleID, Rows: 1, Actual: actualSize, Expected: expected, Transfer: transferSize, Required: requiredSize}}
		}
	}
	titles := make(map[string]struct{})
	for _, entry := range record.Entries {
		titles[strings.ToUpper(strings.TrimSpace(entry.TitleID))] = struct{}{}
	}
	key, err := ps5SaveDirectoryKeySQL(db)
	if err != nil {
		return ps5UploadMetadataInfo{}, fmt.Errorf("无法读取 metadata.db 中的游戏列表")
	}
	for title := range titles {
		expected := totals.TitleSizes[title]
		var count int
		var size sql.NullInt64
		if err := db.QueryRow(
			"SELECT COUNT(*), MAX(size) FROM users_savedata_tbl WHERE (user_id & 4294967295) = ? AND "+key+" = ?",
			int64(owner), title,
		).Scan(&count, &size); err != nil {
			return ps5UploadMetadataInfo{}, fmt.Errorf("无法读取 %s 的游戏存档记录", title)
		}
		issue := func(reason string, err error) error {
			actual := int64(-1)
			if size.Valid && count == 1 {
				actual = size.Int64
			}
			detail := returnDiagnostic{Reason: reason, Title: title, Scope: record.DecryptScope, Files: len(record.Files), Rows: count, Expected: expected, Actual: actual}
			detail.countImages(record)
			// Counts only, never include the user's ID or unrelated games.
			var byTitle, byPath int
			if db.QueryRow("SELECT COUNT(*) FROM users_savedata_tbl WHERE (user_id & 4294967295) = ? AND UPPER(TRIM(title_id)) = ?", int64(owner), title).Scan(&byTitle) == nil {
				detail.IDRows = &byTitle
			}
			if db.QueryRow("SELECT COUNT(*) FROM users_savedata_tbl WHERE (user_id & 4294967295) = ? AND UPPER(TRIM(path_to_title_id)) = ?", int64(owner), title).Scan(&byPath) == nil {
				detail.DirectoryRows = &byPath
			}
			return &catalogProblem{err, detail}
		}
		switch {
		case count == 0:
			return ps5UploadMetadataInfo{}, issue("missing_title", fmt.Errorf("在所选用户的存档列表中没有找到 %s。请核对主机、用户和备份", title))
		case count != 1:
			return ps5UploadMetadataInfo{}, issue("ambiguous_title", fmt.Errorf("%s 匹配到 %d 条存档记录，无法确定目标。请保留修改并重新读取主机目录", title, count))
		case !size.Valid || size.Int64 < 0:
			return ps5UploadMetadataInfo{}, issue("invalid_size", fmt.Errorf("%s 的存档大小无效。请检查备份中的 metadata.db", title))
		case size.Int64 != expected:
			return ps5UploadMetadataInfo{}, issue("title_size", fmt.Errorf("%s 的存档大小不一致。游戏目录为 %d 字节，备份记录为 %d 字节。请保留修改并核对同一批次的备份", title, size.Int64, expected))
		}
	}
	if filtered {
		var userCount, entryCount, saveCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM user_info_tbl").Scan(&userCount); err != nil || userCount != 1 {
			return ps5UploadMetadataInfo{}, fmt.Errorf("上传 metadata 用户过滤失败")
		}
		if err := db.QueryRow("SELECT COUNT(*) FROM dir_entry_info_tbl").Scan(&entryCount); err != nil || entryCount != len(record.Entries) {
			return ps5UploadMetadataInfo{}, fmt.Errorf("上传 metadata 存档过滤失败")
		}
		if err := db.QueryRow("SELECT COUNT(*) FROM users_savedata_tbl").Scan(&saveCount); err != nil || saveCount != len(titles) {
			return ps5UploadMetadataInfo{}, fmt.Errorf("上传 metadata 游戏过滤失败")
		}
		for _, table := range []string{"app_info_tbl", "app_service_ac_tbl", "app_service_fgc_tbl", "capture_info_tbl"} {
			exists, err := sqliteTableExists(db, table)
			if err != nil {
				return ps5UploadMetadataInfo{}, err
			}
			if !exists {
				continue
			}
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
				return ps5UploadMetadataInfo{}, fmt.Errorf("上传 metadata 辅助表过滤失败")
			}
		}
	}
	return ps5UploadMetadataInfo{Account: account}, nil
}

func quoteSQLiteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func filterPS5UploadMetadata(sourcePath, targetPath string, record ps5DownloadRecord, totals ps5UploadTotals) (string, error) {
	if strings.TrimSpace(sourcePath) == "" || strings.TrimSpace(targetPath) == "" {
		return "", fmt.Errorf("metadata 路径为空")
	}
	if filepath.Clean(sourcePath) == filepath.Clean(targetPath) {
		return "", fmt.Errorf("不能覆盖原始 metadata.db")
	}
	if _, err := inspectPS5UploadMetadata(sourcePath, record); err != nil {
		return "", fmt.Errorf("原始 metadata.db 与下载记录不匹配：%w", err)
	}
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o700); err != nil {
		return "", err
	}
	temporary, err := os.CreateTemp(filepath.Dir(targetPath), ".xcsave-metadata-*")
	if err != nil {
		return "", err
	}
	temporaryPath := temporary.Name()
	success := false
	defer func() {
		_ = temporary.Close()
		if !success {
			_ = os.Remove(temporaryPath)
		}
	}()
	if _, err := temporary.Write(raw); err != nil {
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	if err := filterPS5UploadMetadataInPlace(temporaryPath, record, totals); err != nil {
		return "", err
	}
	info, err := inspectPS5UploadMetadataWithTotals(temporaryPath, record, totals, true)
	if err != nil {
		return "", fmt.Errorf("上传 metadata 校验失败：%w", err)
	}
	if err := os.Chmod(temporaryPath, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(temporaryPath, targetPath); err != nil {
		return "", err
	}
	success = true
	return info.Account, nil
}

func filterPS5UploadMetadataInPlace(path string, record ps5DownloadRecord, totals ps5UploadTotals) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		return fmt.Errorf("无法打开 metadata 副本：%v", err)
	}
	owner, err := strconv.ParseUint(record.Owner, 16, 32)
	if err != nil {
		return fmt.Errorf("用户标识无效")
	}
	var actualUserID, accountValue int64
	if err := db.QueryRow("SELECT user_id, account_id FROM user_info_tbl WHERE (user_id & 4294967295) = ?", int64(owner)).Scan(&actualUserID, &accountValue); err != nil {
		return fmt.Errorf("metadata 中没有目标用户")
	}
	columns, err := sqliteColumnNames(db, "user_info_tbl")
	if err != nil {
		return err
	}
	if len(columns) != 14 ||
		!strings.EqualFold(columns[7], "npenv") ||
		!strings.EqualFold(columns[8], "online_user") ||
		!strings.EqualFold(columns[9], "target_owner") ||
		!strings.EqualFold(columns[10], "target_user_id") ||
		!strings.EqualFold(columns[12], "savedata_auto_upload") ||
		!strings.EqualFold(columns[13], "savedata_auto_sync") {
		return fmt.Errorf("metadata 用户表结构与本次上传不兼容")
	}
	saveKey, err := ps5SaveDirectoryKeySQL(db)
	if err != nil {
		return err
	}
	optionalTables := make([]string, 0, 4)
	for _, table := range []string{"app_info_tbl", "app_service_ac_tbl", "app_service_fgc_tbl", "capture_info_tbl"} {
		exists, err := sqliteTableExists(db, table)
		if err != nil {
			return err
		}
		if exists {
			optionalTables = append(optionalTables, table)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	rollback := func(err error) error {
		_ = tx.Rollback()
		return err
	}
	entryPlaceholders := make([]string, 0, len(record.Entries))
	entryArgs := make([]any, 0, len(record.Entries))
	titleSet := make(map[string]struct{})
	for _, entry := range record.Entries {
		entryPlaceholders = append(entryPlaceholders, "?")
		entryArgs = append(entryArgs, entry.ID)
		titleSet[strings.ToUpper(strings.TrimSpace(entry.TitleID))] = struct{}{}
	}
	titlePlaceholders := make([]string, 0, len(titleSet))
	titleArgs := make([]any, 0, len(titleSet)+2)
	for title := range titleSet {
		titlePlaceholders = append(titlePlaceholders, "?")
		titleArgs = append(titleArgs, title)
	}
	if _, err := tx.Exec("DELETE FROM dir_entry_info_tbl WHERE id NOT IN ("+strings.Join(entryPlaceholders, ",")+")", entryArgs...); err != nil {
		return rollback(err)
	}
	for _, table := range optionalTables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			return rollback(err)
		}
	}
	if _, err := tx.Exec("DELETE FROM user_info_tbl WHERE (user_id & 4294967295) != ?", int64(owner)); err != nil {
		return rollback(err)
	}
	updateUser := "UPDATE user_info_tbl SET " +
		quoteSQLiteIdentifier(columns[7]) + " = ?, " +
		quoteSQLiteIdentifier(columns[8]) + " = ?, " +
		quoteSQLiteIdentifier(columns[9]) + " = ?, " +
		quoteSQLiteIdentifier(columns[10]) + " = ?, " +
		quoteSQLiteIdentifier(columns[12]) + " = ?, " +
		quoteSQLiteIdentifier(columns[13]) + " = ? WHERE user_id = ?"
	if _, err := tx.Exec(updateUser, "np", 1, 1, 0, 1, 1, actualUserID); err != nil {
		return rollback(err)
	}
	deleteSaves := "DELETE FROM users_savedata_tbl WHERE (user_id & 4294967295) != ?"
	args := []any{int64(owner)}
	if len(titlePlaceholders) > 0 {
		deleteSaves += " OR COALESCE(" + saveKey + ", '') NOT IN (" + strings.Join(titlePlaceholders, ",") + ")"
		args = append(args, titleArgs...)
	}
	if _, err := tx.Exec(deleteSaves, args...); err != nil {
		return rollback(err)
	}
	for title := range titleSet {
		if _, err := tx.Exec("UPDATE users_savedata_tbl SET size = ? WHERE (user_id & 4294967295) = ? AND "+saveKey+" = ?", totals.TitleSizes[title], int64(owner), title); err != nil {
			return rollback(err)
		}
	}
	for _, entry := range record.Entries {
		total := totals.EntrySizes[entry.ID]
		if _, err := tx.Exec(
			"UPDATE dir_entry_info_tbl SET actual_size = ?, transfer_size = ?, required_size = ? WHERE id = ?",
			total, total, total, entry.ID,
		); err != nil {
			return rollback(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

func sqliteColumnNames(db *sql.DB, table string) ([]string, error) {
	rows, err := db.Query("PRAGMA table_info(" + quoteSQLiteIdentifier(table) + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
