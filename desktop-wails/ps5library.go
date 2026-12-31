package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"xcsavebeta/rawps5"
)

// Import is offline. The only action that can send a local image to the
// configured save service is the separate, explicit decrypt request.
func (d *Desktop) ImportPS5Local(source string) (logResult PS5Backup, logErr error) {
	defer d.logs.operation("library", "导入本地存档")(&logErr)
	return d.ps5transfer.importLocal(source)
}

func (d *Desktop) DecryptPS5Backup(ctx context.Context, id, scope, title, image string) (logResult PS5Backup, logErr error) {
	defer d.logs.operation("decrypt", "存档库解密", logScope(scope))(&logErr)
	if d.accountAuthorization() == "" {
		return PS5Backup{}, fmt.Errorf("请先登录再使用在线解密")
	}
	m := d.ps5transfer
	if _, _, ok := m.garlic.credentials(); !ok {
		return PS5Backup{}, fmt.Errorf("请先在设置中连接存档服务，再解密这份备份")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	return m.decryptBackup(ctx, id, scope, title, image)
}

func (m *ps5TransferManager) beginLibrary(kind ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run != nil || m.uploadRun != nil || m.libraryBusy {
		return fmt.Errorf("另一项存档操作尚未完成，请稍后再试")
	}
	m.libraryBusy = true
	name := "import"
	if len(kind) > 0 {
		name = kind[0]
	}
	now := time.Now().UnixMilli()
	m.libraryProgress = LibraryProgress{Active: true, Kind: name, Phase: "preparing", StartedAt: now, PhaseStartedAt: now, UpdatedAt: now}
	return nil
}
func (m *ps5TransferManager) finishLibrary(result ...error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.libraryBusy = false
	m.libraryProgress.Active = false
	m.libraryProgress.Phase = "complete"
	if len(result) > 0 && result[0] != nil {
		m.libraryProgress.Phase = "failed"
	}
	m.libraryProgress.UpdatedAt = time.Now().UnixMilli()
}

// Publish download.json last so a failed job cannot replace a workspace
// or expose a partially written backup to the library.
func (m *ps5TransferManager) createLibraryCopy(record ps5DownloadRecord, prepare func(string) (RawWorkspaceManifest, error)) (PS5Backup, error) {
	dir, err := m.newDownloadDirectory(record)
	if err != nil {
		return PS5Backup{}, err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(dir)
		}
	}()
	w, err := prepare(dir)
	if err != nil {
		return PS5Backup{}, err
	}
	if w.WorkspaceDir != "" {
		record.Workspace = filepath.ToSlash(rawWorkspaceRel)
		record.DetectedTitles = rawTitlesForStatus(w)
	}
	root, err := m.effectiveBackupRoot()
	if err != nil {
		return PS5Backup{}, err
	}
	if err = record.writeManifest(dir); err != nil {
		return PS5Backup{}, err
	}
	b, ok := loadPS5Backup(dir, root, m.resolveModuleManifest)
	if !ok {
		return PS5Backup{}, fmt.Errorf("无法读取新建的存档记录，原文件未更改")
	}
	published = true
	return b, nil
}

func (m *ps5TransferManager) importLocal(source string) (result PS5Backup, resultErr error) {
	if err := m.beginLibrary(); err != nil {
		return PS5Backup{}, err
	}
	defer func() { m.finishLibrary(resultErr) }()
	if strings.EqualFold(filepath.Base(source), "download.json") {
		source = filepath.Dir(source)
	}
	if fileExists(filepath.Join(source, "download.json")) {
		return m.importBackupFolder(source)
	}
	root, err := m.effectiveBackupRoot()
	if err != nil {
		return PS5Backup{}, err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return PS5Backup{}, err
	}
	stage, err := os.MkdirTemp(root, ".import-*")
	if err != nil {
		return PS5Backup{}, err
	}
	defer os.RemoveAll(stage)
	images, err := rawps5.ImportLocal(source, stage)
	if err != nil {
		return PS5Backup{}, err
	}
	record := ps5DownloadRecord{Schema: 1, Raw: true, LocalOnly: true, Owner: "imported", OwnerName: "本地导入", CreatedAt: time.Now().Unix()}
	for i, im := range images {
		id := int64(i + 1)
		if im.TitleID == "" {
			im.TitleID = "UNKNOWN"
		}
		if im.Local != "" {
			im.Title = "待解密存档"
			record.Files = append(record.Files, ps5DownloadFileRecord{EntryID: id, RemotePath: im.Leaf, Image: true, Size: im.Size, SHA256: im.Digest, Local: im.Local})

		}
		record.Entries = append(record.Entries, PS5TransferSave{ID: id, Path: im.Leaf, TitleID: im.TitleID, TitleName: im.Title, Owner: record.Owner, Size: im.Size})
	}
	return m.createLibraryCopy(record, func(dir string) (RawWorkspaceManifest, error) {
		if len(record.Files) > 0 {
			return RawWorkspaceManifest{}, os.Rename(filepath.Join(stage, "files"), filepath.Join(dir, "files"))
		}
		if err := os.Rename(filepath.Join(stage, "local"), filepath.Join(dir, "local")); err != nil {
			return RawWorkspaceManifest{}, err
		}
		return buildRawWorkspace(dir, filepath.Join(dir, "local", "imported.zip"), record, rawImageInputs(record), m.moduleRoute)
	})
}

