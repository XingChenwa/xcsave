package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"xcsavebeta/rawps5"
)

// Each download owns a content-addressed store outside its editable workspace.
// The index is published last. A failed capture can only leave unused blobs.
type SaveVersion struct {
	ID     string            `json:"id"`
	Time   int64             `json:"time"`
	Action string            `json:"action"`
	Name   string            `json:"name"`
	Note   string            `json:"note"`
	Tags   string            `json:"tags"`
	Locked bool              `json:"locked"`
	Files  map[string]string `json:"files"`
	Fields []string          `json:"fields,omitempty"`
}

var historyMu sync.Mutex

func historyDir(m RawWorkspaceManifest) string {
	return filepath.Join(m.DownloadDir, "local", "versions")
}

func loadVersions(m RawWorkspaceManifest) ([]SaveVersion, error) {
	dir := historyDir(m)
	for _, path := range []string{filepath.Dir(dir), dir, filepath.Join(dir, "objects")} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("存档历史目录无效")
		}
	}
	b, e := os.ReadFile(filepath.Join(dir, "index.json"))
	if os.IsNotExist(e) {
		return []SaveVersion{}, nil
	}
	if e != nil {
		return nil, e
	}
	var list []SaveVersion
	if json.Unmarshal(b, &list) != nil || len(list) == 0 {
		return nil, errors.New("存档历史索引损坏，已停止写入")
	}
	return list, nil
}

func captureFiles(src, dir string) (map[string]string, error) {
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	files := map[string]string{}
	err = fs.WalkDir(root.FS(), ".", func(n string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || n == rawWorkspaceManifestName {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("不能备份链接或特殊文件 %s", n)
		}
		if !strings.HasPrefix(n, "image-") {
			return nil
		}
		f, e := root.Open(n)
		if e != nil {
			return e
		}
		defer f.Close()
		h := sha256.New()
		if _, e = io.Copy(h, f); e != nil {
			return e
		}
		digest := hex.EncodeToString(h.Sum(nil))
		files[n] = digest
		target := filepath.Join(dir, digest)
		if info, statErr := os.Lstat(target); statErr == nil && info.Mode().IsRegular() {
			// Do not rely on a hash-shaped filename if an object has been damaged.
			old, err := os.Open(target)
			if err != nil {
				return err
			}
			check := sha256.New()
			_, err = io.Copy(check, old)
			_ = old.Close()
			if err != nil {
				return err
			}
			if hex.EncodeToString(check.Sum(nil)) == digest {
				return nil
			}
		}
		if _, e = f.Seek(0, io.SeekStart); e != nil {
			return e
		}
		tmp, e := os.CreateTemp(dir, ".capture-")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		h.Reset()
		_, e = io.Copy(io.MultiWriter(tmp, h), f)
		closeErr := tmp.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		if hex.EncodeToString(h.Sum(nil)) != digest {
			return errors.New("备份时文件发生变化，请稍后重试")
		}
		return os.Rename(tmp.Name(), target)
	})
	if err == nil && len(files) == 0 {
		return nil, errors.New("工作区没有可备份文件")
	}
	return files, err
}

