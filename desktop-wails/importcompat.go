package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"xcsavebeta/sfo"
)

func importImageCountError(expected, actual int) error {
	return fmt.Errorf("导入包与下载记录的镜像数不一致（记录 %d 个，包内 %d 个）。请从同一次备份的完整文件夹重新导入；已有修改请先导出或复制 local/workspace。不要混用不同下载批次的 imported.zip 和 download.json，也不要删除原备份。", expected, actual)
}

// Reconcile plaintext local imports by exact leaf and entry identity. Console
// imports keep their original order because upload linkage uses those indices.
func alignLegacyImageInputs(stage string, dirs []os.DirEntry, record ps5DownloadRecord, input []rawImageInput) ([]rawImageInput, error) {
	if !record.LocalOnly {
		if len(input) == 0 || len(input) != len(dirs) {
			return nil, importImageCountError(len(input), len(dirs))
		}
		return input, nil
	}
	byLeaf := make(map[string]rawImageInput)
	for _, image := range input {
		if old, found := byLeaf[image.Leaf]; found && (old.EntryID != image.EntryID || old.RemotePath != image.RemotePath || old.TitleID != image.TitleID || old.TitleName != image.TitleName) {
			return nil, fmt.Errorf("旧备份中有同名但来源不同的镜像，无法安全匹配。请从完整备份文件夹重新导入，不要手动合并下载记录。")
		}
		byLeaf[image.Leaf] = image
	}
	localMetadataOnly := len(input) == 0 && record.LocalOnly && len(record.Files) == 0 && len(record.Entries) == 0
	if !localMetadataOnly && (len(byLeaf) == 0 || len(byLeaf) != len(dirs)) {
		return nil, importImageCountError(len(byLeaf), len(dirs))
	}
	aligned := make([]rawImageInput, 0, len(dirs))
	seen := make(map[string]bool)
	for _, dir := range dirs {
		name := dir.Name()
		index, err := strconv.Atoi(strings.TrimPrefix(name, "image-"))
		if err != nil || index < 0 || index > 999 || fmt.Sprintf("image-%03d", index) != name || !dir.IsDir() {
			return nil, fmt.Errorf("旧版导入包镜像目录无效，请直接导入完整工作区文件夹")
		}
		leaves, err := os.ReadDir(filepath.Join(stage, name))
		if err != nil || len(leaves) != 1 || !leaves[0].IsDir() {
			return nil, fmt.Errorf("旧版导入包镜像结构不完整，请从同一次完整备份重新导入")
		}
		leaf := leaves[0].Name()
		image, found := byLeaf[leaf]
		if seen[leaf] && !localMetadataOnly {
			return nil, fmt.Errorf("导入包中出现重复镜像，无法关联原下载记录，请重新导入完整备份")
		}
		if !found && !localMetadataOnly {
			return nil, fmt.Errorf("导入包中的镜像与下载记录不匹配，请勿混用不同批次的文件；请重新导入完整备份文件夹")
		}
		if localMetadataOnly {
			meta, err := sfo.ReadFile(filepath.Join(stage, name, leaf, "sce_sys", "param.sfo"))
			if err != nil || strings.TrimSpace(meta.TitleID()) == "" {
				return nil, fmt.Errorf("旧版本地导入缺少可识别的存档元数据，请重新导入包含 sce_sys/param.sfo 的完整工作区")
			}
			image = rawImageInput{Leaf: leaf, TitleID: strings.ToUpper(strings.TrimSpace(meta.TitleID())), TitleName: strings.TrimSpace(meta.Title())}
		}
		image.Index = index
		seen[leaf] = true
		aligned = append(aligned, image)
	}
	return aligned, nil
}