// Restrict reads to the selected directory. In particular, do not follow
// absolute paths in a download.json supplied with external files.
func readLibraryRecord(root *os.Root) (ps5DownloadRecord, error) {
	var r ps5DownloadRecord
	info, err := root.Lstat("download.json")
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return r, fmt.Errorf("下载记录不存在或过大")
	}
	b, err := root.ReadFile("download.json")
	if err != nil || json.Unmarshal(b, &r) != nil || r.Schema < 1 || len(r.Files) == 0 || len(r.Files) > 4096 {
		return r, fmt.Errorf("缺少完整的原始镜像记录。已解密的备份请直接导入工作区文件夹")
	}
	return r, nil
}

// Keep whole entries (including unselected files) for a later restore.
// Restrict only the images actually sent to the service.
func selectLibraryRecord(r ps5DownloadRecord, scope, title, image string) (ps5DownloadRecord, []ps5DownloadFileRecord, error) {
	if (scope == decryptSlot) != (image != "") {
		return r, nil, fmt.Errorf("请选择有效的解密槽位")
	}
	entries, err := ps5DownloadEntries(r.Entries, r.Owner, scope, title)
	if err != nil {
		return r, nil, err
	}
	ids := map[int64]bool{}
	for _, entry := range entries {
		if ids[entry.ID] {
			return r, nil, fmt.Errorf("下载记录包含重复的存档条目")
		}
		ids[entry.ID] = true
	}
	r.Entries = entries
	r.Raw = true
	r.ModuleID, r.ModuleName, r.Workspace, r.Metadata = "", "", "", ""
	r.DetectedTitles = nil
	r.DecryptScope, r.SelectedImage = scope, image
	r.CreatedAt = time.Now().Unix()
	files, headers := r.Files, r.FinalHeaders
	r.Files, r.FinalHeaders = nil, nil
	var selected []ps5DownloadFileRecord
	for _, f := range files {
		if !ids[f.EntryID] {
			continue
		}
		r.Files = append(r.Files, f)
		if r.editableImage(f) {
			if !strings.HasPrefix(ps5UploadSafeLeaf(f.RemotePath), "sdimg_") {
				return r, nil, fmt.Errorf("原始镜像名称无效")
			}
			selected = append(selected, f)
		}
	}
	if len(selected) == 0 || scope == decryptSlot && len(selected) != 1 {
		return r, nil, fmt.Errorf("找不到唯一匹配的原始镜像，请刷新存档库")
	}
	for _, h := range headers {
		if ids[h.EntryID] {
			r.FinalHeaders = append(r.FinalHeaders, h)
		}
	}
	return r, selected, nil
}

func copyLibraryFile(source *os.Root, dir string, f ps5DownloadFileRecord) error {
	if path.Dir(f.Local) != "files" || path.Clean(f.Local) != f.Local || strings.Contains(f.Local, "\\") || !filepath.IsLocal(f.Local) || f.Size < 0 || f.Size > 1<<30 || len(f.SHA256) != 64 {
		return fmt.Errorf("下载记录中的文件路径、大小或校验值无效")
	}
	fi, err := source.Lstat(f.Local)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != f.Size {
		return fmt.Errorf("原始文件缺失或大小已变化，请检查备份")
	}
	in, err := source.Open(f.Local)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(filepath.Join(dir, f.Local), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, f.Size+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n != f.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), f.SHA256) {
		return fmt.Errorf("原始文件校验失败，请检查备份")
	}
	return nil
}
func copyLibraryFiles(root *os.Root, dir string, r ps5DownloadRecord) error {
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		return err
	}
	for _, f := range r.Files {
		if err := copyLibraryFile(root, dir, f); err != nil {
			return err
		}
	}
	if !r.LocalOnly {
		if info, err := root.Lstat("metadata.db"); !os.IsNotExist(err) {
			if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 {
				return fmt.Errorf("无法读取本地备份的主机目录")
			}
			b, err := root.ReadFile("metadata.db")
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "metadata.db"), b, 0600)
		}
	}
	return nil
}

