package gta6

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	xcengine "xcsave/native-modules/gta6/engine"
	"xcsave/native-modules/gta6/ps5format"
)

// GTA VI PS5 title IDs supported by the module (same set as the legacy manifest).
var supportedTitleIDs = map[string]bool{
	"PPSA01547": true,
	"PPSA38500": true,
	"PPSA29660": true,
}

var (
	imagePrefixRe = regexp.MustCompile(`^image-[0-9]{3,}$`)
	storyFileRe   = regexp.MustCompile(`(?i)^(SARC[0-9]{4}|memory\.dat)$`)
)

type wsImage struct {
	Index    int    `json:"index"`
	Prefix   string `json:"prefix"`
	Leaf     string `json:"leaf"`
	TitleID  string `json:"titleId"`
	ModuleID string `json:"moduleId"`
}

type workspaceManifest struct {
	ID        string    `json:"id"`
	Images    []wsImage `json:"images"`
	LocalOnly bool      `json:"localOnly"`
}

// saveSlot is one story save file discovered inside a workspace image directory.
type saveSlot struct {
	Key        string // short stable prefix, e.g. "s1a2b3c4d"
	RelPath    string // image-NNN/leaf/relative-file, slash separated
	AbsPath    string
	Image      wsImage
	Leaf       string // story file leaf name (SARC0000 / memory.dat)
	Label      string // display label (自动保存 / SARC0000)
	Format     string // "JSAV" or "ASAV"
	Size       int64
	SHA256     [32]byte
	Template   []byte // original ASAV bytes for re-wrapping (nil for JSAV)
	Progress   string // SFO SUBTITLE
	Title      string // SFO TITLE
	Engine     *xcengine.Engine
	EngineSlot string // slot name inside Engine (the story file leaf)
}

// workspaceState is the in-memory view of the selected workspace.
type workspaceState struct {
	Root     string
	ID       string
	Manifest workspaceManifest
	Slots    []*saveSlot
	Skipped  []string
	Data     *xcengine.Data
}

func validImageLeaf(leaf string) bool {
	if leaf == "" || leaf == "." || leaf == ".." {
		return false
	}
	if strings.HasSuffix(leaf, ".") || strings.HasSuffix(leaf, " ") {
		return false
	}
	if strings.ContainsAny(leaf, "/\\:\x00") {
		return false
	}
	return true
}

// withinRoot reports whether path stays inside root (both resolved).
func withinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func readWorkspaceManifest(root string) (workspaceManifest, error) {
	var manifest workspaceManifest
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return manifest, fmt.Errorf("工作区目录不可用：%v", err)
	}
	rootResolved, err = filepath.Abs(rootResolved)
	if err != nil {
		return manifest, err
	}
	manifestPath := filepath.Join(rootResolved, "workspace.json")
	realManifest, err := filepath.EvalSymlinks(manifestPath)
	if err != nil || !withinRoot(rootResolved, realManifest) {
		return manifest, fmt.Errorf("工作区清单不存在或路径异常")
	}
	info, err := os.Stat(realManifest)
	if err != nil || !info.Mode().IsRegular() {
		return manifest, fmt.Errorf("工作区清单不可读")
	}
	raw, err := os.ReadFile(realManifest)
	if err != nil {
		return manifest, fmt.Errorf("无法读取工作区清单：%v", err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return manifest, fmt.Errorf("工作区清单格式无效：%v", err)
	}
	return manifest, nil
}

