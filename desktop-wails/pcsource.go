package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/pcsaves"
	"xcsavebeta/saveformat/gta"
)

var pcSourceName = regexp.MustCompile(`^SARC[0-9]{4}$`)
var pcVersionDir = regexp.MustCompile(`(?i)^v([1-9][0-9]{0,5})$`)

func pcSourceASAV(data []byte) (saveshare.Slot, error) {
	name := pcsaves.ASAVSlot(data)
	if !pcSourceName.MatchString(name) || pcsaves.ASAVVersion(data) != 2 {
		return saveshare.Slot{}, errors.New("请选择 VODKA 的 Xbox ASAV v2 存档或完整版本 ZIP")
	}
	plain, err := gta.DecodePCV2(data, name)
	if err != nil {
		return saveshare.Slot{}, err
	}
	if err = gta.ValidateJSAV(plain); err != nil {
		return saveshare.Slot{}, err
	}
	return saveshare.Slot{Platform: "pc", Title: "Grand Theft Auto VI", TitleID: "GTA6", Roots: []string{name}, Files: map[string][]byte{name: plain}}, nil
}

func validatePCSource(slot saveshare.Slot) error {
	if slot.Platform != "pc" {
		return nil
	}
	if slot.TitleID != "GTA6" || len(slot.Files) == 0 || len(slot.Files) > 64 {
		return errors.New("PC 存档清单无效")
	}
	for name, data := range slot.Files {
		if !pcSourceName.MatchString(name) {
			return errors.New("PC 存档槽位无效")
		}
		if err := gta.ValidateJSAV(data); err != nil {
			return fmt.Errorf("%s：%w", name, err)
		}
	}
	return nil
}

func pcSourceEntry(name string) bool {
	leaf := path.Base(name)
	return leaf == "0" || leaf == "1" || leaf == "blobs" || leaf == "manifest" ||
		vodkaVersionName.MatchString(leaf) || strings.EqualFold(path.Ext(leaf), ".asav") || pcSourceName.MatchString(leaf)
}

// Select versions from bounded names before reading their bytes. A long save
// history must not use the payload budget of the current slot collection.
func pcSourceLatestNames(names []string) map[string]bool {
	type candidate struct {
		name, group string
		version     int
	}
	var candidates []candidate
	latest := map[string]int{}
	selected := map[string]bool{}
	for _, name := range names {
		if !pcSourceEntry(name) {
			continue
		}
		leaf, parent := path.Base(name), path.Dir(name)
		group, version := parent, 0
		if match := vodkaVersionName.FindStringSubmatch(leaf); match != nil {
			version, _ = strconv.Atoi(match[1])
		} else if leaf == "0" || leaf == "1" || leaf == "blobs" || leaf == "manifest" {
			if match := pcVersionDir.FindStringSubmatch(path.Base(parent)); match != nil {
				group = path.Dir(parent)
				version, _ = strconv.Atoi(match[1])
			}
		} else {
			selected[name] = true
			continue
		}
		if old, ok := latest[group]; !ok || version > old {
			latest[group] = version
		}
		candidates = append(candidates, candidate{name, group, version})
	}
	for _, row := range candidates {
		if row.version == latest[row.group] {
			selected[row.name] = true
		}
	}
	return selected
}

func readPCSourceZIP(data []byte) (saveshare.Slot, bool, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return saveshare.Slot{}, false, nil
	}
	if len(data) > saveshare.ZipLimit || len(z.File) > 2048 {
		return saveshare.Slot{}, true, errors.New("PC 存档包过大或文件过多")
	}
	seen := map[string]bool{}
	var names []string
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || seen[strings.ToLower(name)] || entry.Flags&1 != 0 || (!entry.Mode().IsRegular() && !entry.Mode().IsDir()) {
			return saveshare.Slot{}, true, errors.New("存档 ZIP 含有重复、链接或异常路径")
		}
		seen[strings.ToLower(name)] = true
		if !entry.FileInfo().IsDir() {
			names = append(names, name)
		}
		if strings.EqualFold(path.Base(name), "param.sfo") {
			return saveshare.Slot{}, false, nil
		}
		if path.Base(name) == saveshare.PCManifest {
			slot, e := saveshare.ReadLocalZip(data)
			if e == nil {
				e = validatePCSource(slot)
			}
			return slot, true, e
		}
	}
	entries := map[string][]byte{}
	selected := pcSourceLatestNames(names)
	var total int64
	for _, entry := range z.File {
		if !selected[entry.Name] {
			continue
		}
		if entry.UncompressedSize64 > saveshare.Limit {
			return saveshare.Slot{}, true, errors.New("PC 存档文件过大")
		}
		r, e := entry.Open()
		if e != nil {
			return saveshare.Slot{}, true, e
		}
		b, e := io.ReadAll(io.LimitReader(r, int64(saveshare.Limit)-total+1))
		r.Close()
		total += int64(len(b))
		if e != nil || uint64(len(b)) != entry.UncompressedSize64 || total > saveshare.Limit {
			return saveshare.Slot{}, true, errors.New("PC 存档读取或 CRC 校验失败，合计最多 64 MB")
		}
		entries[entry.Name] = b
	}
	return pcSourceCollection(entries)
}

