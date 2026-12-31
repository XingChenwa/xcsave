package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/pstitle"
)

func compatibleSaveTitle(source, target string) bool {
	source, target = strings.ToUpper(strings.TrimSpace(source)), strings.ToUpper(strings.TrimSpace(target))
	if source == "" || target == "" || source == target {
		return true
	}
	return pstitle.SameGame(source, target)
}

type SaveTarget struct {
	Path             string `json:"path"`
	File             string `json:"file"`
	TitleID          string `json:"titleId"`
	Progress         string `json:"progress,omitempty"`
	Size             int64  `json:"size"`
	Digest           string `json:"digest"`
	Encoding         string `json:"encoding,omitempty"`
	ConversionFormat string `json:"conversionFormat,omitempty"`
}

// Inspect the wrapper only. Raw replacement must not discard it; explicitly
// requested conversion is handled by a separate, game-specific local adapter.
func replacementEncoding(data []byte) string {
	if len(data) >= 4 {
		switch string(data[:4]) {
		case "ASAV", "JSAV":
			return string(data[:4])
		}
	}
	return ""
}

func validateReplacementEncoding(name, target, source string) error {
	if target == "" || target == source {
		return nil
	}
	if source == "" {
		source = "未识别格式"
	}
	return fmt.Errorf("文件格式不兼容：%s 需要 %s，来源是 %s。直接替换不会转换格式，请勾选受支持的格式转换，或通过支持该游戏的模块导出兼容副本", path.Base(name), target, source)
}

