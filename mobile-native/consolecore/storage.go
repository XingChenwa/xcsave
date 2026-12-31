package consolecore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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

func randomID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(data[:])
}
func hashBytes(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func ensureDirectory(root string) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	for current := root; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("资料路径必须为真实目录")
		}
		if current == filepath.Dir(current) {
			break
		}
	}
	return nil
}
func writeAtomic(path string, data []byte) error {
	if err := ensureDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".console-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func (c *coordinator) backupDir(id string) (string, error) {
	if !hexID.MatchString(id) {
		return "", errors.New("备份标识无效")
	}
	return filepath.Join(c.root, "backups", id), nil
}
func (c *coordinator) loadRecord(id string) (record, error) {
	var value record
	dir, err := c.backupDir(id)
	if err != nil {
		return value, err
	}
	path, err := safeJoin(c.root, "backups/"+id+"/record.json")
	if err != nil {
		return value, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	if len(raw) > 8<<20 {
		return value, errors.New("备份记录过大")
	}
	if err = json.Unmarshal(raw, &value); err != nil {
		return value, err
	}
	if value.Backup.ID != id || value.Backup.WorkspaceID != id || value.Backup.WorkspacePath != filepath.Join(dir, "workspace") || value.Backup.PackPath != filepath.Join(dir, "imported.zip") {
		return value, errors.New("备份身份或内部路径不匹配")
	}
	if err = validateRecord(value); err != nil {
		return value, err
	}
	return value, nil
}

func validateRecord(r record) error {
	if _, err := validateConsole(r.Backup.Console); err != nil {
		return err
	}
	if !userID.MatchString(r.Backup.Owner) || !titleID.MatchString(r.Backup.TitleID) || !digestID.MatchString(r.MetadataHash) || len(r.Entries) < 1 || len(r.Entries) > 4096 || len(r.Files) < 1 || len(r.Files) > 4096 || len(r.Images) < 1 || len(r.Images) > 64 {
		return errors.New("备份来源记录不完整")
	}
	entries := map[int64]Entry{}
	for _, entry := range r.Entries {
		if entry.ID < 0 || entry.ID > 1<<32-1 || entry.Owner != r.Backup.Owner || entry.TitleID != r.Backup.TitleID || !strings.EqualFold(strings.TrimRight(entry.Path, "/"), "/user/home/"+r.Backup.Owner+"/savedata_prospero/"+r.Backup.TitleID) {
			return errors.New("备份目录与所选主机用户不匹配")
		}
		if _, duplicate := entries[entry.ID]; duplicate {
			return errors.New("备份目录记录重复")
		}
		entries[entry.ID] = entry
	}
	files := map[string]fileRecord{}
	for _, file := range r.Files {
		entry, exists := entries[file.EntryID]
		if !exists || !strings.HasPrefix(strings.ToLower(file.RemotePath), strings.ToLower(strings.TrimRight(entry.Path, "/")+"/")) || !strings.HasPrefix(file.Local, "files/") || !filepath.IsLocal(filepath.FromSlash(file.Local)) || strings.ContainsAny(file.Local, "\\:\x00") || !digestID.MatchString(file.SHA256) || file.Size < 0 || len(file.Header) != 1304 {
			return errors.New("备份文件来源无效")
		}
		if _, duplicate := files[file.Local]; duplicate {
			return errors.New("备份文件记录重复")
		}
		files[file.Local] = file
	}
	for index, image := range r.Images {
		file, exists := files[image.FileLocal]
		if image.Index != index || !imageLeaf.MatchString(image.Name) || !exists || !file.Image || file.EntryID != image.EntryID || image.OriginalSize != file.Size || image.OriginalHash != file.SHA256 || !digestID.MatchString(image.WorkspaceHash) || !digestID.MatchString(image.SFOSHA256) {
			return errors.New("备份镜像身份不匹配")
		}
	}
	if r.Reservation != nil && (!hexID.MatchString(r.Reservation.SID) || r.Reservation.Artifact == "" || r.Reservation.Account == "") {
		return errors.New("服务预占记录不完整")
	}
	return nil
}
func (c *coordinator) saveRecord(value record) error {
	dir, err := c.backupDir(value.Backup.ID)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, "record.json"), raw)
}
func (c *coordinator) listBackups() ([]Backup, error) {
	c.mu.Lock()
	root := c.root
	c.mu.Unlock()
	if root == "" {
		return []Backup{}, nil
	}
	files, err := os.ReadDir(filepath.Join(root, "backups"))
	if os.IsNotExist(err) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, entry := range files {
		if !entry.IsDir() || !hexID.MatchString(entry.Name()) {
			continue
		}
		r, e := c.loadRecord(entry.Name())
		if e != nil {
			continue
		}
		if _, e = os.Stat(r.Backup.WorkspacePath); e != nil {
			continue
		}
		r.Backup.PendingReceipt = r.Reservation != nil
		out = append(out, r.Backup)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}
func safeJoin(root, name string) (string, error) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("工作副本根目录无效")
	}
	if name == "" || filepath.IsAbs(name) || strings.ContainsAny(name, "\\\x00") || strings.Contains(name, ":") {
		return "", errors.New("文件相对路径无效")
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("文件超出工作副本")
	}
	target := filepath.Join(root, clean)
	for current := target; current != root; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("文件不能为符号链接")
		}
	}
	return target, nil
}
func imageHash(root string) (string, int64, int, error) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", 0, 0, errors.New("镜像工作副本必须为真实目录")
	}
	type member struct {
		name, hash string
		size       int64
	}
	members := []member{}
	var total int64
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("工作副本包含符号链接")
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return errors.New("工作副本包含非常规文件")
		}
		total += info.Size()
		if total > 512<<20 || len(members) >= 4096 {
			return errors.New("工作副本过大")
		}
		rel, _ := filepath.Rel(root, path)
		sum, e := hashFile(path)
		if e != nil {
			return e
		}
		members = append(members, member{filepath.ToSlash(rel), sum, info.Size()})
		return nil
	})
	if err != nil {
		return "", 0, 0, err
	}
	sort.Slice(members, func(i, j int) bool { return members[i].name < members[j].name })
	h := sha256.New()
	for _, m := range members {
		fmt.Fprintf(h, "%s\x00%d\x00%s\n", m.name, m.size, m.hash)
	}
	return hex.EncodeToString(h.Sum(nil)), total, len(members), nil
}
func (c *coordinator) callService(ctx context.Context, id, op string, fields map[string]any, out any) error {
	c.mu.Lock()
	service := c.service
	c.mu.Unlock()
	if service == nil {
		return errors.New("请先在原生客户端连接存档服务")
	}
	request := map[string]any{"op": "console.service." + op, "operationId": id}
	for k, v := range fields {
		request[k] = v
	}
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	type response struct {
		OK     bool            `json:"ok"`
		Status int             `json:"status"`
		Data   json.RawMessage `json:"data"`
		Error  string          `json:"error"`
	}
	result := make(chan string, 1)
	go func() {
		defer func() {
			if recover() != nil {
				result <- `{"ok":false,"status":503,"error":"原生存档服务调用失败"}`
			}
		}()
		result <- service.Execute(string(data))
	}()
	select {
	case <-ctx.Done():
		go func() {
			defer func() { _ = recover() }()
			cancel, _ := json.Marshal(map[string]any{"op": "console.service.cancel", "operationId": id})
			_ = service.Execute(string(cancel))
		}()
		return ctx.Err()
	case raw := <-result:
		var value response
		if len(raw) > 1<<20 || json.Unmarshal([]byte(raw), &value) != nil {
			return errors.New("原生存档服务响应格式无效")
		}
		if !value.OK {
			return fmt.Errorf("存档服务：%s", value.Error)
		}
		if out != nil && json.Unmarshal(value.Data, out) != nil {
			return errors.New("原生存档服务返回的数据不完整")
		}
		return nil
	}
}
func (c *coordinator) fileService(ctx context.Context, id, op, input, name, output, account, sid string) error {
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return errors.New("服务输出路径已经存在，已取消覆盖")
	}
	if err := ensureDirectory(filepath.Dir(output)); err != nil {
		return err
	}
	fields := map[string]any{"inputPath": input, "inputName": name, "outputPath": output}
	if account != "" {
		fields["accountId"] = account
	}
	if sid != "" {
		fields["sid"] = sid
	}
	var result struct {
		Path string `json:"path"`
	}
	if err := c.callService(ctx, id, op, fields, &result); err != nil {
		return err
	}
	if filepath.Clean(result.Path) != filepath.Clean(output) {
		return errors.New("服务结果路径不匹配")
	}
	info, err := os.Lstat(output)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 1<<30 {
		return errors.New("服务输出文件无效")
	}
	return nil
}
