package consolecore

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LegacyBackup deliberately has no editable workspace path, module grant or
// return capability. A legacy edited workspace must not become a new baseline.
type LegacyBackup struct {
	ID           string `json:"id"`
	TitleID      string `json:"titleId"`
	Title        string `json:"title"`
	Owner        string `json:"owner"`
	CreatedAt    int64  `json:"createdAt"`
	Images       int    `json:"images"`
	HasRawBackup bool   `json:"hasRawBackup"`
	HasWorkspace bool   `json:"hasWorkspace"`
	HasImported  bool   `json:"hasImported"`
	ReadOnly     bool   `json:"readOnly"`
	CanReturn    bool   `json:"canReturn"`
}

type legacyCandidate struct {
	Backup    LegacyBackup
	Directory string
}
type legacyRecord struct {
	Schema     int    `json:"schema"`
	LocalOnly  bool   `json:"localOnly"`
	Owner      string `json:"owner"`
	CreatedAt  int64  `json:"createdAt"`
	ModuleName string `json:"moduleName"`
	Entries    []struct {
		TitleID   string `json:"titleId"`
		TitleName string `json:"titleName"`
	} `json:"entries"`
	Files []struct {
		Local string `json:"local"`
		Size  int64  `json:"size"`
		Image bool   `json:"image"`
	} `json:"files"`
}

func (c *coordinator) legacyRoot() (string, error) {
	c.mu.Lock()
	root := c.root
	c.mu.Unlock()
	if root == "" {
		return "", errors.New("请先初始化主机资料目录")
	}
	nativeRoot := filepath.Dir(root)
	name := strings.ToLower(filepath.Base(nativeRoot))
	if name != "native-console" && name != "nativeconsole" {
		return "", errors.New("旧备份只从应用私有 NativeConsole 同级 saves 读取")
	}
	return filepath.Join(filepath.Dir(nativeRoot), "saves"), nil
}

func (c *coordinator) legacyBackups() (any, error) {
	candidates, available, err := c.legacyCandidates()
	if err != nil {
		return nil, err
	}
	out := []LegacyBackup{}
	for _, candidate := range candidates {
		out = append(out, candidate.Backup)
	}
	return map[string]any{"available": available, "backups": out}, nil
}

func (c *coordinator) legacyCandidates() ([]legacyCandidate, bool, error) {
	root, err := c.legacyRoot()
	if err != nil {
		return nil, false, err
	}
	info, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return []legacyCandidate{}, false, nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, false, errors.New("旧 saves 必须是应用私有真实目录")
	}
	out := []legacyCandidate{}
	visited := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		visited++
		if visited > 8192 {
			return errors.New("旧备份目录过多，请先在旧版归档部分备份")
		}
		rel, _ := filepath.Rel(root, path)
		if len(strings.Split(filepath.ToSlash(rel), "/")) > 7 {
			return filepath.SkipDir
		}
		manifest, e := safeJoin(path, "download.json")
		if e != nil {
			return nil
		}
		member, e := os.Lstat(manifest)
		if e != nil || !member.Mode().IsRegular() || member.Size() > 8<<20 {
			return filepath.SkipDir
		}
		raw, e := os.ReadFile(manifest)
		if e != nil {
			return e
		}
		var record legacyRecord
		if json.Unmarshal(raw, &record) != nil || record.Schema != 1 || record.CreatedAt < 0 || len(record.Files) > 4096 || len(record.Entries) > 4096 {
			return filepath.SkipDir
		}
		backup := LegacyBackup{ID: hashBytes([]byte(filepath.ToSlash(rel)))[:32], Title: strings.TrimSpace(record.ModuleName), Owner: record.Owner, CreatedAt: record.CreatedAt, ReadOnly: true, CanReturn: false, HasRawBackup: len(record.Files) > 0}
		if backup.CreatedAt == 0 {
			backup.CreatedAt = member.ModTime().Unix()
		}
		if !record.LocalOnly && !userID.MatchString(strings.ToLower(record.Owner)) {
			return filepath.SkipDir
		}
		for _, entry := range record.Entries {
			candidate := strings.ToUpper(strings.TrimSpace(entry.TitleID))
			if titleID.MatchString(candidate) {
				backup.TitleID = candidate
				if strings.TrimSpace(entry.TitleName) != "" {
					backup.Title = strings.TrimSpace(entry.TitleName)
				}
				break
			}
		}
		if backup.Title == "" {
			backup.Title = backup.TitleID
		}
		if backup.Title == "" {
			backup.Title = "旧版本地备份"
		}
		for _, file := range record.Files {
			if !filepath.IsLocal(filepath.FromSlash(file.Local)) || strings.ContainsAny(file.Local, "\\:\x00") || file.Size < 0 {
				return filepath.SkipDir
			}
			if file.Image {
				backup.Images++
			}
			member, e := safeJoin(path, file.Local)
			if e != nil {
				backup.HasRawBackup = false
				continue
			}
			info, e := os.Lstat(member)
			if e != nil || !info.Mode().IsRegular() || info.Size() != file.Size {
				backup.HasRawBackup = false
			}
		}
		if member, e := safeJoin(path, "local/workspace/workspace.json"); e == nil {
			info, e := os.Lstat(member)
			backup.HasWorkspace = e == nil && info.Mode().IsRegular()
		}
		if member, e := safeJoin(path, "local/imported.zip"); e == nil {
			info, e := os.Lstat(member)
			backup.HasImported = e == nil && info.Mode().IsRegular()
		}
		out = append(out, legacyCandidate{Backup: backup, Directory: path})
		if len(out) > 1024 {
			return errors.New("旧主机备份超过一次可列出的数量")
		}
		return filepath.SkipDir
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Backup.CreatedAt > out[j].Backup.CreatedAt })
	return out, true, err
}

