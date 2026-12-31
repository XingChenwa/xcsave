package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsavebeta/pcsaves"
)

type PCSaveHit struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
	Slot  string `json:"slot"`
	File  bool   `json:"file"`
}
type PCSearchResults struct {
	Root    string      `json:"root"`
	Hits    []PCSaveHit `json:"hits"`
	Partial bool        `json:"partial"`
}

var pcProfileUUID = regexp.MustCompile("(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func pcSavePath(input string) (string, error) {
	path := strings.Trim(strings.TrimSpace(input), "\"")
	if runtime.GOOS == "darwin" && (path == "~" || strings.HasPrefix(path, "~/")) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[1:])
	}
	if strings.HasPrefix(path, "%") {
		key, rest, ok := strings.Cut(path[1:], "%")
		if !ok {
			return "", errors.New("请输入本机完整的文件或目录路径")
		}
		key = strings.ToUpper(key)
		switch key {
		case "APPDATA", "LOCALAPPDATA", "USERPROFILE", "PROGRAMDATA":
			if env := os.Getenv(key); env != "" {
				path = env + rest
			}
		}
	}
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return "", errors.New("请输入本机完整的文件或目录路径")
	}
	path = filepath.Clean(path)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return "", errors.New("请选择普通文件或目录")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil && strings.HasPrefix(filepath.ToSlash(resolved), "//") {
		return "", errors.New("请输入本机完整的文件或目录路径")
	}
	return resolved, err
}

// Finder may spell a path using an alias such as /var instead of /private/var.
// Resolve the existing prefix even before the first backup has been created.
func pcBackupDir(base string) (string, error) {
	dir := filepath.Join(base, "pc", "GTA6")
	if runtime.GOOS != "darwin" {
		return dir, nil
	}
	for parent := dir; ; parent = filepath.Dir(parent) {
		if _, err := os.Lstat(parent); os.IsNotExist(err) && filepath.Dir(parent) != parent {
			continue
		}
		resolved, err := filepath.EvalSymlinks(parent)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(parent, dir)
		if err != nil {
			return "", err
		}
		return filepath.Join(resolved, rel), nil
	}
}

func pcInside(root, path string) bool {
	if root == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		// Keep backups separate on filesystems with case-folding or path aliases.
		root, path = strings.ToLower(root), strings.ToLower(path)
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

func pcSkipDirectory(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case "windows", "program files", "program files (x86)", "node_modules", "system volume information", "$recycle.bin", "recovery", "winsxs", "temp":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || strings.HasPrefix(name, "saves_") ||
		strings.HasPrefix(name, "player~") || strings.HasPrefix(name, "settingsprofilesettings~") ||
		strings.Contains(name, "backup") || strings.Contains(name, "备份") || pcRecordID.MatchString(name)
}

// A saves folder with child profiles is only a container. Never install a new
// slot there just because the folder happens to have a familiar name.
func pcProfileMarker(dir string, entries []os.DirEntry) bool {
	if len(entries) == 0 && strings.EqualFold(filepath.Base(dir), "saves") {
		return true
	}
	if pcProfileUUID.MatchString(filepath.Base(dir)) && strings.EqualFold(filepath.Base(filepath.Dir(filepath.Dir(dir))), "saves") {
		return true
	}
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if entry.IsDir() && (strings.HasPrefix(name, "player~") || strings.HasPrefix(name, "settingsprofilesettings~")) {
			return true
		}
	}
	return false
}

func pcSlotParent(path string) (string, string) {
	if filepath.Base(path) == "0" && strings.EqualFold(filepath.Base(filepath.Dir(path)), "v1") {
		path = filepath.Dir(path)
	}
	if strings.EqualFold(filepath.Base(path), "v1") {
		path = filepath.Dir(path)
	}
	if pcsaves.IsSlot(filepath.Base(path)) {
		return filepath.Dir(path), filepath.Base(path)
	}
	return "", ""
}

type pcScan struct {
	context.Context
	PCSearchResults
	folders, entries, depth int
	allowFiles              bool
	exclude                 string
}

func (s *pcScan) done() bool {
	if len(s.Hits) >= 128 || s.folders <= 0 || s.entries <= 0 || s.Err() != nil {
		s.Partial = true
		return true
	}
	return false
}

