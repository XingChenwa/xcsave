package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"xcsave/modulehub/saveshare"
)

// Only accept the client's preview if it still matches a fresh scan. Paired
// by slot directory and relative name, never by archive order or slot index.
func (d *Desktop) ReplaceSaveBatch(workspaceID, key, folder string, expected []SaveTarget) (string, error) {
	return d.ReplaceSaveBatchWithConversion(workspaceID, key, folder, expected, false)
}

func (d *Desktop) ReplaceSaveBatchWithConversion(workspaceID, key, folder string, expected []SaveTarget, convert bool) (string, error) {
	slot, e := d.shares.get(key)
	if e != nil {
		return "", e
	}
	if len(slot.Files) == 0 || slot.TitleID == "" || len(expected) == 0 {
		return "", errors.New("请选择已解密的游戏存档包和目标槽位")
	}
	if folder != "" {
		selected := map[string][]byte{}
		for _, leaf := range slot.Roots {
			if leaf == folder {
				for k, v := range slot.Files {
					if strings.HasPrefix(k, leaf+"/") {
						selected[k] = v
					}
				}
			}
		}
		if len(selected) == 0 {
			return "", errors.New("槽位不存在，请重新选择")
		}
		slot.Files = selected
		slot.Roots = []string{folder}
	}
	action := "批量导入替换"
	if convert {
		action = "批量格式转换并替换"
	}
	return d.changeWorkspace(workspaceID, action, func(m RawWorkspaceManifest) (string, error) {
		return applySaveBatchOptions(m, slot, expected, convert)
	})
}

func applySaveBatch(m RawWorkspaceManifest, s saveshare.Slot, expected []SaveTarget) (string, error) {
	return applySaveBatchOptions(m, s, expected, false)
}

