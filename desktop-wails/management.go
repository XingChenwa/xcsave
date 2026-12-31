package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
)

type ModulePreferences struct {
	Disabled bool   `json:"disabled"`
	Pinned   bool   `json:"pinned"`
	Config   string `json:"config"`
}
type ModuleRevision struct {
	Key     string `json:"key"`
	Version string `json:"version"`
}
type ManagedModule struct {
	Preferences ModulePreferences `json:"preferences"`
	Revisions   []ModuleRevision  `json:"revisions"`
}
type LocalModulePreview struct {
	Path        string   `json:"path"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Digest      string   `json:"digest"`
	Permissions []string `json:"permissions"`
}

func prefPath(id string) string {
	return filepath.Join(accountDataDir(), "module-preferences", id+".json")
}
func getModulePrefs(id string) (p ModulePreferences, err error) {
	if !externalModuleIDPattern(id) {
		return p, errors.New("模块标识无效")
	}
	data, e := os.ReadFile(prefPath(id))
	if os.IsNotExist(e) {
		return p, nil
	}
	if e != nil {
		return p, e
	}
	err = json.Unmarshal(data, &p)
	return
}

// Keep revisions next to the modules root for atomic directory switches on any volume.
func revisionDir(root, id string) string {
	return filepath.Join(filepath.Dir(root), "."+filepath.Base(root)+"-revisions", id)
}
func (d *Desktop) ModuleManagement(id string) (ManagedModule, error) {
	p, e := getModulePrefs(id)
	result := ManagedModule{Preferences: p, Revisions: []ModuleRevision{}}
	if e != nil {
		return result, e
	}
	dir := revisionDir(externalModulesRoot(), id)
	entries, e := os.ReadDir(dir)
	if os.IsNotExist(e) {
		return result, nil
	}
	if e != nil {
		return result, e
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "rev-") {
			continue
		}
		pkg, e := loadExternalModulePackage(filepath.Join(dir, entry.Name()))
		if e == nil && pkg.Manifest.ID == id {
			result.Revisions = append(result.Revisions, ModuleRevision{entry.Name(), pkg.Manifest.Version})
		}
	}
	return result, nil
}
func idleModule(d *Desktop, id string) error {
	rt := d.externalRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.running[id] != nil {
		return errors.New("请保存并停止模块再操作")
	}
	return nil
}
func moduleTarget(root, id string) (string, error) {
	if !externalModuleIDPattern(id) || strings.HasSuffix(id, ".") || !filepath.IsLocal(id) {
		return "", errors.New("模块标识无效")
	}
	target := filepath.Join(root, id)
	found := false
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, item := range entries {
		if !item.IsDir() || strings.HasPrefix(item.Name(), ".") || strings.HasPrefix(item.Name(), "_") {
			continue
		}
		dir := filepath.Join(root, item.Name())
		b, e := os.ReadFile(filepath.Join(dir, "module.json"))
		var m struct {
			ID string `json:"id"`
		}
		if e == nil && json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\ufeff")), &m) == nil && m.ID == id {
			if found {
				return "", errors.New("存在重复模块，请先整理模块目录")
			}
			found = true
			target = dir
		}
	}
	if !found {
		if _, err = os.Lstat(target); !os.IsNotExist(err) {
			return "", errors.New("目标目录已被占用，无法覆盖")
		}
	}
	return target, modulehub.Within(root, target)
}

// Caller holds runtime.operations and has checked that the module is idle.
func switchModule(root, id, content string) error {
	p, e := getModulePrefs(id)
	if e != nil {
		return e
	}
	if p.Pinned {
		return errors.New("此模块版本已锁定，请先在模块管理中解锁")
	}
	next, e := loadExternalModulePackage(content)
	if e != nil {
		return e
	}
	if modulehub.MobileHost(runtime.GOOS) || next.Manifest.Entry.Type != "external" {
		return errors.New("只能安装当前系统的原生模块；手机模块随客户端发布")
	}
	if next.Manifest.ID != id {
		return errors.New("模块 ID 不匹配")
	}
	target, e := moduleTarget(root, id)
	if e != nil {
		return e
	}
	if _, e = os.Lstat(target); os.IsNotExist(e) {
		return os.Rename(content, target)
	} else if e != nil {
		return e
	}
	dir := revisionDir(root, id)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	for _, path := range []string{filepath.Dir(dir), dir} {
		if info, e := os.Lstat(path); e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("模块历史目录无效")
		}
	}
	old := filepath.Join(dir, "rev-"+rand.Text())
	if e = os.Rename(target, old); e != nil {
		return fmt.Errorf("无法归档旧模块：%w", e)
	}
	if e = os.Rename(content, target); e != nil {
		if restore := os.Rename(old, target); restore != nil {
			return fmt.Errorf("安装失败，旧模块保留在 %s：%w", old, restore)
		}
		return e
	}
	return nil
}

func (d *Desktop) ManageModule(id, action, value string) error {
	rt := d.externalRuntime()
	rt.operations.Lock()
	defer rt.operations.Unlock()
	p, e := getModulePrefs(id)
	if e != nil {
		return e
	}
	root, e := filepath.Abs(externalModulesRoot())
	if e != nil {
		return e
	}
	target, e := moduleTarget(root, id)
	if e != nil {
		return e
	}
	if _, e = os.Stat(target); e != nil {
		return e
	}
	if action == "logs" {
		return openFolderPath(filepath.Join(accountDataDir(), "logs"))
	}
	if action == "folder" {
		return openFolderPath(target)
	}
	if e = idleModule(d, id); e != nil {
		return e
	}
	switch action {
	case "disable":
		p.Disabled = true
	case "enable":
		p.Disabled = false
	case "pin":
		p.Pinned = true
	case "unpin":
		p.Pinned = false
	case "config":
		var object map[string]any
		if len(value) > 8192 || json.Unmarshal([]byte(value), &object) != nil || object == nil {
			return errors.New("配置需为 8 KB 以内的 JSON 对象")
		}
		p.Config = value
	case "rollback":
		info, err := d.ModuleManagement(id)
		if err != nil {
			return err
		}
		for _, v := range info.Revisions {
			if v.Key == value {
				return switchModule(root, id, filepath.Join(revisionDir(root, id), v.Key))
			}
		}
		return errors.New("找不到可用的本机版本")
	case "uninstall":
		if value != "keep" && value != "clean" {
			return errors.New("请选择配置保留方式")
		}
		if p.Pinned {
			return errors.New("请先解锁版本")
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
		revisions := revisionDir(root, id)
		if info, e := os.Lstat(filepath.Dir(revisions)); e == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			if err := os.RemoveAll(revisions); err != nil {
				return err
			}
		}
		if value == "clean" {
			if err := os.RemoveAll(filepath.Join(accountDataDir(), "module-data", id)); err != nil {
				return err
			}
			if err := os.Remove(prefPath(id)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	default:
		return errors.New("未知模块操作")
	}
	return writeStoreJSON(prefPath(id), p)
}

func (d *Desktop) InspectLocalModule(path string) (LocalModulePreview, error) {
	var p LocalModulePreview
	if path == "" {
		name, err := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: "选择本机模块 ZIP", CanChooseFiles: true, Filters: []application.FileFilter{{DisplayName: "模块包", Pattern: "*.zip"}}}).PromptForSingleSelection()
		if err != nil || name == "" {
			return p, err
		}
		path = name
	}
	info, e := modulehub.InspectPackage(path)
	if e != nil {
		return p, e
	}
	m := info.Manifest
	if modulehub.MobileHost(runtime.GOOS) || m.Entry.Type != "external" {
		return p, errors.New("只能安装当前系统的原生模块；手机模块随客户端发布")
	}
	if err := checkModuleHostVersion(m.MinHostVersion); err != nil {
		return p, err
	}
	if err := modulehub.ModuleHostCompatible(m.Entry, m.Hosts, runtime.GOOS); err != nil {
		return p, err
	}
	return LocalModulePreview{path, m.ID, m.Name.Display(), m.Version, info.SHA256, m.Permissions}, nil
}
func (d *Desktop) InstallLocalModule(path, digest string) error {
	root, e := filepath.Abs(externalModulesRoot())
	if e != nil {
		return e
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		return e
	}
	stage, e := os.MkdirTemp(root, ".local-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	// Freeze bytes reviewed by the user before inspecting and extracting.
	archive := filepath.Join(stage, "module.zip")
	in, e := os.Open(path)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, io.LimitReader(in, modulehub.MaxPackageBytes+1))
	closeErr := out.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	info, e := modulehub.InspectPackage(archive)
	if e != nil {
		return e
	}
	if info.SHA256 != digest {
		return errors.New("安装包已发生变化，请重新检查")
	}
	if e = checkModuleHostVersion(info.Manifest.MinHostVersion); e != nil {
		return e
	}
	content := filepath.Join(stage, "content")
	if e = modulehub.ExtractPackage(archive, content, info); e != nil {
		return e
	}
	rt := d.externalRuntime()
	rt.operations.Lock()
	defer rt.operations.Unlock()
	if e = idleModule(d, info.Manifest.ID); e != nil {
		return e
	}
	return switchModule(root, info.Manifest.ID, content)
}