func (s *pcScan) walk(path string, depth int) {
	if s.done() || pcInside(s.exclude, path) {
		return
	}
	s.folders--
	f, e := os.Open(path)
	if e != nil {
		s.Partial = true
		return
	}
	entries, e := f.ReadDir(min(s.entries, 8192) + 1)
	f.Close()
	if e != nil && e != io.EOF {
		s.Partial = true
		return
	}
	if len(entries) > min(s.entries, 8192) {
		s.Partial = true
		entries = entries[:min(s.entries, 8192)]
	}
	s.entries -= len(entries)
	count := 0
	for _, entry := range entries {
		if entry.IsDir() && pcsaves.IsSlot(entry.Name()) {
			count++
		}
	}
	if count > 0 || pcProfileMarker(path, entries) {
		s.Hits = append(s.Hits, PCSaveHit{Path: path, Count: count})
	}
	for _, entry := range entries {
		if s.done() {
			return
		}
		name := entry.Name()
		sub := filepath.Join(path, name)
		if entry.IsDir() {
			if pcSkipDirectory(name) || pcsaves.IsSlot(name) {
				continue
			}
			if depth == s.depth {
				s.Partial = true
				continue
			}
			s.walk(sub, depth+1)
		} else if s.allowFiles && entry.Type().IsRegular() &&
			(strings.EqualFold(filepath.Ext(name), ".asav") || pcsaves.IsSlot(name) ||
				strings.EqualFold(name, "memory.dat") || (name == "0" && (depth == 0 || strings.EqualFold(filepath.Base(path), "v1")))) {
			if slot, err := pcASAVHeader(sub); err == nil {
				s.Hits = append(s.Hits, PCSaveHit{Path: sub, Slot: slot, File: true})
			}
		}
	}
}

func pcAutomaticProfiles(path string) []PCSaveHit {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return nil
	}
	scan := pcScan{Context: context.Background(), folders: 400, entries: 12000, depth: 5}
	scan.walk(path, 0)
	return scan.Hits
}

// SearchPCSaves accepts a user-specified local path or obtains one from a
// native picker. Search never changes the selected profile or writes a save.
func (d *Desktop) SearchPCSaves(ctx context.Context, input, mode string) (PCSearchResults, error) {
	var result PCSearchResults
	var err error
	switch mode {
	case "folder":
		input, err = pcChoose("选择搜索起点 / Choose where to search")
	case "file":
		input, err = application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
			Title: "选择 ASAV 或 v1/0 / Select an ASAV file or v1/0", CanChooseFiles: true,
		}).PromptForSingleSelection()
	case "path":
		if strings.TrimSpace(input) == "" {
			return result, errors.New("请输入本机完整的文件或目录路径")
		}
	default:
		return result, errors.New("无效的查找方式")
	}
	if err != nil || input == "" {
		return result, err
	}
	path, err := pcSavePath(input)
	if err != nil {
		return result, err
	}
	result.Root = path
	info, err := os.Stat(path)
	if err != nil {
		return result, err
	}
	if info.IsDir() || filepath.Base(path) == "0" {
		if parent, slot := pcSlotParent(path); slot != "" {
			if _, err = pcsaves.Read(filepath.Join(parent, slot)); err == nil {
				result.Hits = []PCSaveHit{{Path: parent, Slot: slot, Count: 1}}
				return result, nil
			}
			// A copied v1 directory may contain only its ASAV. Keep such a
			// file out of the live slot workflow, even if its parent is SARC.
			if info.IsDir() {
				v1 := filepath.Join(parent, slot, "v1")
				if dir, e := os.Lstat(v1); e != nil || !dir.IsDir() {
					return result, err
				}
				file := filepath.Join(v1, "0")
				number, e := pcASAVHeader(file)
				if e != nil {
					return result, err
				}
				result.Hits = []PCSaveHit{{Path: file, Slot: number, File: true}}
				return result, nil
			}
		}
	}
	if !info.IsDir() {
		number, err := pcASAVHeader(path)
		if err != nil {
			return result, err
		}
		result.Hits = []PCSaveHit{{Path: path, Slot: number, File: true}}
		return result, nil
	}
	base, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return result, err
	}
	exclude, err := pcBackupDir(base)
	if err != nil {
		return result, err
	}
	scan := pcScan{Context: ctx, PCSearchResults: result, folders: 12000, entries: 150000, depth: 9, allowFiles: true, exclude: exclude}
	scan.walk(path, 0)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	return scan.PCSearchResults, nil
}

func (d *Desktop) SelectPCSaveFolder(path string) (PCSaveState, error) {
	resolved, err := pcSavePath(path)
	if err != nil {
		return PCSaveState{}, err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	return d.pcLibrary("", resolved)
}

func pcASAVHeader(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > pcsaves.MaxSize || info.Size() < 0x130 {
		return "", errors.New("ASAV 文件长度无效")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var head [0x130]byte
	if _, err = io.ReadFull(f, head[:]); err != nil {
		return "", err
	}
	slot := pcsaves.ASAVSlot(head[:])
	if slot == "" {
		return "", fmt.Errorf("未识别到 GTA6 ASAV 文件头：%s", filepath.Base(path))
	}
	return slot, nil
}
