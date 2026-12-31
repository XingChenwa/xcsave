// Package saveshare validates and repacks a decrypted PlayStation save or same-game slot collection.
// Never extract user-supplied names onto disk or forward private console metadata.
package saveshare

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"xcsave/modulehub"
	"xcsave/modulehub/sfo"
)

const Limit = 64 << 20
const ZipLimit = Limit + (1 << 20)

type Item struct {
	Platform     string                   `json:"platform,omitempty"`
	AuthorBadges []modulehub.ProfileBadge `json:"authorBadges,omitempty"`
	PreviewURL   string                   `json:"previewUrl,omitempty"`
	AuthorID     string                   `json:"authorId,omitempty"`
	Following    bool                     `json:"following,omitempty"`
	Downloaded   int64                    `json:"downloaded,omitempty"`
	Rating       int                      `json:"rating,omitempty"`
	Works        int                      `json:"works,omitempty"`
	Issues       int                      `json:"issues,omitempty"`
	Previous     string                   `json:"previous,omitempty"`
	Preview      bool                     `json:"preview,omitempty"`
	Owner        string                   `json:"owner,omitempty"`
	Author       string                   `json:"author,omitempty"`
	Review       string                   `json:"review,omitempty"`
	Tags         string                   `json:"tags,omitempty"`
	GameVersion  string                   `json:"gameVersion,omitempty"`
	Region       string                   `json:"region,omitempty"`
	Cover        string                   `json:"cover,omitempty"`
	Downloads    int64                    `json:"downloads,omitempty"`
	Likes        int                      `json:"likes,omitempty"`
	Liked        bool                     `json:"liked,omitempty"`
	Favorite     bool                     `json:"favorite,omitempty"`
	ID           string                   `json:"id"`
	Title        string                   `json:"title"`
	TitleID      string                   `json:"titleId"`
	Description  string                   `json:"description"`
	Created      int64                    `json:"created"`
	Status       string                   `json:"status"`
	Size         int64                    `json:"size"`
	Digest       string                   `json:"digest"`
	Slots        int                      `json:"slots,omitempty"`
	Files        []string                 `json:"files"`
	Progress     string                   `json:"progress,omitempty"`
	Progresses   []string                 `json:"progresses,omitempty"`
}
type Slot struct {
	Excluded       int      // Local-only count of non-story native slots, never packed.
	Platform       string   // "pc" for a sanitised PC story collection
	Roots          []string // non-empty for multi-slot packages, relative to the sanitized archive
	Title, TitleID string
	Progress       string
	Progresses     []string // aligned with Roots when the package has several slots
	Files          map[string][]byte
}