// loadWorkspace scans the workspace and opens one Go engine per story file.
// It is strictly read-only: no files are created or modified while loading.
func loadWorkspace(root, workspaceID, assetsDir string, data *xcengine.Data) (*workspaceState, error) {
	state := &workspaceState{Root: root, ID: workspaceID, Data: data}
	if root == "" {
		return state, nil
	}
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return state, fmt.Errorf("工作区目录不可用：%v", err)
	}
	rootResolved, err = filepath.Abs(rootResolved)
	if err != nil {
		return state, err
	}
	state.Root = rootResolved
	manifest, err := readWorkspaceManifest(rootResolved)
	if err != nil {
		return state, err
	}
	if manifest.ID != workspaceID {
		return state, fmt.Errorf("工作区已变更，请重新打开")
	}
	state.Manifest = manifest

	// Deterministic order: workspace image order, then file path.
	images := append([]wsImage(nil), manifest.Images...)
	sort.SliceStable(images, func(i, j int) bool {
		if images[i].Index != images[j].Index {
			return images[i].Index < images[j].Index
		}
		return images[i].Prefix < images[j].Prefix
	})
	for _, img := range images {
		if !supportedTitleIDs[strings.ToUpper(img.TitleID)] {
			continue
		}
		if !imagePrefixRe.MatchString(img.Prefix) || !validImageLeaf(img.Leaf) {
			state.Skipped = append(state.Skipped, fmt.Sprintf("%s：镜像路径无效", img.Prefix))
			continue
		}
		folder := filepath.Join(rootResolved, img.Prefix, img.Leaf)
		realFolder, err := filepath.EvalSymlinks(folder)
		if err != nil || !withinRoot(rootResolved, realFolder) {
			state.Skipped = append(state.Skipped, fmt.Sprintf("%s/%s：镜像目录不存在", img.Prefix, img.Leaf))
			continue
		}
		info, err := os.Stat(realFolder)
		if err != nil || !info.IsDir() {
			state.Skipped = append(state.Skipped, fmt.Sprintf("%s/%s：镜像目录无效", img.Prefix, img.Leaf))
			continue
		}
		// Every image used for editing needs its own non-empty sce_sys/param.sfo.
		sfoPath := filepath.Join(realFolder, "sce_sys", "param.sfo")
		realSFO, err := filepath.EvalSymlinks(sfoPath)
		sfo := []byte(nil)
		if err == nil && withinRoot(rootResolved, realSFO) {
			if st, err := os.Stat(realSFO); err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= 1<<20 {
				sfo, _ = os.ReadFile(realSFO)
			}
		}
		if len(sfo) == 0 {
			state.Skipped = append(state.Skipped, fmt.Sprintf("%s/%s：缺少有效的 sce_sys/param.sfo，已跳过该镜像", img.Prefix, img.Leaf))
			continue
		}
		title, subtitle := sfoTitleAndSubtitle(sfo)

		files, err := collectStoryFiles(realFolder)
		if err != nil || len(files) == 0 {
			state.Skipped = append(state.Skipped, fmt.Sprintf("%s/%s：未找到 GTA VI 剧情存档文件", img.Prefix, img.Leaf))
			continue
		}
		for _, file := range files {
			realFile, err := filepath.EvalSymlinks(file)
			if err != nil || !withinRoot(rootResolved, realFile) {
				continue
			}
			raw, err := os.ReadFile(realFile)
			if err != nil {
				state.Skipped = append(state.Skipped, fmt.Sprintf("%s：无法读取（%v）", filepath.Base(file), err))
				continue
			}
			if len(raw) < 4 {
				state.Skipped = append(state.Skipped, fmt.Sprintf("%s：文件过短，无法识别格式", filepath.Base(file)))
				continue
			}
			leaf := filepath.Base(file)
			relFile, _ := filepath.Rel(realFolder, file)
			relFile = filepath.ToSlash(relFile)
			relPath := img.Prefix + "/" + img.Leaf + "/" + relFile
			key := slotKeyFor(relPath)
			header := string(raw[:4])
			format := ""
			var template []byte
			var jsavPayload []byte
			switch header {
			case "JSAV":
				format = "JSAV"
				jsavPayload = raw
			case "ASAV":
				format = "ASAV"
				jsav, err := ps5format.Decode(raw)
				if err != nil {
					state.Skipped = append(state.Skipped, fmt.Sprintf("%s：ASAV 校验失败（%v）", leaf, err))
					continue
				}
				if len(jsav) < 4 || string(jsav[:4]) != "JSAV" {
					state.Skipped = append(state.Skipped, fmt.Sprintf("%s：ASAV 内部不是 JSAV 数据", leaf))
					continue
				}
				template = append([]byte(nil), raw...)
				jsavPayload = jsav
			default:
				state.Skipped = append(state.Skipped, fmt.Sprintf("%s：未知的存档文件头 %q", leaf, header))
				continue
			}
			eng := xcengine.NewShared(assetsDir, data)
			infos, err := eng.OpenBytes(leaf, jsavPayload)
			if err != nil {
				state.Skipped = append(state.Skipped, fmt.Sprintf("%s：编辑器无法解析（%v）", leaf, err))
				continue
			}
			if len(infos) == 0 {
				state.Skipped = append(state.Skipped, fmt.Sprintf("%s：未解析到存档槽", leaf))
				continue
			}
			eng.SetSFO(sfo)
			slot := &saveSlot{
				Key:        key,
				RelPath:    relPath,
				AbsPath:    realFile,
				Image:      img,
				Leaf:       leaf,
				Format:     format,
				Size:       int64(len(raw)),
				SHA256:     sha256.Sum256(raw),
				Template:   template,
				Progress:   subtitle,
				Title:      title,
				Engine:     eng,
				EngineSlot: infos[0].File,
			}
			if strings.EqualFold(leaf, "memory.dat") {
				slot.Label = "自动保存"
			} else {
				slot.Label = strings.ToUpper(leaf)
			}
			state.Slots = append(state.Slots, slot)
		}
	}

	// Disambiguate labels when two images share a leaf name (e.g. same SARC id).
	counts := map[string]int{}
	for _, slot := range state.Slots {
		counts[slot.Label]++
	}
	for _, slot := range state.Slots {
		if counts[slot.Label] > 1 {
			slot.Label = slot.Label + " · " + slot.Image.Prefix
		}
	}
	return state, nil
}

