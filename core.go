package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type Core struct {
	mu   sync.RWMutex
	root string
}
type FileItem struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	Size      int64  `json:"size"`
	Modified  int64  `json:"modified"`
	Link      bool   `json:"link"`
}
type FolderView struct {
	Label   string     `json:"label"`
	Path    string     `json:"path"`
	Entries []FileItem `json:"entries"`
}
type ArchiveResult struct {
	Path      string `json:"path"`
	Cancelled bool   `json:"cancelled"`
}

func publicDataDir() string {
	if path := os.Getenv("XCSAVE_PUBLIC_DATA_DIR"); path != "" {
		return path
	}
	root, err := os.UserConfigDir()
	if err != nil {
		root = os.TempDir()
	}
	return filepath.Join(root, "xcsave-public-core")
}

func (c *Core) SelectFolder() (FolderView, error) {
	app := application.Get()
	if app == nil {
		return FolderView{}, fmt.Errorf("native folder picker unavailable")
	}
	path, err := app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title: "选择本地文件夹 / Choose a local folder", CanChooseFiles: false, CanChooseDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		return FolderView{}, err
	}
	if path == "" {
		return c.Browse("")
	}
	if err := c.selectRoot(path); err != nil {
		return FolderView{}, err
	}
	return c.Browse("")
}

func (c *Core) selectRoot(path string) error {
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	actual, err = filepath.Abs(actual)
	if err != nil {
		return err
	}
	info, err := os.Stat(actual)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("choose a folder")
	}
	c.mu.Lock()
	c.root = actual
	c.mu.Unlock()
	return nil
}

// Every file action stays inside the folder selected in the native picker.
func (c *Core) resolve(relative string) (string, error) {
	c.mu.RLock()
	root := c.root
	c.mu.RUnlock()
	if root == "" {
		return "", fmt.Errorf("choose a folder first")
	}
	if relative != "" && !filepath.IsLocal(filepath.FromSlash(relative)) {
		return "", fmt.Errorf("path is outside the selected folder")
	}
	actual, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, actual)
	if err != nil || rel != "." && !filepath.IsLocal(rel) {
		return "", fmt.Errorf("path is outside the selected folder")
	}
	return actual, nil
}