func (c *coordinator) exportLegacyBackup(ctx context.Context, id, backupID string) error {
	if !hexID.MatchString(backupID) {
		return errors.New("旧备份标识无效")
	}
	candidates, _, err := c.legacyCandidates()
	if err != nil {
		return err
	}
	source := ""
	for _, candidate := range candidates {
		if candidate.Backup.ID == backupID {
			source = candidate.Directory
			break
		}
	}
	if source == "" {
		return errors.New("旧备份不存在，请刷新列表")
	}
	c.mu.Lock()
	root := c.root
	c.mu.Unlock()
	directory := filepath.Join(root, "exports")
	if err = ensureDirectory(directory); err != nil {
		return err
	}
	name := "legacy-ps5-" + backupID + "-" + randomID() + ".zip"
	output := filepath.Join(directory, name)
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		file.Close()
		if !success {
			os.Remove(output)
		}
	}()
	z := zip.NewWriter(file)
	files := 0
	var total int64
	err = filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == source {
			return nil
		}
		rel, e := filepath.Rel(source, path)
		if e != nil {
			return e
		}
		name := filepath.ToSlash(rel)
		// Only the established backup areas are exported, never neighbouring
		// profiles, credentials or app settings. Entire local/ retains versions
		// and already edited workspaces without changing their baseline.
		top := strings.SplitN(name, "/", 2)[0]
		if top != "download.json" && top != "metadata.db" && top != "files" && top != "local" {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("旧备份包含链接，已取消导出")
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return errors.New("旧备份包含非常规文件")
		}
		files++
		total += info.Size()
		if files > 8192 || total > 4<<30 || info.Size() > 1<<30 {
			return errors.New("旧备份超过导出限制（8192 个文件、总共 4 GiB、单文件 1 GiB）")
		}
		resolved, e := safeJoin(source, name)
		if e != nil {
			return e
		}
		input, e := os.Open(resolved)
		if e != nil {
			return e
		}
		header, e := zip.FileInfoHeader(info)
		if e != nil {
			input.Close()
			return e
		}
		header.Name = name
		header.Method = zip.Deflate
		writer, e := z.CreateHeader(header)
		if e != nil {
			input.Close()
			return e
		}
		buffer := make([]byte, 128<<10)
		var copied int64
		for {
			if e = ctx.Err(); e != nil {
				input.Close()
				return e
			}
			n, readErr := input.Read(buffer)
			if n > 0 {
				written, writeErr := writer.Write(buffer[:n])
				copied += int64(written)
				if writeErr != nil {
					input.Close()
					return writeErr
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				input.Close()
				return readErr
			}
		}
		input.Close()
		if copied != info.Size() {
			return errors.New("导出期间旧文件大小发生变化")
		}
		c.update(id, "exporting_legacy", fmt.Sprintf("正在复制旧版备份（%d 个文件）", files), &Progress{Phase: "legacy_export", FilesDone: files, BytesDone: total})
		return nil
	})
	closeErr := z.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	success = true
	c.mu.Lock()
	if c.status.OperationID == id {
		c.status.ExportPath = output
		c.status.ExportName = name
	}
	c.mu.Unlock()
	c.update(id, "legacy_exported", "旧备份归档已复制，请通过系统面板保存；旧数据保持原样", nil)
	return nil
}