func applySaveBatchOptions(m RawWorkspaceManifest, s saveshare.Slot, expected []SaveTarget, convert bool) (string, error) {
	// A single decrypted container can hold several logical save slots.
	// Its sanitized file names have no outer folder. Bind it to the explicitly
	// selected target container, never to the first image or archive position.
	if len(s.Roots) == 0 {
		container := ""
		for _, target := range expected {
			parts := strings.SplitN(target.Path, "/", 3)
			if len(parts) != 3 {
				return "", errors.New("目标槽位路径无效")
			}
			next := parts[0] + "/" + parts[1]
			if container != "" && container != next {
				return "", errors.New("单个存档包必须明确选择一个目标存档容器")
			}
			container = next
		}
		_, leaf, ok := strings.Cut(container, "/")
		if !ok || leaf == "" {
			return "", errors.New("请选择目标存档容器")
		}
		files := make(map[string][]byte, len(s.Files))
		for name, data := range s.Files {
			files[leaf+"/"+name] = data
		}
		s.Files, s.Roots = files, []string{leaf}
	}
	root, e := os.OpenRoot(m.WorkspaceDir)
	if e != nil {
		return "", e
	}
	defer root.Close()
	targets, e := saveTargets(m, root)
	if e != nil {
		return "", e
	}
	sums := map[string]string{}
	for _, x := range expected {
		sums[x.Path] = x.Digest
	}
	type edit struct {
		target SaveTarget
		data   []byte
		old    []byte
		temp   string
	}
	var edits []edit
	matched := 0
	defer func() {
		for _, x := range edits {
			if x.temp != "" {
				root.Remove(x.temp)
			}
		}
	}()
	// A slot can have several files. Never import only a part of that slot.
	available := map[string]int{}
	for _, t := range targets {
		_, rel, _ := strings.Cut(t.Path, "/")
		if compatibleSaveTitle(s.TitleID, t.TitleID) {
			available[strings.ToLower(rel)]++
		}
	}
	skip := map[string]bool{}
	for name := range s.Files {
		leaf, _, _ := strings.Cut(name, "/")
		if available[strings.ToLower(name)] != 1 {
			skip[leaf] = true
		}
	}
	for _, file := range s.Names() {
		leaf, _, _ := strings.Cut(file, "/")
		if skip[leaf] {
			continue
		}
		var hits []SaveTarget
		for _, t := range targets {
			_, rel, _ := strings.Cut(t.Path, "/")
			if compatibleSaveTitle(s.TitleID, t.TitleID) && strings.EqualFold(rel, file) {
				hits = append(hits, t)
			}
		}
		if len(hits) == 0 {
			continue
		}
		if len(hits) != 1 || sums[hits[0].Path] != hits[0].Digest {
			return "", fmt.Errorf("槽位 %s 已改变或匹配不唯一，请重新预览", file)
		}
		matched++
		t := hits[0]
		data := s.Files[file]
		if e := saveshare.Payload(t.File, data); e != nil {
			return "", e
		}
		old, e := root.ReadFile(t.Path)
		if e != nil || saveshare.Digest(old) != t.Digest {
			return "", errors.New("目标文件已变化")
		}
		data, e = prepareReplacementData(m, t, old, data, file, convert)
		if e != nil {
			return "", e
		}
		if bytes.Equal(old, data) {
			continue
		}
		edits = append(edits, edit{t, data, old, t.Path + "." + saveKey() + ".tmp"})
	}
	if matched != len(expected) || len(sums) != matched {
		return "", errors.New("匹配结果已变化，请重新选择备份")
	}
	if len(edits) == 0 {
		return "", errors.New("没有需要替换的文件")
	}
	recovery := filepath.Join(filepath.Dir(m.WorkspaceDir), "replacements", saveKey())
	if e = os.MkdirAll(recovery, 0700); e != nil {
		return "", e
	}
	for _, x := range edits {
		path := filepath.Join(recovery, filepath.FromSlash(x.target.Path))
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return "", e
		}
		if e = writeExclusive(path, x.old); e != nil {
			return "", e
		}
		if e = root.WriteFile(x.temp, x.data, 0600); e != nil {
			return "", e
		}
	}
	for i, x := range edits {
		b, err := root.ReadFile(x.target.Path)
		if err == nil && !bytes.Equal(b, x.old) {
			err = errors.New("目标文件已变化")
		}
		if err == nil {
			err = root.Rename(x.temp, x.target.Path)
		}
		if err != nil {
			failed := false
			for j := i - 1; j >= 0; j-- {
				y := edits[j]
				now, rerr := root.ReadFile(y.target.Path)
				if rerr != nil || !bytes.Equal(now, y.data) || root.WriteFile(y.temp, y.old, 0600) != nil || root.Rename(y.temp, y.target.Path) != nil {
					failed = true
				}
			}
			if failed {
				return "", fmt.Errorf("部分文件回滚失败，请从 %s 恢复", recovery)
			}
			return "", fmt.Errorf("已取消整批替换并回滚：%w", err)
		}
	}
	return recovery, nil
}

func (d *Desktop) InspectLibraryCollection(workspaceID, titleID string) (SaveSource, error) {
	m, e := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if e != nil {
		return SaveSource{}, e
	}
	root, e := os.OpenRoot(m.WorkspaceDir)
	if e != nil {
		return SaveSource{}, e
	}
	defer root.Close()
	slot, e := readLibraryCollection(m, root, titleID)
	if e != nil {
		return SaveSource{}, e
	}
	return d.shares.set(slot), nil
}
func readLibraryCollection(m RawWorkspaceManifest, root *os.Root, titleID string) (saveshare.Slot, error) {
	targets, e := saveTargets(m, root)
	if e != nil {
		return saveshare.Slot{}, e
	}
	seen := map[string]bool{}
	var dirs []string
	for _, t := range targets {
		if t.TitleID != titleID {
			continue
		}
		parts := strings.SplitN(t.Path, "/", 3)
		dir := parts[0] + "/" + parts[1]
		if !seen[dir] {
			dirs = append(dirs, dir)
			seen[dir] = true
		}
	}
	collection, e := saveshare.ReadLocalDirectories(root.FS(), dirs)
	if e == nil && collection.TitleID != titleID {
		return saveshare.Slot{}, errors.New("游戏 ID 已变化，请重新选择")
	}
	if e != nil {
		return saveshare.Slot{}, e
	}
	return unwrapGTAStory(collection)
}