func (c *Core) Browse(relative string) (FolderView, error) {
	c.mu.RLock()
	selected := c.root
	c.mu.RUnlock()
	if selected == "" {
		return FolderView{Entries: []FileItem{}}, nil
	}
	path, err := c.resolve(relative)
	if err != nil {
		return FolderView{}, err
	}
	rows, err := os.ReadDir(path)
	if err != nil {
		return FolderView{}, err
	}
	if len(rows) > 10000 {
		return FolderView{}, fmt.Errorf("folder has more than 10000 entries")
	}
	view := FolderView{Label: filepath.Base(selected), Path: filepath.ToSlash(relative), Entries: []FileItem{}}
	for _, row := range rows {
		info, err := row.Info()
		if err != nil {
			continue
		}
		view.Entries = append(view.Entries, FileItem{Name: row.Name(), Path: filepath.ToSlash(filepath.Join(relative, row.Name())), Directory: row.IsDir(), Size: info.Size(), Modified: info.ModTime().UnixMilli(), Link: info.Mode()&os.ModeSymlink != 0})
	}
	sort.SliceStable(view.Entries, func(i, j int) bool {
		a, b := view.Entries[i], view.Entries[j]
		if a.Directory != b.Directory {
			return a.Directory
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return view, nil
}

func (c *Core) ReadText(relative string) (string, error) {
	path, err := c.resolve(relative)
	if err != nil {
		return "", err
	}
	allowed := map[string]bool{".txt": true, ".md": true, ".json": true, ".csv": true, ".log": true, ".css": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".xml": true}
	if !allowed[strings.ToLower(filepath.Ext(path))] {
		return "", fmt.Errorf("this file type has no text preview")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 512*1024 {
		return "", fmt.Errorf("text preview is limited to 512 KiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, 512*1024+1))
	if err != nil {
		return "", err
	}
	if len(data) > 512*1024 || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return "", fmt.Errorf("only UTF-8 text can be previewed")
	}
	return string(data), nil
}

func (c *Core) OpenFolder(relative string) error {
	path, err := c.resolve(relative)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		path = filepath.Dir(path)
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("explorer.exe", path)
	case "darwin":
		command = exec.Command("open", path)
	default:
		command = exec.Command("xdg-open", path)
	}
	return command.Start()
}

func (c *Core) BackupFolder(relative string) (ArchiveResult, error) {
	path, err := c.resolve(relative)
	if err != nil {
		return ArchiveResult{}, err
	}
	rootID := sha256.Sum256([]byte(path))
	directory := filepath.Join(publicDataDir(), "backups", "folder-"+hex.EncodeToString(rootID[:12]))
	if insideDirectory(path, directory) {
		return ArchiveResult{}, fmt.Errorf("backup destination is inside the source folder")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return ArchiveResult{}, err
	}
	saved, err := archiveDirectory(path, filepath.Join(directory, "snapshot-"+time.Now().UTC().Format("20060102-150405.000000000")+".zip"))
	return ArchiveResult{Path: saved}, err
}

func (c *Core) ExportFolder(relative string) (ArchiveResult, error) {
	path, err := c.resolve(relative)
	if err != nil {
		return ArchiveResult{}, err
	}
	app := application.Get()
	if app == nil {
		return ArchiveResult{}, fmt.Errorf("native save dialog unavailable")
	}
	target, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title: "导出文件夹 ZIP / Export folder ZIP", Filename: "xcsave-folder-" + time.Now().Format("20060102-150405") + ".zip",
		CanCreateDirectories: true, Filters: []application.FileFilter{{DisplayName: "ZIP (*.zip)", Pattern: "*.zip"}},
	}).PromptForSingleSelection()
	if err != nil {
		return ArchiveResult{}, err
	}
	if target == "" {
		return ArchiveResult{Cancelled: true}, nil
	}
	if !strings.EqualFold(filepath.Ext(target), ".zip") {
		target += ".zip"
	}
	saved, err := archiveDirectory(path, target)
	return ArchiveResult{Path: saved}, err
}

func (c *Core) ExportTheme(text string) (ArchiveResult, error) {
	var manifest struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
	}
	if len(text) > 12*1024*1024 || json.Unmarshal([]byte(text), &manifest) != nil || manifest.Format != "xcsave-public-core-theme" || manifest.Version != 1 {
		return ArchiveResult{}, fmt.Errorf("invalid public core theme")
	}
	app := application.Get()
	if app == nil {
		return ArchiveResult{}, fmt.Errorf("native save dialog unavailable")
	}
	target, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: "导出主题 / Export theme", Filename: "theme.public-core.json", Filters: []application.FileFilter{{DisplayName: "JSON (*.json)", Pattern: "*.json"}}}).PromptForSingleSelection()
	if err != nil {
		return ArchiveResult{}, err
	}
	if target == "" {
		return ArchiveResult{Cancelled: true}, nil
	}
	if !strings.EqualFold(filepath.Ext(target), ".json") {
		target += ".json"
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ArchiveResult{}, err
	}
	_, writeErr := file.Write([]byte(text))
	closeErr := file.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(target)
		return ArchiveResult{}, writeErr
	}
	return ArchiveResult{Path: target}, nil
}

func selftest() error {
	root, err := os.MkdirTemp("", "xcsave-public-selftest-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(source, "notes.txt"), []byte("public core"), 0600); err != nil {
		return err
	}
	core := &Core{}
	if err := core.selectRoot(source); err != nil {
		return err
	}
	view, err := core.Browse("")
	if err != nil {
		return err
	}
	if len(view.Entries) != 1 {
		return fmt.Errorf("file listing failed")
	}
	text, err := core.ReadText("notes.txt")
	if err != nil {
		return err
	}
	if text != "public core" {
		return fmt.Errorf("text preview failed")
	}
	_, err = archiveDirectory(source, filepath.Join(root, "snapshot.zip"))
	return err
}