func readPCSourceDir(root *os.Root) (saveshare.Slot, bool, error) {
	base := "."
	for _, candidate := range []string{"7952987A/saves", "data/7952987A/saves", "saves"} {
		if info, err := root.Stat(candidate); err == nil && info.IsDir() {
			base = candidate
			break
		}
	}
	entries := map[string][]byte{}
	var names []string
	count, total := 0, int64(0)
	ps5, canonical := false, false
	err := fs.WalkDir(root.FS(), base, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		count++
		if count > 4096 || strings.Count(name, "/") > 12 {
			return errors.New("请选择具体游戏的存档目录，目录内容过多")
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return errors.New("存档目录不能包含链接")
		}
		if entry.IsDir() {
			if name != base && saveshare.Private(name) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(entry.Name(), "param.sfo") {
			ps5 = true
			return nil
		}
		if entry.Name() == saveshare.PCManifest {
			canonical = true
			return nil
		}
		if !pcSourceEntry(name) {
			return nil
		}
		names = append(names, name)
		return nil
	})
	if ps5 {
		return saveshare.Slot{}, false, nil
	}
	if canonical {
		slot, e := saveshare.ReadLocalDir(root.FS())
		if e == nil {
			e = validatePCSource(slot)
		}
		return slot, true, e
	}
	if err != nil {
		return saveshare.Slot{}, true, err
	}
	selected := pcSourceLatestNames(names)
	for _, name := range names {
		if !selected[name] {
			continue
		}
		info, e := root.Lstat(name)
		if e != nil {
			return saveshare.Slot{}, true, e
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > saveshare.Limit-total {
			return saveshare.Slot{}, true, errors.New("PC 存档合计最多 64 MB")
		}
		f, e := root.Open(name)
		if e != nil {
			return saveshare.Slot{}, true, e
		}
		b, e := io.ReadAll(io.LimitReader(f, saveshare.Limit-total+1))
		f.Close()
		if e != nil || int64(len(b)) != info.Size() {
			return saveshare.Slot{}, true, errors.New("读取期间 PC 存档已变化")
		}
		total += int64(len(b))
		entries[name] = b
	}
	return pcSourceCollection(entries)
}

func pcSourceCollection(entries map[string][]byte) (saveshare.Slot, bool, error) {
	type version struct {
		number int
		files  map[string][]byte
		data   []byte
	}
	latest := map[string]version{}
	raw := map[string]map[string][]byte{}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		data, leaf, parent := entries[name], path.Base(name), path.Dir(name)
		if match := vodkaVersionName.FindStringSubmatch(leaf); match != nil {
			n, _ := strconv.Atoi(match[1])
			if old, ok := latest[parent]; ok && old.number >= n {
				continue
			}
			files, err := vodkaVersionFiles(data)
			if err != nil {
				return saveshare.Slot{}, true, fmt.Errorf("%s：%w", leaf, err)
			}
			latest[parent] = version{number: n, files: files}
		} else if leaf == "0" || leaf == "1" || leaf == "blobs" || leaf == "manifest" {
			if raw[parent] == nil {
				raw[parent] = map[string][]byte{}
			}
			raw[parent][leaf] = data
		} else if pcsaves.ASAVVersion(data) == 2 {
			latest[name] = version{data: data}
		}
	}
	for parent, files := range raw {
		group, n := parent, 0
		if match := pcVersionDir.FindStringSubmatch(path.Base(parent)); match != nil {
			group = path.Dir(parent)
			n, _ = strconv.Atoi(match[1])
		}
		if old, ok := latest[group]; ok && old.number > n {
			continue
		}
		if _, exists := latest[group]; exists && latest[group].number == n {
			return saveshare.Slot{}, true, errors.New("同一 PC 槽位版本重复，请只保留一个来源")
		}
		latest[group] = version{number: n, files: files}
	}
	if len(latest) == 0 {
		return saveshare.Slot{}, false, nil
	}
	out := saveshare.Slot{Platform: "pc", Title: "Grand Theft Auto VI", TitleID: "GTA6", Files: map[string][]byte{}}
	totalPlain := 0
	groups := make([]string, 0, len(latest))
	for group := range latest {
		groups = append(groups, group)
	}
	slices.Sort(groups)
	for _, group := range groups {
		v := latest[group]
		data := v.data
		if v.files != nil {
			meta, err := vodkaManifest(v.files["manifest"])
			if err != nil {
				return out, true, err
			}
			if !pcSourceName.MatchString(meta[0]) {
				out.Excluded++
				continue
			}
			data, _, _, err = vodkaVersionParts(v.files)
			if err != nil {
				return out, true, err
			}
		}
		slot, err := pcSourceASAV(data)
		if err != nil {
			return out, true, err
		}
		for name, payload := range slot.Files {
			totalPlain += len(payload)
			if totalPlain > saveshare.Limit {
				return out, true, errors.New("解包后的剧情存档合计最多 64 MB，请分批导入")
			}
			if out.Files[name] != nil {
				return out, true, fmt.Errorf("%s 有多个来源，请选择同一个玩家的存档目录", name)
			}
			out.Files[name] = payload
			out.Roots = append(out.Roots, name)
		}
	}
	slices.Sort(out.Roots)
	if len(out.Roots) == 0 {
		return out, true, errors.New("这个目录没有受支持的剧情槽位；非剧情数据未导入")
	}
	if len(out.Roots) > 64 {
		return out, true, errors.New("一次最多导入 64 个槽位")
	}
	return out, true, nil
}
