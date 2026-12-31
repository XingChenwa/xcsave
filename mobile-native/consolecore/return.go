package consolecore

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"xcsavebeta/ps5"
	"xcsavebeta/rawps5"
	"xcsavebeta/sfo"
)

func (c *coordinator) verifyOriginals(r record) error {
	dir, err := c.backupDir(r.Backup.ID)
	if err != nil {
		return err
	}
	if r.Backup.WorkspacePath != filepath.Join(dir, "workspace") || r.Backup.PackPath != filepath.Join(dir, "imported.zip") {
		return errors.New("备份记录路径无效")
	}
	metadata, err := safeJoin(dir, "metadata.db")
	if err != nil {
		return err
	}
	sum, err := hashFile(metadata)
	if err != nil || sum != r.MetadataHash {
		return errors.New("原始主机目录已改变，拒绝传回")
	}
	for _, file := range r.Files {
		path, err := safeJoin(dir, file.Local)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil || info.Size() != file.Size {
			return errors.New("原始备份大小已改变")
		}
		sum, err := hashFile(path)
		if err != nil || sum != file.SHA256 {
			return errors.New("原始备份摘要已改变")
		}
	}
	_, err = inspectMetadata(metadata, r, nil, false)
	return err
}
func workspaceState(r record) (string, []ChangedImage, int, int64, error) {
	if err := validateWorkspaceRoots(r); err != nil {
		return "", nil, 0, 0, err
	}
	parts := []string{}
	changed := []ChangedImage{}
	files := 0
	var total int64
	for _, image := range r.Images {
		root := selectedImagePath(r, image)
		meta := filepath.Join(root, "sce_sys", "param.sfo")
		sum, err := hashFile(meta)
		if err != nil || sum != image.SFOSHA256 {
			return "", nil, 0, 0, errors.New("同槽 param.sfo 已变动，拒绝跨账号或跨游戏传回")
		}
		hash, size, count, err := imageHash(root)
		if err != nil {
			return "", nil, 0, 0, err
		}
		parts = append(parts, fmt.Sprintf("%d:%s", image.Index, hash))
		files += count
		total += size
		if hash != image.WorkspaceHash {
			changed = append(changed, ChangedImage{Index: image.Index, Name: image.Name, BeforeSize: image.OriginalSize, Size: size})
		}
	}
	return hashBytes([]byte(strings.Join(parts, "|"))), changed, files, total, nil
}
func (c *coordinator) preview(backupID string) (Preview, error) {
	c.mu.Lock()
	busy := c.status.Busy || c.workerID != ""
	c.mu.Unlock()
	if busy {
		return Preview{}, errors.New("请先结束当前主机任务")
	}
	r, err := c.loadRecord(backupID)
	if err != nil {
		return Preview{}, err
	}
	if err = c.verifyOriginals(r); err != nil {
		return Preview{}, err
	}
	hash, changed, files, total, err := workspaceState(r)
	if err != nil {
		return Preview{}, err
	}
	if len(changed) == 0 {
		return Preview{}, errors.New("工作副本没有需要传回的修改")
	}
	dir, _ := c.backupDir(backupID)
	stage := filepath.Join(dir, "returns", randomID())
	if err = ensureDirectory(stage); err != nil {
		return Preview{}, err
	}
	pack := filepath.Join(stage, "edited.zip")
	if err = rawps5.WritePack(r.Backup.WorkspacePath, pack); err != nil {
		return Preview{}, err
	}
	packHash, err := hashFile(pack)
	if err != nil {
		return Preview{}, err
	}
	check, _, _, _, err := workspaceState(r)
	if err != nil || check != hash {
		return Preview{}, errors.New("生成预览时工作副本改变，请重试")
	}
	value := Preview{BackupID: backupID, ConfirmationToken: randomID(), ExpiresAt: time.Now().Add(10 * time.Minute).Unix(), ChangedImages: changed, Files: files, Bytes: total, Hash: hash}
	c.mu.Lock()
	c.previews[backupID] = preparedPreview{Value: value, Record: r, PackPath: pack, PackHash: packHash, Directory: stage, Created: time.Now()}
	c.status.Preview = &value
	c.mu.Unlock()
	return value, nil
}

type reservedFile struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Hash    string `json:"hash"`
	Size    int64  `json:"size"`
}