func (m *ps5TransferManager) decryptBackup(ctx context.Context, id, scope, title, image string) (result PS5Backup, resultErr error) {
	if err := m.beginLibrary("decrypt"); err != nil {
		return PS5Backup{}, err
	}
	defer func() { m.finishLibrary(resultErr) }()
	backups, err := m.listBackups()
	if err != nil {
		return PS5Backup{}, err
	}
	var source string
	for _, b := range backups {
		if b.ID == id && b.HasRawBackup {
			source = b.DownloadDir
			break
		}
	}
	if source == "" {
		return PS5Backup{}, fmt.Errorf("当前存档库没有找到这份原始备份，请刷新列表")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return PS5Backup{}, err
	}
	defer root.Close()
	r, err := readLibraryRecord(root)
	if err != nil {
		return PS5Backup{}, err
	}
	r, chosen, err := selectLibraryRecord(r, scope, title, image)
	if err != nil {
		return PS5Backup{}, err
	}
	if !r.LocalOnly {
		if _, e := root.Lstat("metadata.db"); e == nil {
			r.Metadata = "metadata.db"
		}
	}
	return m.createLibraryCopy(r, func(dir string) (RawWorkspaceManifest, error) {
		m.libraryPhase("copying")
		if err := copyLibraryFiles(root, dir, r); err != nil {
			return RawWorkspaceManifest{}, err
		}
		if err := ctx.Err(); err != nil {
			return RawWorkspaceManifest{}, err
		}
		file, names, originals, err := m.decryptImages(ctx, dir, chosen, func(string) { m.libraryPhase("preparing") }, m.libraryDecryptProgress)
		if err != nil {
			return RawWorkspaceManifest{}, err
		}
		if err := ctx.Err(); err != nil {
			return RawWorkspaceManifest{}, err
		}
		m.libraryPhase("importing")
		w, err := m.importRawDownload(dir, filepath.Join(dir, rawImportPackRel), file, names, originals, r)
		if err != nil {
			return RawWorkspaceManifest{}, err
		}
		return w, ctx.Err()
	})
}

// A manually selected download from another folder is an image source only.
// Do not trust its host address, registry, pairing or upload headers.
func (m *ps5TransferManager) importBackupFolder(source string) (PS5Backup, error) {
	root, err := os.OpenRoot(source)
	if err != nil {
		return PS5Backup{}, err
	}
	defer root.Close()
	original, err := readLibraryRecord(root)
	if err != nil {
		return PS5Backup{}, err
	}
	r := ps5DownloadRecord{Schema: 1, Raw: true, LocalOnly: true, Owner: "imported", OwnerName: "本地导入", CreatedAt: time.Now().Unix()}
	titles := map[int64]PS5TransferSave{}
	for _, e := range original.Entries {
		titles[e.ID] = e
	}
	var total int64
	for _, f := range original.Files {
		if !f.Image {
			continue
		}
		title, ok := titles[f.EntryID]
		name := ps5UploadSafeLeaf(f.RemotePath)
		if !ok || !strings.HasPrefix(name, "sdimg_") || f.Size <= 0 || f.Size > 512<<20 || total+f.Size > 1<<30 {
			return PS5Backup{}, fmt.Errorf("原始镜像记录无效或超过大小限制")
		}
		total += f.Size
		id := int64(len(r.Files) + 1)
		r.Entries = append(r.Entries, PS5TransferSave{ID: id, TitleID: title.TitleID, TitleName: title.TitleName, Owner: r.Owner, Size: f.Size})
		r.Files = append(r.Files, ps5DownloadFileRecord{EntryID: id, Image: true, RemotePath: name, Local: f.Local, Size: f.Size, SHA256: f.SHA256})
	}
	if len(r.Files) == 0 {
		return PS5Backup{}, fmt.Errorf("备份未包含原始镜像，请选择已解密的工作区文件夹")
	}
	return m.createLibraryCopy(r, func(dir string) (RawWorkspaceManifest, error) {
		return RawWorkspaceManifest{}, copyLibraryFiles(root, dir, r)
	})
}
