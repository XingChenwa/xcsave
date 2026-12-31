package consolecore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xcsavebeta/rawps5"
	"xcsavebeta/sfo"
)

// ModuleWorkspace grants a registered editable copy to the independent editor.
// It never returns encrypted originals or an arbitrary path supplied by a UI.
func ModuleWorkspace(backupID string) (path, id string, err error) {
	c := active
	c.operations.Lock()
	defer c.operations.Unlock()
	c.mu.Lock()
	busy := c.status.Busy || c.workerID != ""
	c.mu.Unlock()
	if busy {
		return "", "", errors.New("主机任务进行中，请完成后打开编辑器")
	}
	r, err := c.loadRecord(backupID)
	if err != nil {
		return "", "", err
	}
	dir, _ := c.backupDir(backupID)
	expected := filepath.Join(dir, "workspace")
	if filepath.Clean(r.Backup.WorkspacePath) != expected || r.Backup.WorkspaceID != backupID {
		return "", "", errors.New("工作副本来源记录不匹配")
	}
	if _, err := safeJoin(dir, "workspace/workspace.json"); err != nil {
		return "", "", err
	}
	if err := validateWorkspaceRoots(r); err != nil {
		return "", "", err
	}
	return expected, backupID, nil
}

func (c *coordinator) download(ctx context.Context, id string, q request) error {
	if !userID.MatchString(q.Owner) || !titleID.MatchString(q.TitleID) {
		return errors.New("请选择有效的主机用户和游戏")
	}
	c.mu.Lock()
	session := c.session
	cancelSession := c.sessionCancel
	console := c.selected
	metadata := c.metadata
	metaHash := c.metadataHash
	available := append([]Entry{}, c.status.Entries...)
	users := append([]User{}, c.status.Users...)
	c.mu.Unlock()
	if session == nil {
		return errors.New("目录会话已关闭，请重新读取主机目录")
	}
	defer func() {
		session.Close()
		if cancelSession != nil {
			cancelSession()
		}
		c.mu.Lock()
		if c.session == session {
			c.session = nil
			c.sessionCancel = nil
		}
		c.mu.Unlock()
	}()
	selection := map[int64]bool{}
	for _, entry := range q.EntryIDs {
		if selection[entry] {
			return errors.New("存档目录选择重复")
		}
		selection[entry] = true
	}
	chosen := []Entry{}
	for _, entry := range available {
		if entry.Owner == q.Owner && entry.TitleID == q.TitleID && (len(selection) == 0 || selection[entry.ID]) {
			chosen = append(chosen, entry)
		}
	}
	if len(chosen) == 0 || len(selection) > 0 && len(chosen) != len(selection) {
		return errors.New("所选目录不属于这位用户和游戏")
	}
	backupID := randomID()
	dir, _ := c.backupDir(backupID)
	if err := ensureDirectory(filepath.Join(dir, "files")); err != nil {
		return err
	}
	meta, err := os.ReadFile(metadata)
	if err != nil || hashBytes(meta) != metaHash {
		return errors.New("主机目录快照已改变，请重新读取")
	}
	if err = writeAtomic(filepath.Join(dir, "metadata.db"), meta); err != nil {
		return err
	}
	r := record{Backup: Backup{ID: backupID, CreatedAt: time.Now().Unix(), Console: console, Owner: q.Owner, TitleID: q.TitleID, Title: chosen[0].Title, WorkspaceID: backupID, WorkspacePath: filepath.Join(dir, "workspace"), PackPath: filepath.Join(dir, "imported.zip")}, Entries: chosen, Users: users, Files: []fileRecord{}, Images: []imageRecord{}, FinalHeaders: map[int64][]byte{}, Registries: map[uint32][]byte{}, MetadataHash: metaHash}
	uid, _ := strconv.ParseUint(q.Owner, 16, 32)
	registry, err := session.ReadRegistry(ctx, uint32(uid))
	if err != nil {
		return err
	}
	if len(registry) > 0 {
		r.Registries[uint32(uid)] = registry
	}
	var downloaded int64
	for i, entry := range chosen {
		base := downloaded
		value, err := session.DownloadEntry(ctx, entry.ID, entry.Path, filepath.Join(dir, "files"), func(done, total int64) {
			c.update(id, "downloading", "正在备份主机存档", &Progress{Phase: "download", BytesDone: base + done, BytesTotal: base + total, FilesDone: i, FilesTotal: len(chosen)})
		})
		if err != nil {
			return err
		}
		for _, file := range value.Files {
			rel, err := filepath.Rel(dir, file.LocalPath)
			if err != nil {
				return err
			}
			r.Files = append(r.Files, fileRecord{EntryID: entry.ID, RemotePath: file.Path, Local: filepath.ToSlash(rel), Size: file.Size, SHA256: file.SHA256, Header: append([]byte(nil), file.Header...), Image: file.Image})
			downloaded += file.Size
			if downloaded > 1<<30 {
				return errors.New("本次备份超过 1 GiB")
			}
			if file.Image {
				r.Images = append(r.Images, imageRecord{Index: len(r.Images), Name: filepath.Base(file.Path), EntryID: entry.ID, FileLocal: filepath.ToSlash(rel), OriginalHash: file.SHA256, OriginalSize: file.Size})
			}
		}
		r.FinalHeaders[entry.ID] = append([]byte(nil), value.FinalHeader...)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = session.Finish(ctx)
	session.Close()
	if len(r.Images) == 0 {
		return errors.New("所选目录中没有可处理的存档镜像")
	}
	if err := ensureDirectory(filepath.Join(dir, "decrypted")); err != nil {
		return err
	}
	if err := ensureDirectory(r.Backup.WorkspacePath); err != nil {
		return err
	}
	manifestImages := []map[string]any{}
	for i := range r.Images {
		image := &r.Images[i]
		input, err := safeJoin(dir, image.FileLocal)
		if err != nil {
			return err
		}
		result := filepath.Join(dir, "decrypted", fmt.Sprintf("%03d-result.zip", i))
		c.update(id, "decrypting", fmt.Sprintf("正在处理第 %d/%d 个镜像", i+1, len(r.Images)), &Progress{Phase: "decrypt", FilesDone: i, FilesTotal: len(r.Images)})
		if err = c.fileService(ctx, id, "decrypt", input, image.Name, result, "", ""); err != nil {
			return err
		}
		pack := filepath.Join(dir, "decrypted", fmt.Sprintf("%03d-import.zip", i))
		if _, err = rawps5.BuildSingleSlotPack(result, pack, []string{image.Name}, []string{image.Name}); err != nil {
			return err
		}
		part := filepath.Join(dir, "decrypted", fmt.Sprintf("%03d-workspace", i))
		if err = rawps5.ExtractPack(pack, part); err != nil {
			return err
		}
		source := filepath.Join(part, "image-000")
		prefix := fmt.Sprintf("image-%03d", i)
		destination := filepath.Join(r.Backup.WorkspacePath, prefix)
		if err = os.Rename(source, destination); err != nil {
			return err
		}
		metadata, err := sfo.ReadFile(filepath.Join(destination, image.Name, "sce_sys", "param.sfo"))
		if err != nil {
			return err
		}
		if metadata.TitleID() != q.TitleID {
			return errors.New("解密结果的游戏编号与所选目录不一致")
		}
		if metadata.AccountID() == "" {
			return errors.New("解密结果缺少同槽账号元数据")
		}
		image.SFOSHA256, err = hashFile(filepath.Join(destination, image.Name, "sce_sys", "param.sfo"))
		if err != nil {
			return err
		}
		hash, size, count, err := imageHash(filepath.Join(destination, image.Name))
		if err != nil {
			return err
		}
		image.WorkspaceHash = hash
		r.Backup.Files += count
		r.Backup.Bytes += size
		manifestImages = append(manifestImages, map[string]any{"index": i, "prefix": prefix, "leaf": image.Name, "titleId": q.TitleID})
	}
	r.Backup.Images = len(r.Images)
	if r.Backup.Title == "" {
		r.Backup.Title = q.TitleID
	}
	manifest := map[string]any{"id": backupID, "host": "ps5", "localOnly": false, "source": "console", "images": manifestImages}
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	if err = writeAtomic(filepath.Join(r.Backup.WorkspacePath, "workspace.json"), raw); err != nil {
		return err
	}
	if err = rawps5.WritePack(r.Backup.WorkspacePath, r.Backup.PackPath); err != nil {
		return err
	}
	if err = c.saveRecord(r); err != nil {
		return err
	}
	backups, err := c.listBackups()
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.status.OperationID == id {
		c.status.Backups = backups
		c.status.WorkspaceID = backupID
		c.status.WorkspacePath = r.Backup.WorkspacePath
		c.status.State = "downloaded"
		c.status.Message = "存档已备份并准备为可编辑工作副本"
	}
	c.mu.Unlock()
	return nil
}

func selectedImagePath(r record, image imageRecord) string {
	return filepath.Join(r.Backup.WorkspacePath, fmt.Sprintf("image-%03d", image.Index), image.Name)
}
func knownImageRoots(r record) map[string]bool {
	out := map[string]bool{}
	for _, image := range r.Images {
		out[fmt.Sprintf("image-%03d", image.Index)+"/"+image.Name] = true
	}
	return out
}
func validateWorkspaceRoots(r record) error {
	rootInfo, err := os.Lstat(r.Backup.WorkspacePath)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("工作副本目录无效")
	}
	for _, image := range r.Images {
		if _, err := safeJoin(r.Backup.WorkspacePath, fmt.Sprintf("image-%03d/", image.Index)+image.Name); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(r.Backup.WorkspacePath)
	if err != nil {
		return err
	}
	known := knownImageRoots(r)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "image-") {
			continue
		}
		leaves, err := os.ReadDir(filepath.Join(r.Backup.WorkspacePath, entry.Name()))
		if err != nil {
			return err
		}
		for _, leaf := range leaves {
			if !known[entry.Name()+"/"+leaf.Name()] {
				return errors.New("工作副本新增了不属于本次备份的镜像")
			}
		}
	}
	return nil
}