func (s Slot) Names() []string {
	names := []string{}
	for n := range s.Files {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

var gameID = regexp.MustCompile("^[A-Z]{4}[0-9]{5}$")

func Metadata(raw []byte) (string, string, error) {
	f, e := sfo.Parse(raw)
	if e != nil {
		return "", "", fmt.Errorf("无法读取 param.sfo")
	}
	name := f.String("MAINTITLE")
	if name == "" {
		name = f.Title()
	}
	if !gameID.MatchString(f.TitleID()) || name == "" || !utf8.ValidString(name) || len(name) > 512 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", "", fmt.Errorf("param.sfo 缺少有效游戏标题或 Title ID")
	}
	return name, f.TitleID(), nil
}

// ProgressOf reads the in-game progress text from param.sfo. A missing or
// unreadable field returns "" and does not reject the save.
func ProgressOf(raw []byte) string {
	f, e := sfo.Parse(raw)
	if e != nil {
		return ""
	}
	return f.Progress()
}

func summarizeProgress(list []string) string {
	seen := map[string]bool{}
	parts := make([]string, 0, len(list))
	for _, item := range list {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		parts = append(parts, item)
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2, 3:
		return strings.Join(parts, "、")
	default:
		return strings.Join(parts[:3], "、") + fmt.Sprintf(" 等 %d 个进度", len(parts))
	}
}
func safe(n string) bool {
	if n == "." || !fs.ValidPath(n) || len(n) > 256 || strings.ContainsAny(n, "\\:") || strings.IndexFunc(n, unicode.IsControl) >= 0 {
		return false
	}
	for p := range strings.SplitSeq(n, "/") {
		if strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") {
			return false
		}
	}
	return true
}
func Private(n string) bool {
	for p := range strings.SplitSeq(strings.ToLower(n), "/") {
		if p == "sce_sys" || p == "sce_pfs" || p == "param.sfo" || p == "keystone" || strings.HasPrefix(p, "chives.") || strings.HasPrefix(p, ".") || p == "__macosx" || p == "thumbs.db" || p == "desktop.ini" {
			return true
		}
	}
	return false
}
func Payload(n string, b []byte) error {
	lower := strings.ToLower(path.Base(n))
	if !safe(n) || Private(n) || strings.HasPrefix(lower, "sdimg") || strings.HasPrefix(lower, "encrypted") || len(b) == 0 || len(b) > Limit {
		return fmt.Errorf("不支持的存档文件 %s", n)
	}
	switch path.Ext(lower) {
	case ".zip", ".rar", ".7z", ".tar", ".gz", ".img", ".iso", ".pfs", ".enc", ".exe", ".dll", ".js", ".html", ".bat", ".cmd", ".ps1", ".lnk", ".url", ".msi", ".vbs", ".sh", ".scr", ".com", ".hta", ".reg":
		return fmt.Errorf("不接受镜像、压缩包或程序 %s", n)
	}
	for _, magic := range []string{"PK\x03\x04", "MZ", "\x7fELF", "Rar!", "7z\xbc\xaf\x27\x1c"} {
		if bytes.HasPrefix(b, []byte(magic)) {
			return fmt.Errorf("请提供解密并解包后的游戏文件")
		}
	}
	return nil
}
func ReadZip(b []byte) (Slot, error) {
	if len(b) > ZipLimit {
		return Slot{}, fmt.Errorf("压缩包超过限制")
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(z.File) > 512 {
		return Slot{}, fmt.Errorf("ZIP 无效或文件过多")
	}
	entries := map[string]*zip.File{}
	for _, f := range z.File {
		n := strings.TrimSuffix(f.Name, "/")
		if !safe(n) || f.Flags&1 != 0 || (!f.Mode().IsRegular() && !f.Mode().IsDir()) {
			return Slot{}, fmt.Errorf("拒绝加密、链接或异常 ZIP 路径")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if entries[n] != nil {
			return Slot{}, fmt.Errorf("ZIP 文件名重复")
		}
		entries[n] = f
	}
	names := []string{}
	for n := range entries {
		names = append(names, n)
	}
	return read(names, func(n string) (io.ReadCloser, error) { return entries[n].Open() })
}

// ReadLocalZip accepts wrapped GTA VI story files so the desktop client can
// decode ASAV locally. Public shares still use ReadZip and require JSAV.
func ReadLocalZip(b []byte) (Slot, error) {
	if len(b) > ZipLimit {
		return Slot{}, fmt.Errorf("压缩包超过限制")
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(z.File) > 512 {
		return Slot{}, fmt.Errorf("ZIP 无效或文件过多")
	}
	entries := map[string]*zip.File{}
	for _, f := range z.File {
		n := strings.TrimSuffix(f.Name, "/")
		if !safe(n) || f.Flags&1 != 0 || (!f.Mode().IsRegular() && !f.Mode().IsDir()) {
			return Slot{}, fmt.Errorf("拒绝加密、链接或异常 ZIP 路径")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if entries[n] != nil {
			return Slot{}, fmt.Errorf("ZIP 文件名重复")
		}
		entries[n] = f
	}
	names := []string{}
	for n := range entries {
		names = append(names, n)
	}
	return readSave(names, func(n string) (io.ReadCloser, error) { return entries[n].Open() }, true)
}
func ReadDir(root fs.FS) (Slot, error) {
	return ReadDirectories(root, []string{"."})
}
func ReadLocalDir(root fs.FS) (Slot, error) {
	return ReadLocalDirectories(root, []string{"."})
}

// ReadDirectories scans just the selected slot folders in a local workspace,
// excluding workspace.json and unselected games from the exchange.
func ReadDirectories(root fs.FS, dirs []string) (Slot, error) {
	return readDirectories(root, dirs, false)
}
func ReadLocalDirectories(root fs.FS, dirs []string) (Slot, error) {
	return readDirectories(root, dirs, true)
}
func readDirectories(root fs.FS, dirs []string, allowWrapped bool) (Slot, error) {
	if len(dirs) == 0 || len(dirs) > 64 {
		return Slot{}, fmt.Errorf("请选择 1 至 64 个槽位")
	}
	names := []string{}
	for _, dir := range dirs {
		if !fs.ValidPath(dir) {
			return Slot{}, fmt.Errorf("无效的槽位路径")
		}
		e := fs.WalkDir(root, dir, func(n string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if n == "." {
				return nil
			}
			if !safe(n) || len(names) >= 512 || (!d.IsDir() && !d.Type().IsRegular()) {
				return fmt.Errorf("目录含链接、异常路径或过多文件")
			}
			if !d.IsDir() {
				names = append(names, n)
			}
			return nil
		})
		if e != nil {
			return Slot{}, e
		}
	}
	return readSave(names, func(n string) (io.ReadCloser, error) { return root.Open(n) }, allowWrapped)
}
func readSlot(names []string, open func(string) (io.ReadCloser, error), remaining *int64, allowWrapped bool) (Slot, error) {
	var out Slot
	var meta, prefix string
	seen := map[string]bool{}
	for _, n := range names {
		l := strings.ToLower(n)
		if seen[l] {
			return out, fmt.Errorf("存档文件名冲突")
		}
		seen[l] = true
		if path.Base(l) == "param.sfo" {
			if meta != "" {
				return out, fmt.Errorf("包含多个槽位，请单独选择一个槽位目录")
			}
			meta = n
			prefix = strings.TrimSuffix(n, path.Base(n))
			if strings.EqualFold(path.Base(path.Dir(n)), "sce_sys") {
				prefix = strings.TrimSuffix(strings.TrimSuffix(prefix, "/"), path.Base(path.Dir(n)))
			}
		}
	}
	if meta == "" {
		return out, fmt.Errorf("请选择含 sce_sys/param.sfo 的单个已解密槽位")
	}

	load := func(n string, max int64) ([]byte, error) {
		f, e := open(n)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, max+1))
		if e != nil || int64(len(b)) > max {
			return nil, fmt.Errorf("文件损坏或解包超过限制（64 MB）")
		}
		return b, nil
	}
	b, e := load(meta, 1<<20)
	if e != nil {
		return out, e
	}
	out.Title, out.TitleID, e = Metadata(b)
	if e != nil {
		return out, e
	}
	out.Progress = ProgressOf(b)
	out.Files = map[string][]byte{}
	for _, n := range names {
		if !strings.HasPrefix(n, prefix) {
			return out, fmt.Errorf("包内混有其他目录，请单独打包槽位")
		}
		rel := strings.TrimPrefix(n, prefix)
		if Private(rel) {
			continue
		}
		lower := strings.ToLower(n)
		if strings.HasSuffix(lower, ".bin") && seen[strings.TrimSuffix(lower, ".bin")] {
			return out, fmt.Errorf("不支持主机原始加密存档对，请先解密并解包")
		}
		if len(out.Files) >= 64 {
			return out, fmt.Errorf("每个槽位最多 64 个游戏文件")
		}
		data, e := load(n, *remaining)
		if e != nil {
			return out, e
		}
		if e = Payload(rel, data); e != nil {
			return out, e
		}
		if !allowWrapped && gtaTitleID[out.TitleID] && storyFileName.MatchString(path.Base(rel)) && !bytes.HasPrefix(data, []byte("JSAV")) {
			return out, fmt.Errorf("存档不是可读取的 JSAV 文件")
		}
		*remaining -= int64(len(data))
		out.Files[rel] = data
	}
	if len(out.Files) == 0 {
		return out, fmt.Errorf("没有找到已解密的游戏数据")
	}
	out.Progress = WithStoryPercent(out.TitleID, out.Progress, storyPayload(out.Files))
	return out, nil
}

// Emit TITLE, TITLE_ID and the in-game progress. Never reuse account,
// directory or signature fields.
func (s Slot) publicSFO() []byte {
	return buildPublicSFO(s.Title, s.TitleID, s.Progress)
}

func buildPublicSFO(title, titleID, progress string) []byte {
	keys := []string{"TITLE", "TITLE_ID"}
	values := []string{title, titleID}
	if progress != "" {
		keys = append(keys, "SUBTITLE")
		values = append(values, progress)
	}
	keyTable := make([]byte, 0, 32)
	keyOffsets := make([]int, len(keys))
	for i, key := range keys {
		keyOffsets[i] = len(keyTable)
		keyTable = append(keyTable, key...)
		keyTable = append(keyTable, 0)
	}
	for len(keyTable)%4 != 0 {
		keyTable = append(keyTable, 0)
	}
	headerSize := 20 + 16*len(keys)
	dataOffset := headerSize + len(keyTable)
	raw := make([]byte, dataOffset)
	le := binary.LittleEndian
	le.PutUint32(raw[0:], 0x46535000)
	le.PutUint32(raw[4:], 0x101)
	le.PutUint32(raw[8:], uint32(headerSize))
	le.PutUint32(raw[12:], uint32(dataOffset))
	le.PutUint32(raw[16:], uint32(len(keys)))
	copy(raw[headerSize:], keyTable)
	for i, v := range values {
		p := raw[20+i*16:]
		le.PutUint16(p, uint16(keyOffsets[i]))
		le.PutUint16(p[2:], 0x204)
		le.PutUint32(p[4:], uint32(len(v)+1))
		le.PutUint32(p[8:], uint32(len(v)+1))
		le.PutUint32(p[12:], uint32(len(raw)-dataOffset))
		raw = append(raw, []byte(v)...)
		raw = append(raw, 0)
		for len(raw)%4 != 0 {
			raw = append(raw, 0)
		}
	}
	return raw
}

func (s Slot) progressFor(name string) string {
	if len(s.Roots) == 0 {
		return s.Progress
	}
	root := path.Dir(path.Dir(name))
	for i, item := range s.Roots {
		if item == root && i < len(s.Progresses) {
			return s.Progresses[i]
		}
	}
	return ""
}

func (s Slot) Pack() ([]byte, error) {
	if s.Platform == "pc" {
		return packPC(s)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := s.Names()
	if len(s.Roots) == 0 {
		names = append(names, "sce_sys/param.sfo")
	}
	for _, root := range s.Roots {
		names = append(names, root+"/sce_sys/param.sfo")
	}
	for _, n := range names {
		data := s.Files[n]
		if path.Base(n) == "param.sfo" {
			data = buildPublicSFO(s.Title, s.TitleID, s.progressFor(n))
		}
		f, e := w.Create(n)
		if e != nil {
			return nil, e
		}
		if _, e = f.Write(data); e != nil {
			return nil, e
		}
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}