func recordVersion(m RawWorkspaceManifest, action string, force bool, fields []string) ([]SaveVersion, error) {
	historyMu.Lock()
	defer historyMu.Unlock()
	rows, e := loadVersions(m)
	if e != nil {
		return nil, e
	}
	dir := historyDir(m)
	capture := func(src, label string, locked bool, when int64, changes []string) error {
		files, err := captureFiles(src, filepath.Join(dir, "objects"))
		if err != nil {
			return err
		}
		if !force && len(rows) > 0 && maps.Equal(files, rows[0].Files) {
			return nil
		}
		rows = append([]SaveVersion{{ID: rand.Text(), Time: when, Action: label, Files: files, Locked: locked, Fields: changes}}, rows...)
		return nil
	}
	if len(rows) == 0 {
		temp, err := os.MkdirTemp(filepath.Dir(m.WorkspaceDir), ".original-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(temp)
		if err = rawps5.ExtractPack(m.PackPath, temp); err != nil {
			return nil, fmt.Errorf("无法读取原始存档：%w", err)
		}
		if err = capture(temp, "原始备份", true, m.CreatedAt*1000, nil); err != nil {
			return nil, err
		}
	}
	if err := capture(m.WorkspaceDir, action, false, time.Now().UnixMilli(), fields); err != nil {
		return nil, err
	}
	return rows, writeStoreJSON(filepath.Join(dir, "index.json"), rows)
}

func (d *Desktop) SaveVersions(workspaceID string, manual bool) ([]SaveVersion, error) {
	rt := d.externalRuntime()
	rt.operations.Lock()
	defer rt.operations.Unlock()
	m, err := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if err != nil {
		return nil, err
	}
	if manual {
		return recordVersion(m, "手动快照", true, nil)
	}
	return recordVersion(m, "本机工作副本", false, nil)
}
func (d *Desktop) UpdateSaveVersion(workspaceID, id, name, note, tags string, lock, remove bool) ([]SaveVersion, error) {
	m, e := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if e != nil {
		return nil, e
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	rows, e := loadVersions(m)
	if e != nil {
		return nil, e
	}
	if len(name) > 256 || len(note) > 2048 || len(tags) > 512 {
		return nil, errors.New("快照说明过长")
	}
	for i, v := range rows {
		if v.ID != id {
			continue
		}
		if remove {
			if v.Locked || i == len(rows)-1 {
				return nil, errors.New("已锁定的快照不能删除")
			}
			rows = append(rows[:i], rows[i+1:]...)
		} else {
			rows[i].Locked = lock || i == len(rows)-1
			rows[i].Name, rows[i].Note, rows[i].Tags = strings.TrimSpace(name), strings.TrimSpace(note), strings.TrimSpace(tags)
		}
		dir := historyDir(m)
		if e = writeStoreJSON(filepath.Join(dir, "index.json"), rows); e != nil {
			return nil, e
		}
		if remove {
			live := map[string]bool{}
			for _, row := range rows {
				for _, sum := range row.Files {
					live[sum] = true
				}
			}
			for _, sum := range v.Files {
				if !live[sum] && validVersionDigest(sum) {
					_ = os.Remove(filepath.Join(dir, "objects", sum))
				}
			}
		}
		return rows, nil
	}
	return nil, errors.New("快照不存在，请刷新")
}

func validVersionDigest(s string) bool { _, e := hex.DecodeString(s); return e == nil && len(s) == 64 }

// Create a separate complete backup. Never replace the user's active workspace,
// encrypted files, or the original archive. Hidden staging is ignored by scans.
func restoreCopy(m RawWorkspaceManifest, v SaveVersion) (string, error) {
	parent := filepath.Dir(m.DownloadDir)
	stage, e := os.MkdirTemp(parent, ".restoring-")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(stage)
	target := filepath.Join(parent, time.Now().Format("20060102-150405")+"-copy-"+rand.Text()[:6])
	source, e := os.OpenRoot(m.DownloadDir)
	if e != nil {
		return "", e
	}
	defer source.Close()
	copyOne := func(from, to, sum string) error {
		info, e := source.Lstat(from)
		if e != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("缺少文件 %s", from)
		}
		f, e := source.Open(from)
		if e != nil {
			return e
		}
		defer f.Close()
		path := filepath.Join(stage, to)
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return e
		}
		out, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		h := sha256.New()
		_, e = io.Copy(io.MultiWriter(out, h), f)
		closeErr := out.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		if sum != "" && hex.EncodeToString(h.Sum(nil)) != sum {
			return errors.New("快照文件校验失败，已取消恢复")
		}
		return nil
	}
	for _, n := range []string{"download.json", rawImportPackRel} {
		if e = copyOne(n, n, ""); e != nil {
			return "", e
		}
	}
	if _, e = source.Lstat("metadata.db"); e == nil {
		if e = copyOne("metadata.db", "metadata.db", ""); e != nil {
			return "", e
		}
	} else if !os.IsNotExist(e) {
		return "", e
	}
	// Decrypted ZIP and folder imports never had a files/ tree. Never
	// skip a missing encrypted backup for a console-linked workspace.
	var origin ps5DownloadRecord
	metadata, err := os.ReadFile(filepath.Join(stage, "download.json"))
	if err != nil || json.Unmarshal(metadata, &origin) != nil {
		return "", errors.New("原始下载记录无效")
	}
	if !origin.LocalOnly || len(origin.Files) > 0 {
		e = fs.WalkDir(source.FS(), "files", func(n string, d fs.DirEntry, e error) error {
			if e != nil || d.IsDir() {
				return e
			}
			return copyOne(n, n, "")
		})
		if e != nil {
			return "", e
		}
	}
	if len(v.Files) == 0 {
		return "", errors.New("快照为空")
	}
	for n, sum := range v.Files {
		local, err := filepath.Localize(n)
		if err != nil || !strings.HasPrefix(n, "image-") || !validVersionDigest(sum) {
			return "", errors.New("无效快照路径")
		}
		if e = copyOne("local/versions/objects/"+sum, filepath.Join(rawWorkspaceRel, local), sum); e != nil {
			return "", e
		}
	}
	// The new directory is a new local library entry. The encrypted data
	// and original pack are byte-identical, and each keeps its own workspace.
	recordPath := filepath.Join(stage, "download.json")
	var record map[string]json.RawMessage
	if json.Unmarshal(metadata, &record) != nil || record == nil {
		return "", errors.New("原始下载记录无效")
	}
	m.CreatedAt = time.Now().Unix()
	record["createdAt"], _ = json.Marshal(m.CreatedAt)
	if err = writeStoreJSON(recordPath, record); err != nil {
		return "", err
	}
	m.DownloadDir = target
	m.ID = rawWorkspaceID(target)
	m.WorkspaceDir = filepath.Join(target, rawWorkspaceRel)
	m.PackPath = filepath.Join(target, rawImportPackRel)
	if e = writeRawWorkspaceManifest(filepath.Join(stage, rawWorkspaceRel), m); e != nil {
		return "", e
	}
	if e = os.Rename(stage, target); e != nil {
		return "", e
	}
	return target, nil
}

func (d *Desktop) RestoreSaveVersion(workspaceID, id string) (logResult string, logErr error) {
	defer d.logs.operation("workspace", "恢复存档版本")(&logErr)
	m, e := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if e != nil {
		return "", e
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	rows, e := loadVersions(m)
	if e != nil {
		return "", e
	}
	for _, v := range rows {
		if v.ID == id {
			return restoreCopy(m, v)
		}
	}
	return "", errors.New("没有找到快照")
}

func recordUploadedVersion(link ps5UploadLinkage, archive string) error {
	m, err := readRawWorkspaceManifest(link.WorkspaceDir)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(link.WorkspaceDir), ".sent-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = rawps5.ExtractPack(archive, dir); err != nil {
		return err
	}
	m.WorkspaceDir = dir
	m.DownloadDir = link.DownloadDir
	m.PackPath = link.PackPath
	_, err = recordVersion(m, "已传回 PS5", true, nil)
	return err
}
