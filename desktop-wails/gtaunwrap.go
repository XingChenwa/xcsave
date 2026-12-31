package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/saveformat/gta"
)

func unwrapGTAStory(slot saveshare.Slot) (saveshare.Slot, error) {
	if slot.Files == nil {
		return slot, nil
	}
	changed := false
	for name, data := range slot.Files {
		if !gta.Supports(slot.TitleID, name) || !bytes.HasPrefix(data, []byte("ASAV")) {
			continue
		}
		plain, err := gta.Decode(data, path.Base(name))
		if err != nil {
			return slot, fmt.Errorf("%s 无法自动转换为 JSAV：%w", path.Base(name), err)
		}
		slot.Files[name] = plain
		changed = true
	}
	if changed {
		slot.Progress = saveshare.WithStoryPercent(slot.TitleID, slot.Progress, storyPayloadFromSlot(slot))
		if len(slot.Roots) > 0 {
			original := append([]string(nil), slot.Progresses...)
			slot.Progresses = make([]string, len(slot.Roots))
			for i, root := range slot.Roots {
				files := map[string][]byte{}
				prefix := root + "/"
				for name, data := range slot.Files {
					if strings.HasPrefix(name, prefix) {
						files[strings.TrimPrefix(name, prefix)] = data
					}
				}
				base := ""
				if i < len(original) {
					base = original[i]
				}
				slot.Progresses[i] = saveshare.WithStoryPercent(slot.TitleID, base, storyPayloadFromSlot(saveshare.Slot{TitleID: slot.TitleID, Files: files}))
			}
			slot.Progress = strings.Join(uniqueNonEmpty(slot.Progresses), "、")
		}
	}
	return slot, nil
}

func storyPayloadFromSlot(slot saveshare.Slot) []byte {
	titleID := slot.TitleID
	if titleID == "" {
		titleID = "PPSA01547"
	}
	for name, data := range slot.Files {
		if gta.Supports(titleID, name) && bytes.HasPrefix(data, []byte("JSAV")) {
			return data
		}
	}
	return nil
}

func uniqueNonEmpty(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func workspaceNeedsGTATemplates(manifest RawWorkspaceManifest) bool {
	for _, image := range manifest.Images {
		root := filepath.Join(manifest.WorkspaceDir, image.Prefix, image.Leaf)
		needed := false
		_ = filepath.Walk(root, func(pathName string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() || needed {
				return nil
			}
			if !gta.Supports(image.TitleID, info.Name()) && !gta.Supports(manifestTitleID(manifest), info.Name()) {
				return nil
			}
			raw, readErr := os.ReadFile(pathName)
			if readErr != nil || len(raw) < 4 {
				return nil
			}
			switch string(raw[:4]) {
			case "JSAV", "ASAV":
				needed = true
			}
			return nil
		})
		if needed {
			return true
		}
	}
	return false
}

func manifestTitleID(manifest RawWorkspaceManifest) string {
	if len(manifest.Titles) > 0 {
		return manifest.Titles[0].TitleID
	}
	if len(manifest.Images) > 0 {
		return manifest.Images[0].TitleID
	}
	return ""
}

func retargetDirectImportStory(dir, titleID, consoleLeaf string) error {
	want := ""
	key := strings.ToLower(strings.TrimPrefix(strings.ToLower(filepath.Base(consoleLeaf)), "sdimg_"))
	switch {
	case key == "sce_sdmemory":
		want = "memory.dat"
	case strings.HasPrefix(key, "savedatasarc"):
		suffix := strings.TrimPrefix(key, "savedatasarc")
		if len(suffix) == 4 {
			digits := true
			for _, ch := range suffix {
				if ch < '0' || ch > '9' {
					digits = false
					break
				}
			}
			if digits {
				want = "SARC" + suffix
			}
		}
	}
	if want == "" || !gta.Supports(titleID, want) {
		return nil
	}
	var found []string
	err := filepath.Walk(dir, func(pathName string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return err
		}
		if gta.Supports(titleID, info.Name()) {
			found = append(found, pathName)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return nil
	}
	if len(found) > 1 {
		return fmt.Errorf("导入槽位包含多个剧情文件，无法写入 %s", want)
	}
	if strings.EqualFold(filepath.Base(found[0]), want) && filepath.Dir(found[0]) == dir {
		return nil
	}
	target := filepath.Join(dir, want)
	if _, statErr := os.Stat(target); statErr == nil && !strings.EqualFold(found[0], target) {
		return fmt.Errorf("目标槽位已有 %s，无法改写导入文件名", want)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Rename(found[0], target)
}

func restoreDirectImportConsoleFiles(dst, packPath, leaf, titleID string) error {
	reader, err := zip.OpenReader(packPath)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := filepath.ToSlash(file.Name)
		parts := strings.Split(name, "/")
		if len(parts) < 3 || !strings.EqualFold(parts[1], leaf) {
			continue
		}
		rel := path.Join(parts[2:]...)
		if rel == "." || strings.Contains(rel, "..") {
			return fmt.Errorf("主机存档模板路径无效")
		}
		if gta.Supports(titleID, path.Base(rel)) {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if _, statErr := os.Stat(target); statErr == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		stream, openErr := file.Open()
		if openErr != nil {
			return openErr
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, saveshare.Limit+1))
		closeErr := stream.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if len(data) == 0 || len(data) > saveshare.Limit {
			return fmt.Errorf("主机存档模板无效")
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func convertDirectImportImage(dir, titleID string, templates map[string][]byte) error {
	return filepath.Walk(dir, func(pathName string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return err
		}
		if !gta.Supports(titleID, info.Name()) {
			return nil
		}
		source, readErr := os.ReadFile(pathName)
		if readErr != nil {
			return readErr
		}
		template := templates[strings.ToLower(info.Name())]
		if len(template) == 0 {
			return fmt.Errorf("主机槽位缺少 %s 的原始模板，无法自动转换格式", info.Name())
		}
		converted, convertErr := gta.Convert(source, template, info.Name(), info.Name())
		if convertErr != nil {
			return fmt.Errorf("%s 格式转换失败：%w", info.Name(), convertErr)
		}
		return os.WriteFile(pathName, converted, 0o600)
	})
}

func loadDirectImportTemplates(packPath string) (map[string]map[string][]byte, error) {
	reader, err := zip.OpenReader(packPath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	out := map[string]map[string][]byte{}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := filepath.ToSlash(file.Name)
		parts := strings.Split(name, "/")
		if len(parts) < 3 {
			continue
		}
		leaf := strings.ToLower(parts[1])
		base := strings.ToLower(path.Base(name))
		stream, openErr := file.Open()
		if openErr != nil {
			return nil, openErr
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, saveshare.Limit+1))
		closeErr := stream.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if len(data) == 0 || len(data) > saveshare.Limit {
			return nil, fmt.Errorf("主机存档模板无效")
		}
		if out[leaf] == nil {
			out[leaf] = map[string][]byte{}
		}
		out[leaf][base] = data
	}
	return out, nil
}
