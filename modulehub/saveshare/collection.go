package saveshare

import (
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
)

func (s Slot) Count() int { return max(1, len(s.Roots)) }

// A prefix identifies a slot. Only its leaf is retained, never the outer
// account/export folder. No archive entry is extracted using its supplied path.
func read(names []string, open func(string) (io.ReadCloser, error)) (Slot, error) {
	return readSave(names, open, false)
}

func readSave(names []string, open func(string) (io.ReadCloser, error), allowWrapped bool) (Slot, error) {
	for _, name := range names {
		if path.Base(name) == PCManifest {
			return readPC(names, open, name)
		}
	}
	remaining := int64(Limit)
	var prefixes []string
	seen := map[string]bool{}
	for _, n := range names {
		lower := strings.ToLower(n)
		if seen[lower] {
			return Slot{}, fmt.Errorf("存档文件名冲突")
		}
		seen[lower] = true
		if path.Base(lower) != "param.sfo" {
			continue
		}
		prefix := path.Dir(n)
		if strings.EqualFold(path.Base(prefix), "sce_sys") {
			prefix = path.Dir(prefix)
		}
		prefixes = append(prefixes, prefix)
	}
	if len(prefixes) <= 1 {
		return readSlot(names, open, &remaining, allowWrapped)
	}
	if len(prefixes) > 64 {
		return Slot{}, fmt.Errorf("一个包最多包含 64 个槽位")
	}
	slices.Sort(prefixes)
	groups := map[string][]string{}
	for _, n := range names {
		match := ""
		for _, prefix := range prefixes {
			if prefix == "." || strings.HasPrefix(n, prefix+"/") {
				if match != "" {
					return Slot{}, fmt.Errorf("槽位目录不能相互嵌套或重复")
				}
				match = prefix
			}
		}
		if match == "" {
			return Slot{}, fmt.Errorf("存在无法识别的槽外文件，请仅选择解密后的存档目录")
		}
		groups[match] = append(groups[match], n)
	}
	out := Slot{Files: map[string][]byte{}}
	roots := map[string]bool{}
	for i, prefix := range prefixes {
		slot, e := readSlot(groups[prefix], open, &remaining, allowWrapped)
		if e != nil {
			return Slot{}, fmt.Errorf("第 %d 个槽位：%w", i+1, e)
		}
		if i == 0 {
			out.Title, out.TitleID = slot.Title, slot.TitleID
		}
		out.Progresses = append(out.Progresses, slot.Progress)
		if slot.TitleID != out.TitleID {
			return Slot{}, fmt.Errorf("游戏 ID 不同，请按游戏分别提交")
		}
		leaf := path.Base(prefix)
		if Private(leaf) || roots[strings.ToLower(leaf)] {
			return Slot{}, fmt.Errorf("槽位名称重复或无效")
		}
		roots[strings.ToLower(leaf)] = true
		out.Roots = append(out.Roots, leaf)
		for n, b := range slot.Files {
			out.Files[leaf+"/"+n] = b
		}
	}
	out.Progress = summarizeProgress(out.Progresses)
	return out, nil
}
