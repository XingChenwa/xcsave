package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const mobileDocumentLimit = int64(512 << 20)

var mobileDocumentID = regexp.MustCompile(`^[a-f0-9]{32}$`)

type MobileDocument struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"createdAt"`
}

func mobileDocumentRoot() string { return filepath.Join(accountDataDir(), "mobile-documents") }

func mobileDocumentFolder(root, id string) (string, error) {
	if !mobileDocumentID.MatchString(id) {
		return "", fmt.Errorf("存档标识无效")
	}
	for _, dir := range []string{root, filepath.Join(root, id)} {
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("存档目录无效")
		}
	}
	return filepath.Join(root, id), nil
}

func readMobileDocument(root, id string) (MobileDocument, string, error) {
	var doc MobileDocument
	dir, err := mobileDocumentFolder(root, id)
	if err != nil {
		return doc, "", err
	}
	metadata := filepath.Join(dir, "metadata.json")
	info, err := os.Lstat(metadata)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return doc, "", fmt.Errorf("存档信息无效")
	}
	raw, err := os.ReadFile(metadata)
	if err != nil || json.Unmarshal(raw, &doc) != nil || doc.ID != id || doc.Name == "" || strings.ContainsAny(doc.Name, "/\\\x00\r\n") {
		return MobileDocument{}, "", fmt.Errorf("存档信息无效")
	}
	path := filepath.Join(dir, "data")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > mobileDocumentLimit {
		return MobileDocument{}, "", fmt.Errorf("存档文件无效")
	}
	doc.Size = info.Size()
	return doc, path, nil
}

func listMobileDocuments(root string) ([]MobileDocument, error) {
	docs := []MobileDocument{}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return docs, nil
	}
	if err != nil {
		return docs, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !mobileDocumentID.MatchString(entry.Name()) {
			continue
		}
		doc, _, err := readMobileDocument(root, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("部分存档无法读取，请检查应用文件：%w", err)
		}
		docs = append(docs, doc)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].CreatedAt > docs[j].CreatedAt })
	return docs, nil
}

// Files are copied as opaque user documents. ZIPs are never extracted and
// imported files cannot become executable modules or access other apps.
func importMobileDocument(root, source string) (MobileDocument, error) {
	var doc MobileDocument
	input, err := os.Open(source)
	if err != nil {
		return doc, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > mobileDocumentLimit {
		return doc, fmt.Errorf("请选择不超过 512 MB 的存档文件")
	}
	name := filepath.Base(source)
	if name == "." || len(name) > 240 || strings.ContainsAny(name, "/\\\x00\r\n") {
		return doc, fmt.Errorf("文件名无效")
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return doc, err
	}
	rootInfo, err := os.Lstat(root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return doc, fmt.Errorf("存档目录无效")
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return doc, err
	}
	id := hex.EncodeToString(random)
	dir := filepath.Join(root, id)
	if err = os.Mkdir(dir, 0700); err != nil {
		return doc, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(filepath.Join(dir, "data"))
			_ = os.Remove(filepath.Join(dir, "metadata.json"))
			_ = os.Remove(dir)
		}
	}()
	out, err := os.OpenFile(filepath.Join(dir, "data"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return doc, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(input, mobileDocumentLimit+1))
	closeErr := out.Close()
	if copyErr != nil {
		return doc, copyErr
	}
	if closeErr != nil {
		return doc, closeErr
	}
	if n > mobileDocumentLimit {
		return doc, fmt.Errorf("文件超过 512 MB")
	}
	doc = MobileDocument{ID: id, Name: name, Size: n, CreatedAt: time.Now().Unix()}
	raw, err := json.Marshal(doc)
	if err != nil {
		return MobileDocument{}, err
	}
	if err = os.WriteFile(filepath.Join(dir, "metadata.json"), raw, 0600); err != nil {
		return MobileDocument{}, err
	}
	committed = true
	return doc, nil
}

func (d *Desktop) MobileDocuments() ([]MobileDocument, error) {
	return listMobileDocuments(mobileDocumentRoot())
}

func (d *Desktop) ImportMobileDocument() (*MobileDocument, error) {
	app := application.Get()
	if app == nil {
		return nil, fmt.Errorf("系统文件选择器暂不可用")
	}
	source, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: "导入存档文件", CanChooseFiles: true, CanChooseDirectories: false}).PromptForSingleSelection()
	if err != nil || source == "" {
		return nil, err
	}
	doc, err := importMobileDocument(mobileDocumentRoot(), source)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

// Import an explicitly selected local backup into the existing PlayStation
// library. No account or online processing is started by this action.
func (d *Desktop) ImportMobilePS5Document(id string) (*PS5Backup, error) {
	if !isMobileHost() {
		return nil, fmt.Errorf("此导入方式仅用于手机版")
	}
	var source string
	var err error
	if id != "" {
		_, source, err = readMobileDocument(mobileDocumentRoot(), id)
	} else {
		app := application.Get()
		if app == nil {
			return nil, fmt.Errorf("系统文件选择器暂不可用")
		}
		source, err = app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: "导入 PlayStation 存档备份", CanChooseFiles: true}).PromptForSingleSelection()
	}
	if err != nil || source == "" {
		return nil, err
	}
	backup, err := d.ImportPS5Local(source)
	if err != nil {
		return nil, err
	}
	return &backup, nil
}

func (d *Desktop) ExportMobileDocument(id string) (bool, error) {
	doc, source, err := readMobileDocument(mobileDocumentRoot(), id)
	if err != nil {
		return false, err
	}
	if isMobileHost() {
		return stageMobileExport(source, doc.Name)
	}
	app := application.Get()
	if app == nil {
		return false, fmt.Errorf("系统文件选择器暂不可用")
	}
	target, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: "导出存档文件", Filename: doc.Name, CanCreateDirectories: true}).PromptForSingleSelection()
	if err != nil || target == "" {
		return false, err
	}
	if err = copyMobileDocument(source, target); err != nil {
		return false, err
	}
	return true, nil
}

// Wails mobile save dialogs are unsupported. Stage an app-owned file and
// present the native share sheet instead (including Save to Files on iOS).
func stageMobileExport(source, name string) (bool, error) {
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") {
		return false, fmt.Errorf("导出文件名无效")
	}
	dir, err := mobileExportDirectory()
	if err != nil {
		return false, err
	}
	target := filepath.Join(dir, name)
	if err = copyMobileDocument(source, target); err != nil {
		return false, err
	}
	return true, mobileShareFile(target)
}

func mobileExportDirectory() (string, error) {
	base := mobileStoragePath()
	if strings.TrimSpace(base) == "" {
		return "", fmt.Errorf("应用存储暂不可用，请重试")
	}
	root := filepath.Join(base, "xcsave-exports")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("导出目录无效")
	}
	// Retain files while a system provider is consuming them, then prune only
	// old regular files in this dedicated app-owned staging area.
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !mobileDocumentID.MatchString(entry.Name()) {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, file := range files {
			if file.Type().IsRegular() {
				_ = os.Remove(filepath.Join(dir, file.Name()))
			}
		}
		_ = os.Remove(dir)
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		return "", err
	}
	dir := filepath.Join(root, hex.EncodeToString(random))
	if err = os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}

func (d *Desktop) ExportMobilePS5Backup(id string) (bool, error) {
	if !isMobileHost() {
		return false, fmt.Errorf("此导出方式仅用于手机版")
	}
	rows, err := d.PS5Backups()
	if err != nil {
		return false, err
	}
	for _, backup := range rows {
		if backup.ID != id {
			continue
		}
		manifest, err := d.PS5ExistingRawWorkspace(backup.WorkspacePath)
		if err != nil {
			return false, err
		}
		dir, err := mobileExportDirectory()
		if err != nil {
			return false, err
		}
		target := filepath.Join(dir, "xcsave-backup-"+time.Now().Format("20060102-150405")+".zip")
		if _, err = archiveLocalWorkspace(manifest.WorkspaceDir, target); err != nil {
			return false, err
		}
		return true, mobileShareFile(target)
	}
	return false, fmt.Errorf("找不到此主机备份，请刷新存档列表")
}

func copyMobileDocument(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return fmt.Errorf("同名文件已存在，请使用其他文件名")
	}
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, input)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(target)
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return nil
}

func removeMobileDocument(root, id string) error {
	_, path, err := readMobileDocument(root, id)
	if err != nil {
		return err
	}
	if err = os.Remove(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.Remove(filepath.Join(dir, "metadata.json")); err != nil {
		return err
	}
	return os.Remove(dir)
}

func (d *Desktop) RemoveMobileDocument(id string) error {
	return removeMobileDocument(mobileDocumentRoot(), id)
}