func (c *coordinator) returnBackup(ctx context.Context, id string, q request) (failure error) {
	c.mu.Lock()
	prepared, ok := c.previews[q.BackupID]
	if ok {
		delete(c.previews, q.BackupID)
		c.status.Preview = nil
	}
	c.mu.Unlock()
	if !ok || q.ConfirmationToken != prepared.Value.ConfirmationToken || time.Now().Unix() > prepared.Value.ExpiresAt {
		return errors.New("传回预览已失效，请重新预览并确认")
	}
	r := prepared.Record
	if err := c.verifyOriginals(r); err != nil {
		return err
	}
	hash, changed, _, _, err := workspaceState(r)
	if err != nil {
		return err
	}
	if hash != prepared.Value.Hash {
		return errors.New("确认后工作副本发生变化，请重新预览")
	}
	packHash, err := hashFile(prepared.PackPath)
	if err != nil || packHash != prepared.PackHash {
		return errors.New("预览归档发生变化，请重新生成预览")
	}
	if err = c.retryReceipts(ctx, id); err != nil {
		return err
	}
	var identity struct {
		SignedIn bool   `json:"signedIn"`
		Account  string `json:"account"`
	}
	if err = c.callService(ctx, id, "identity", nil, &identity); err != nil {
		return err
	}
	if !identity.SignedIn || identity.Account == "" {
		return errors.New("请先连接存档服务")
	}
	selected := map[int]bool{}
	for _, image := range changed {
		selected[image.Index] = true
	}
	account := ""
	dir, _ := c.backupDir(r.Backup.ID)
	expectedAccount, err := inspectMetadata(filepath.Join(dir, "metadata.db"), r, nil, false)
	if err != nil {
		return err
	}
	workspaces := map[int]string{}
	files := []reservedFile{}
	var originalBytes int64
	for _, image := range r.Images {
		if !selected[image.Index] {
			continue
		}
		meta, e := sfo.ReadFile(filepath.Join(selectedImagePath(r, image), "sce_sys", "param.sfo"))
		if e != nil {
			return e
		}
		if account == "" {
			account = meta.AccountID()
		} else if account != meta.AccountID() {
			return errors.New("传回镜像的账号不一致")
		}
		work := filepath.Join(prepared.Directory, fmt.Sprintf("%03d-workspace.zip", image.Index))
		if _, e = rawps5.BuildUploadWorkspace(prepared.PackPath, fmt.Sprintf("image-%03d", image.Index), image.Name, work, expectedAccount); e != nil {
			return e
		}
		workspaces[image.Index] = work
		files = append(files, reservedFile{image.Name, time.Unix(r.Backup.CreatedAt, 0).UTC().Format("20060102-150405"), image.OriginalHash, image.OriginalSize})
		originalBytes += image.OriginalSize
	}
	if len(files) < 1 || len(files) > 64 || originalBytes > 512<<20 {
		return errors.New("一次传回要求 1–64 个镜像且原镜像合计不超过 512 MiB")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	fileManifest, err := json.Marshal(files)
	if err != nil {
		return err
	}
	batch := hashBytes([]byte(r.Backup.Console.HostID + "|" + account + "|" + string(fileManifest) + "|" + prepared.Value.Hash))
	var lease reservation
	if err = c.callService(ctx, id, "reserve", map[string]any{"device": hashBytes([]byte(r.Backup.Console.HostID)), "account": hashBytes([]byte(account)), "batch": batch, "files": files}, &lease); err != nil {
		return err
	}
	if !hexID.MatchString(lease.SID) || lease.Artifact == "" || lease.Account != identity.Account {
		return errors.New("存档服务预占信息或账号发生变化")
	}
	r.Reservation = &lease
	r.Backup.PendingReceipt = true
	r.Confirmed = false
	r.Abandoned = false
	if err = c.saveRecord(r); err != nil {
		_ = c.callService(ctx, id, "release", map[string]any{"sid": lease.SID, "artifact": lease.Artifact, "account": lease.Account}, nil)
		return err
	}
	defer func() {
		if failure != nil && !r.Confirmed {
			r.Abandoned = true
			_ = c.saveRecord(r)
			cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			if e := c.settle(cleanup, id+"-release", &r); e == nil {
				_ = c.saveRecord(r)
			}
		}
	}()
	replacements := map[string]string{}
	sizes := map[string]int64{}
	for _, image := range r.Images {
		if !selected[image.Index] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		c.update(id, "encrypting", fmt.Sprintf("正在处理传回镜像 %s", image.Name), &Progress{Phase: "encrypt", FilesTotal: len(changed)})
		archive := filepath.Join(prepared.Directory, fmt.Sprintf("%03d-encrypted.zip", image.Index))
		if err = c.fileService(ctx, id, "encrypt", workspaces[image.Index], "workspace.zip", archive, account, lease.SID); err != nil {
			return err
		}
		staged := filepath.Join(prepared.Directory, fmt.Sprintf("%03d-", image.Index)+image.Name)
		size, e := extractSingleImage(archive, staged)
		if e != nil {
			return e
		}
		roundtrip := filepath.Join(prepared.Directory, fmt.Sprintf("%03d-roundtrip.zip", image.Index))
		if err = c.fileService(ctx, id, "decrypt", staged, image.Name, roundtrip, "", lease.SID); err != nil {
			return err
		}
		if err = rawps5.VerifyUploadRoundTrip(workspaces[image.Index], roundtrip, image.Name); err != nil {
			return fmt.Errorf("服务回读校验失败：%w", err)
		}
		replacements[image.FileLocal] = staged
		sizes[image.FileLocal] = size
	}
	current, _, _, _, err := workspaceState(r)
	if err != nil || current != prepared.Value.Hash {
		return errors.New("服务处理期间工作副本改变，已取消本次传回")
	}
	if err = c.verifyOriginals(r); err != nil {
		return err
	}
	payload, err := c.returnPayload(r, prepared.Directory, replacements, sizes)
	if err != nil {
		return err
	}
	console := r.Backup.Console
	c.mu.Lock()
	ports := c.localPorts
	profile := c.network.Snapshot()
	c.mu.Unlock()
	commandPort, dataPort, discoveryPort := console.ControlPort, console.DataPort, console.DiscoveryPort
	if ports.LocalControlPort != 0 {
		commandPort = ports.LocalControlPort
	}
	if ports.LocalDataPort != 0 {
		dataPort = ports.LocalDataPort
	}
	if ports.LocalDiscoveryPort != 0 {
		discoveryPort = ports.LocalDiscoveryPort
	}
	c.update(id, "waiting_console", "请在 PS5 数据传输列表选择 xcsave，确认接收这些存档", nil)
	err = ps5.ServeUploadSource(ctx, ps5.UploadSourceConfig{Network: profile, Host: console.Host, HostID: console.HostID, Firmware: console.Firmware, Name: "xcsave", CommandPort: commandPort, DataPort: dataPort, DiscoveryPort: discoveryPort, Announce: ports.LocalDiscoveryPort != 0 && ports.LocalDiscoveryPort != ps5.DefaultDiscoveryPort}, c.deriveWithSession(ctx, id, lease.SID), payload, func(value ps5.UploadSourceProgress) {
		c.update(id, value.Stage, "正在将已确认的副本传回主机", &Progress{Phase: "return", BytesDone: value.BytesDone, BytesTotal: value.BytesTotal, FilesDone: value.FilesDone, FilesTotal: value.FilesTotal})
	})
	if err != nil {
		return err
	}
	r.Confirmed = true
	r.Abandoned = false
	if err = c.saveRecord(r); err != nil {
		return err
	}
	settle, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if err = c.settle(settle, id, &r); err != nil {
		c.update(id, "returned_pending_receipt", "主机已确认传回；服务回执待重试，不会重复上传", nil)
		return nil
	}
	if err = c.saveRecord(r); err != nil {
		return err
	}
	backups, _ := c.listBackups()
	c.mu.Lock()
	c.status.Backups = backups
	c.mu.Unlock()
	c.update(id, "returned", "主机已确认存档传回，服务回执已完成", nil)
	return nil
}
func (c *coordinator) settle(ctx context.Context, id string, r *record) error {
	if r.Reservation == nil {
		return nil
	}
	lease := *r.Reservation
	op, want := "receipt", "sealed"
	if !r.Confirmed {
		if !r.Abandoned {
			return errors.New("主机尚未确认，预占记录保留")
		}
		op, want = "release", "released"
	}
	var result struct {
		State string `json:"state"`
	}
	if err := c.callService(ctx, id, op, map[string]any{"sid": lease.SID, "artifact": lease.Artifact, "account": lease.Account}, &result); err != nil {
		return err
	}
	if result.State != want {
		return errors.New("存档服务尚未确认回执")
	}
	r.Reservation = nil
	r.Backup.PendingReceipt = false
	return nil
}
func (c *coordinator) retryReceipts(ctx context.Context, id string) error {
	backups, err := c.listBackups()
	if err != nil {
		return err
	}
	for _, backup := range backups {
		r, err := c.loadRecord(backup.ID)
		if err != nil {
			return err
		}
		if r.Reservation == nil {
			continue
		}
		if !r.Confirmed && !r.Abandoned {
			return errors.New("存在未确认的旧传回预占，请先检查该备份")
		}
		if err = c.settle(ctx, id, &r); err != nil {
			return err
		}
		if err = c.saveRecord(r); err != nil {
			return err
		}
	}
	backups, err = c.listBackups()
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.status.OperationID == id {
		c.status.Backups = backups
	}
	c.mu.Unlock()
	c.update(id, "receipts_settled", "待处理的服务回执已完成", nil)
	return nil
}

func (c *coordinator) abandonReturn(ctx context.Context, id, backupID string) error {
	r, err := c.loadRecord(backupID)
	if err != nil {
		return err
	}
	if r.Reservation == nil {
		return errors.New("该备份没有待处理的服务预占")
	}
	if r.Confirmed {
		return errors.New("主机已确认的传回只能重试回执，不能放弃预占")
	}
	r.Abandoned = true
	if err = c.saveRecord(r); err != nil {
		return err
	}
	if err = c.settle(ctx, id, &r); err != nil {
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
	}
	c.mu.Unlock()
	c.update(id, "receipts_settled", "未确认的服务预占已释放；原始备份与工作副本已保留", nil)
	return nil
}
func extractSingleImage(archive, target string) (int64, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return 0, err
	}
	defer z.Close()
	var selected *zip.File
	for _, entry := range z.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if selected != nil || !entry.Mode().IsRegular() || entry.Mode()&os.ModeSymlink != 0 || strings.Contains(entry.Name, "..") || strings.ContainsAny(entry.Name, "\\:\x00") || strings.HasPrefix(entry.Name, "/") {
			return 0, errors.New("服务结果必须只有一个有效镜像")
		}
		selected = entry
	}
	if selected == nil || selected.UncompressedSize64 == 0 || selected.UncompressedSize64 > 512<<20 {
		return 0, errors.New("加密镜像大小无效")
	}
	input, err := selected.Open()
	if err != nil {
		return 0, err
	}
	defer input.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	success := false
	defer func() {
		output.Close()
		if !success {
			os.Remove(target)
		}
	}()
	n, err := io.Copy(output, io.LimitReader(input, (512<<20)+1))
	if err != nil || uint64(n) != selected.UncompressedSize64 {
		return 0, errors.New("加密结果长度或 CRC 校验失败")
	}
	if err = output.Close(); err != nil {
		return 0, err
	}
	success = true
	return n, nil
}
func (c *coordinator) returnPayload(r record, stage string, replacements map[string]string, sizes map[string]int64) (ps5.UploadSourcePayload, error) {
	payload := ps5.UploadSourcePayload{Entries: map[uint32]ps5.UploadSourceEntry{}, Registries: r.Registries, Logins: map[uint32]string{}}
	for _, entry := range r.Entries {
		payload.Entries[uint32(entry.ID)] = ps5.UploadSourceEntry{Files: []ps5.UploadSourceFile{}, FinalHeader: r.FinalHeaders[entry.ID]}
	}
	dir, _ := c.backupDir(r.Backup.ID)
	totals := map[int64]int64{}
	for _, file := range r.Files {
		path, err := safeJoin(dir, file.Local)
		if err != nil {
			return payload, err
		}
		size := file.Size
		if replacement, ok := replacements[file.Local]; ok {
			path = replacement
			size = sizes[file.Local]
		}
		header := append([]byte(nil), file.Header...)
		if len(header) != 1304 {
			return payload, errors.New("备份文件头长度无效")
		}
		binary.LittleEndian.PutUint64(header[240:248], uint64(size))
		entry := payload.Entries[uint32(file.EntryID)]
		entry.Files = append(entry.Files, ps5.UploadSourceFile{Name: file.RemotePath, Header: header, Path: path, Size: size})
		payload.Entries[uint32(file.EntryID)] = entry
		totals[file.EntryID] += size
	}
	filtered := filepath.Join(stage, "metadata.db")
	if err := filterMetadata(filepath.Join(dir, "metadata.db"), filtered, r, totals); err != nil {
		return payload, err
	}
	metadata, err := os.ReadFile(filtered)
	if err != nil {
		return payload, err
	}
	payload.Metadata = metadata
	uid, _ := strconv.ParseUint(r.Backup.Owner, 16, 32)
	login := readLogin(filtered, uid)
	if login != "" {
		payload.Logins[uint32(uid)] = login
	}
	return payload, nil
}