// collectStoryFiles walks one image directory for GTA VI story files.
func collectStoryFiles(folder string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(d.Name(), "sce_sys") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		if storyFileRe.MatchString(d.Name()) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func slotKeyFor(relPath string) string {
	sum := sha256.Sum256([]byte(relPath))
	return "s" + hex.EncodeToString(sum[:4])
}

// sfoTitleAndSubtitle reads TITLE / SUBTITLE from a PSP param.sfo (same layout
// as the engine's SFO reader).
func sfoTitleAndSubtitle(raw []byte) (title, subtitle string) {
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(raw[at : at+4]) }
	if len(raw) < 20 || u32(0) != 0x46535000 {
		return "", ""
	}
	keys, data, count := int(u32(8)), int(u32(12)), int(u32(16))
	if count > 256 || 20+count*16 > len(raw) {
		return "", ""
	}
	for i := 0; i < count; i++ {
		at := 20 + 16*i
		name := keys + int(binary.LittleEndian.Uint16(raw[at:at+2]))
		kind := binary.LittleEndian.Uint16(raw[at+2 : at+4])
		length := int(u32(at + 4))
		start := data + int(u32(at+12))
		if name < 0 || name >= len(raw) || start < 0 || start+length > len(raw) {
			continue
		}
		keyBytes := raw[name:]
		for idx, b := range keyBytes {
			if b == 0 {
				keyBytes = keyBytes[:idx]
				break
			}
		}
		key := lossyUTF8(keyBytes)
		if kind == 0x404 && length >= 4 {
			continue
		}
		value := raw[start : start+length]
		for idx, b := range value {
			if b == 0 {
				value = value[:idx]
				break
			}
		}
		text := lossyUTF8(value)
		switch key {
		case "TITLE":
			title = text
		case "SUBTITLE":
			subtitle = text
		}
	}
	return title, subtitle
}

func lossyUTF8(raw []byte) string {
	var out []rune
	for len(raw) > 0 {
		r, size := utf8.DecodeRune(raw)
		if r == utf8.RuneError && size == 1 {
			out = append(out, utf8.RuneError)
		} else {
			out = append(out, r)
		}
		raw = raw[size:]
	}
	return string(out)
}

// slotByKey returns the slot for a key.
func (ws *workspaceState) slotByKey(key string) *saveSlot {
	for _, slot := range ws.Slots {
		if slot.Key == key {
			return slot
		}
	}
	return nil
}

// hashFile returns the current sha256 of a slot's file on disk.
func hashFile(path string) ([32]byte, error) {
	var sum [32]byte
	raw, err := os.ReadFile(path)
	if err != nil {
		return sum, err
	}
	sum = sha256.Sum256(raw)
	return sum, nil
}

// ensureFileReplaced writes data to path atomically via a temp file.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	// Verify the temp file before replacing the target.
	if check, err := os.ReadFile(tmpName); err != nil || !bytes.Equal(check, data) {
		_ = os.Remove(tmpName)
		return fmt.Errorf("临时文件回读校验失败")
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