func saveTargets(m RawWorkspaceManifest, root *os.Root) ([]SaveTarget, error) {
	var list []SaveTarget
	for _, image := range m.Images {
		if image.Prefix != fmt.Sprintf("image-%03d", image.Index) || image.Leaf != filepath.Base(image.Leaf) || image.Leaf == "." || image.Leaf == ".." {
			return nil, errors.New("工作区目录无效")
		}
		dir := path.Join(image.Prefix, image.Leaf)
		info, e := root.Stat(dir + "/sce_sys/param.sfo")
		if e != nil || info.Size() > 1<<20 {
			continue
		}
		meta, e := root.ReadFile(dir + "/sce_sys/param.sfo")
		if e != nil {
			continue
		}
		_, id, e := saveshare.Metadata(meta)
		if e != nil || !strings.EqualFold(id, image.TitleID) {
			continue
		}
		progress := saveshare.ProgressOf(meta)
		progress = saveshare.WithStoryPercent(id, progress, storyBytesFromRoot(root, dir))
		e = fs.WalkDir(root.FS(), dir, func(n string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if n == dir {
				return nil
			}
			rel := strings.TrimPrefix(n, dir+"/")
			if saveshare.Private(rel) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			if info.Size() > saveshare.Limit || info.Size() == 0 {
				return nil
			}
			b, e := root.ReadFile(n)
			if e != nil {
				return e
			}
			if saveshare.Payload(rel, b) != nil {
				return nil
			}
			t := SaveTarget{Path: n, File: rel, TitleID: id, Progress: progress, Size: info.Size(), Digest: saveshare.Digest(b), Encoding: replacementEncoding(b)}
			t.ConversionFormat = targetConversionFormat(m, t)
			list = append(list, t)
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	slices.SortFunc(list, func(a, b SaveTarget) int {
		// Prefer numbered manual slots over profiles and automatic saves.
		rank := func(n string) int {
			n = strings.ToLower(path.Base(n))
			if strings.HasPrefix(n, "sarc") {
				return 0
			}
			if strings.Contains(n, "profile") || strings.Contains(n, "setting") || strings.Contains(n, "system") || strings.Contains(n, "player") {
				return 2
			}
			return 1
		}
		if diff := rank(a.File) - rank(b.File); diff != 0 {
			return diff
		}
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	if len(list) == 0 {
		return nil, errors.New("未找到有有效 param.sfo 的可替换游戏文件")
	}
	return list, nil
}
func (d *Desktop) SaveTargets(workspaceID string) ([]SaveTarget, error) {
	m, e := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(m.WorkspaceDir)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	return saveTargets(m, root)
}
func (d *Desktop) ReplaceSaveFile(workspaceID, target, previous, key, file string) (string, error) {
	return d.ReplaceSaveFileWithConversion(workspaceID, target, previous, key, file, false)
}

func (d *Desktop) ReplaceSaveFileWithConversion(workspaceID, target, previous, key, file string, convert bool) (string, error) {
	slot, e := d.shares.get(key)
	if e != nil {
		return "", e
	}
	action := "导入替换 · " + path.Base(target)
	if convert {
		action = "格式转换并替换 · " + path.Base(target)
	}
	return d.changeWorkspace(workspaceID, action, func(m RawWorkspaceManifest) (string, error) {
		return replaceSaveFileOptions(m, target, previous, slot, file, convert)
	})
}

func (d *Desktop) changeWorkspace(workspaceID, action string, apply func(RawWorkspaceManifest) (string, error)) (logResult string, logErr error) {
	defer d.logs.operation("workspace", "修改工作区")(&logErr)
	rt := d.externalRuntime()
	rt.operations.Lock()
	defer rt.operations.Unlock()
	rt.mu.Lock()
	for _, run := range rt.running {
		if run.workspaceID == workspaceID {
			rt.mu.Unlock()
			return "", errors.New("请先保存并停止正在使用此工作区的模块")
		}
	}
	rt.mu.Unlock()
	if d.ps5transfer.uploadActive() {
		return "", errors.New("请等待主机传输结束")
	}
	m, e := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if e != nil {
		return "", e
	}
	if _, e = recordVersion(m, "替换前", false, nil); e != nil {
		return "", e
	}
	backup, e := apply(m)
	if e == nil {
		if _, err := recordVersion(m, action, false, nil); err != nil {
			return backup, fmt.Errorf("替换已完成，但无法记录新快照：%w", err)
		}
	}
	return backup, e
}
func replaceSaveFile(m RawWorkspaceManifest, target, previous string, slot saveshare.Slot, file string) (string, error) {
	return replaceSaveFileOptions(m, target, previous, slot, file, false)
}

func replaceSaveFileOptions(m RawWorkspaceManifest, target, previous string, slot saveshare.Slot, file string, convert bool) (string, error) {
	root, e := os.OpenRoot(m.WorkspaceDir)
	if e != nil {
		return "", e
	}
	defer root.Close()
	targets, e := saveTargets(m, root)
	if e != nil {
		return "", e
	}
	idx := slices.IndexFunc(targets, func(t SaveTarget) bool { return t.Path == target && t.Digest == previous })
	if idx < 0 {
		return "", errors.New("目标存档已变动，请重新选择")
	}
	dest := targets[idx]
	if slot.TitleID != "" && !compatibleSaveTitle(slot.TitleID, dest.TitleID) {
		return "", errors.New("游戏 ID 不匹配")
	}
	data := slot.Files[file]
	if e = saveshare.Payload(file, data); e != nil {
		return "", e
	}
	old, e := root.ReadFile(target)
	if e != nil {
		return "", e
	}
	if saveshare.Digest(old) != previous {
		return "", errors.New("文件已变动")
	}
	data, e = prepareReplacementData(m, dest, old, data, file, convert)
	if e != nil {
		return "", e
	}
	if bytes.Equal(old, data) {
		return "", errors.New("内容相同，无需替换")
	}
	recovery := filepath.Join(filepath.Dir(m.WorkspaceDir), "replacements", saveKey())
	if e = os.MkdirAll(recovery, 0700); e != nil {
		return "", e
	}
	backup := filepath.Join(recovery, filepath.Base(target))
	if e = writeExclusive(backup, old); e != nil {
		return "", e
	}
	temp := target + "." + saveKey() + ".tmp"
	f, e := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", e
	}
	defer root.Remove(temp)
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return "", e
	}
	if now, e := root.ReadFile(target); e != nil || !bytes.Equal(now, old) {
		return "", errors.New("目标已变动，取消替换")
	}
	if e = root.Rename(temp, target); e != nil {
		return "", e
	}
	return backup, nil
}
