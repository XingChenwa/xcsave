package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func mobileExportName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "." || name == "" || name == "/" || len(name) > 180 || strings.ContainsAny(name, ":\x00\r\n") {
		return "module-export.json"
	}
	return name
}

func prepareMobileModuleExport(id string, value any) (string, error) {
	if !externalModuleIDPattern(id) {
		return "", fmt.Errorf("模块 ID 无效")
	}
	name, _ := value.(string)
	root := filepath.Join(accountDataDir(), "module-data", id, "exports")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if err := noModuleLinks(root); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "selected-")
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, mobileExportName(name)), nil
}

// A mobile picker approval grants a scoped copy under /data, never a native
// path outside the WASI sandbox. Only the selected file/directory is copied.
func approveMobileModulePath(id, picker, source string) (string, error) {
	if !externalModuleIDPattern(id) {
		return "", fmt.Errorf("模块 ID 无效")
	}
	data := filepath.Join(accountDataDir(), "module-data", id)
	if picker == "save-file" {
		rel, err := filepath.Rel(data, source)
		if err != nil || !strings.HasPrefix(rel, "exports"+string(filepath.Separator)) {
			return "", fmt.Errorf("导出路径不属于此模块")
		}
		return "/data/" + filepath.ToSlash(rel), nil
	}
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("请选择实际文件")
	}
	root := filepath.Join(data, "imports")
	if err = os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if err = noModuleLinks(root); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "selected-")
	if err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	target := filepath.Join(dir, mobileExportName(source))
	if picker == "file" {
		if err = copyMobileDocument(source, target); err != nil {
			return "", err
		}
	} else if picker == "directory" && info.IsDir() {
		if err = os.Mkdir(target, 0700); err != nil {
			return "", err
		}
		var total int64
		count := 0
		err = filepath.WalkDir(source, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("所选文件夹包含链接")
			}
			rel, e := filepath.Rel(source, name)
			if e != nil {
				return e
			}
			dest := filepath.Join(target, rel)
			if entry.IsDir() {
				return os.MkdirAll(dest, 0700)
			}
			stat, e := entry.Info()
			if e != nil {
				return e
			}
			total += stat.Size()
			count++
			if total > 512<<20 || count > 10000 {
				return fmt.Errorf("所选文件夹超过 512 MB 或文件过多")
			}
			return copyMobileDocument(name, dest)
		})
		if err != nil {
			return "", err
		}
	} else {
		return "", fmt.Errorf("请选择匹配的文件或文件夹")
	}
	rel, err := filepath.Rel(data, target)
	if err != nil {
		return "", err
	}
	ok = true
	return "/data/" + filepath.ToSlash(rel), nil
}

// Native mobile editors receive the selected app-owned copy as a real path.
// Picker access remains scoped to a copy; no virtual WASI mount is involved.
func approveNativeMobileModulePath(id, picker, source string) (string, error) {
	approved, err := approveMobileModulePath(id, picker, source)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(approved, "/data/") {
		return "", fmt.Errorf("模块选择路径无效")
	}
	return filepath.Join(accountDataDir(), "module-data", id, filepath.FromSlash(strings.TrimPrefix(approved, "/data/"))), nil
}
