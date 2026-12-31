// Package editorhost supplies the native workspace and editor protocol shared by migrated modules.
package editorhost

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Mutation struct {
	Action string
	Values map[string]any
}
type Entry struct {
	ID, Category, Title, Description string
	Properties                       []map[string]any
	Actions                          []map[string]any
	Tags                             []string
}
type Document interface {
	Bytes() []byte
	Entries() []Entry
	Updated(map[string]Mutation) (Document, error)
}
type TitleProvider interface{ SupportsTitle(string) bool }
type Spec struct {
	ID, Title, Description, Directory, Filename string
	Files                                       map[string]string // accepted savedata-directory -> filename alternatives
	DirectoryPattern                            string
	RequireDirectoryLeaf                        bool
	Titles                                      []string
	Limit                                       int64
	Parse                                       func([]byte) (Document, error)
	ValidateSlot                                func(string, []byte) error
	Categories                                  []map[string]any
}
type Config struct{ ID, Root, Private, Pack, Platform string }

func Environment() Config {
	return Config{os.Getenv("XCSAVE_WORKSPACE_ID"), os.Getenv("XCSAVE_WORKSPACE_PATH"), os.Getenv("XCSAVE_MODULE_DATA_DIR"), os.Getenv("XCSAVE_WORKSPACE_PACK"), os.Getenv("XCSAVE_WORKSPACE_PLATFORM")}
}

type Workspace struct {
	ID                    string
	Errors                []string
	Doc                   Document
	spec                  Spec
	cfg                   Config
	manifest, file, sfo   string
	manifestHash, sfoHash [32]byte
}
type Error struct {
	Message string
	Status  int
}

func (e *Error) Error() string { return e.Message }
func invalid(s string) error   { return &Error{s, 400} }
func randomID() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func safe(path string, dir bool) error {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) {
		return invalid("需要绝对工作区路径")
	}
	for p := path; ; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return invalid("路径发生重定向，请重新导入")
		}
		if p == path && ((dir && !info.IsDir()) || (!dir && !info.Mode().IsRegular())) {
			return invalid("路径类型异常")
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	real, e := filepath.EvalSymlinks(path)
	if e != nil {
		return e
	}
	if filepath.Clean(real) != path {
		return invalid("路径发生重定向")
	}
	return nil
}
func read(path string, limit int64) ([]byte, error) {
	if e := safe(path, false); e != nil {
		return nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || info.Size() > limit {
		return nil, invalid("文件大小超过支持范围")
	}
	b := make([]byte, info.Size())
	n, e := f.ReadAt(b, 0)
	if e != nil || n != len(b) {
		return nil, invalid("文件读取不完整")
	}
	return b, nil
}
func inside(root, path string) bool {
	r, e := filepath.Rel(root, path)
	return e == nil && (r == "." || filepath.IsLocal(r))
}

var prefixPattern = regexp.MustCompile(`^image-[0-9]{3,}$`)
var titlePattern = regexp.MustCompile(`^(CUSA|PPSA)[0-9]{5}$`)
var reservedLeaf = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\..*)?$`)

func leaf(s string) bool {
	return len(s) > 0 && len(s) <= 255 && !strings.ContainsAny(s, "/\\:\x00<>|?*\"") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ") && !reservedLeaf.MatchString(s) && strings.IndexFunc(s, func(r rune) bool { return r < 32 }) < 0
}
func psf(b []byte) (string, string, error) {
	bad := invalid("同槽 param.sfo 无效")
	if len(b) < 20 || string(b[:4]) != "\x00PSF" {
		return "", "", bad
	}
	le := binary.LittleEndian
	v, ks, ds, n := int(le.Uint32(b[4:])), int(le.Uint32(b[8:])), int(le.Uint32(b[12:])), int(le.Uint32(b[16:]))
	if (v != 0x100 && v != 0x101) || n < 1 || n > 1024 || ks < 20+n*16 || ds < ks || ds > len(b) {
		return "", "", bad
	}
	values := map[string][]byte{}
	for i := 0; i < n; i++ {
		r := b[20+i*16:]
		k := ks + int(le.Uint16(r))
		kind := le.Uint16(r[2:])
		used, cap, offset := int(le.Uint32(r[4:])), int(le.Uint32(r[8:])), int(le.Uint32(r[12:]))
		if k >= ds || used > cap || offset > len(b)-ds || cap > len(b)-ds-offset {
			return "", "", bad
		}
		end := bytes.IndexByte(b[k:ds], 0)
		if end <= 0 {
			return "", "", bad
		}
		name := string(b[k : k+end])
		if _, exists := values[name]; exists {
			return "", "", bad
		}
		values[name] = nil
		if name == "TITLE_ID" || name == "SAVEDATA_DIRECTORY" || name == "CATEGORY" {
			if kind != 0x204 {
				return "", "", bad
			}
			values[name] = b[ds+offset : ds+offset+used]
		}
	}
	title := strings.TrimSuffix(string(values["TITLE_ID"]), "\x00")
	if !titlePattern.MatchString(title) || (strings.HasPrefix(title, "CUSA") && !bytes.Equal(values["CATEGORY"], []byte{'s', 'd', 0})) {
		return "", "", bad
	}
	return title, strings.TrimSuffix(string(values["SAVEDATA_DIRECTORY"]), "\x00"), nil
}
func Open(s Spec, c Config) *Workspace {
	w := &Workspace{spec: s, cfg: c, ID: c.ID}
	if e := w.load(); e != nil {
		w.Errors = append(w.Errors, e.Error())
	}
	return w
}
func (w *Workspace) load() error {
	c, s := w.cfg, w.spec
	if c.ID == "" || c.Root == "" || c.Private == "" {
		return invalid("请在客户端关联存档后重新打开模块")
	}
	if c.Platform != "" && c.Platform != "ps5" {
		return invalid("请关联主机工作区中的本作存档")
	}
	if !filepath.IsAbs(c.Private) || inside(c.Root, c.Private) || inside(c.Root, filepath.Join(c.Private, "backups")) {
		return invalid("备份目录不能位于工作区内")
	}
	if e := safe(c.Root, true); e != nil {
		return e
	}
	w.manifest = filepath.Join(c.Root, "workspace.json")
	raw, e := read(w.manifest, 1<<20)
	if e != nil {
		return e
	}
	var m struct {
		ID     string `json:"id"`
		Images []struct{ Prefix, Leaf, TitleID string }
	}
	if e = json.Unmarshal(raw, &m); e != nil || m.ID != c.ID || m.Images == nil || len(m.Images) > 800 {
		return invalid("工作区清单或编号无效")
	}
	w.manifestHash = sha256.Sum256(raw)
	matches := 0
	for _, im := range m.Images {
		known := false
		for _, id := range s.Titles {
			known = known || id == im.TitleID
		}
		if !known {
			continue
		}
		if !prefixPattern.MatchString(im.Prefix) || !leaf(im.Leaf) {
			w.Errors = append(w.Errors, "镜像目录名异常")
			continue
		}
		folder := filepath.Join(c.Root, im.Prefix, im.Leaf)
		sfo := filepath.Join(folder, "sce_sys", "param.sfo")
		b, e := read(sfo, 65536)
		if e != nil {
			w.Errors = append(w.Errors, "无法读取同槽元数据")
			continue
		}
		title, directory, e := psf(b)
		if e != nil || title != im.TitleID {
			w.Errors = append(w.Errors, "同槽元数据与游戏编号不符")
			continue
		}
		if s.RequireDirectoryLeaf && im.Leaf != directory && im.Leaf != "sdimg_"+directory {
			w.Errors = append(w.Errors, "镜像目录与同槽元数据不匹配，请重新关联完整生涯槽")
			continue
		}
		filename := s.Filename
		if len(s.Files) > 0 {
			filename = s.Files[directory]
			if !leaf(filename) {
				continue
			}
		} else if s.DirectoryPattern != "" {
			if matched, err := regexp.MatchString(s.DirectoryPattern, directory); err != nil || !matched {
				continue
			}
		} else if directory != s.Directory {
			continue
		}
		file := filepath.Join(folder, filename)
		if c.Pack != "" {
			a, ea := os.Stat(file)
			b, eb := os.Stat(c.Pack)
			if ea == nil && eb == nil && os.SameFile(a, b) {
				w.Errors = append(w.Errors, "不能编辑导入原包，请创建工作副本")
				continue
			}
		}
		data, e := read(file, s.Limit)
		if e != nil {
			w.Errors = append(w.Errors, "无法读取游戏进度槽")
			continue
		}
		if s.ValidateSlot != nil {
			if e = s.ValidateSlot(directory, data); e != nil {
				w.Errors = append(w.Errors, e.Error())
				continue
			}
		}
		doc, e := s.Parse(data)
		if e != nil {
			w.Errors = append(w.Errors, e.Error())
			continue
		}
		if provider, ok := doc.(TitleProvider); ok && !provider.SupportsTitle(title) {
			w.Errors = append(w.Errors, "游戏文件版本与同槽元数据中的游戏编号不匹配")
			continue
		}
		matches++
		w.Doc, w.file, w.sfo, w.sfoHash = doc, file, sfo, sha256.Sum256(b)
	}
	if matches != 1 {
		w.Doc = nil
		if matches > 1 {
			return invalid("请单独关联一个符合条件的游戏槽")
		}
		if len(w.Errors) == 0 {
			return invalid("未找到支持的游戏槽 " + s.Directory)
		}
	}
	return nil
}
func (w *Workspace) validate() error {
	for _, x := range []struct {
		p     string
		h     [32]byte
		limit int64
	}{{w.manifest, w.manifestHash, 1 << 20}, {w.sfo, w.sfoHash, 65536}, {w.file, sha256.Sum256(w.Doc.Bytes()), w.spec.Limit}} {
		b, e := read(x.p, x.limit)
		if e != nil || sha256.Sum256(b) != x.h {
			return &Error{"工作区、同槽元数据或游戏文件已变化，请重开编辑器", 409}
		}
	}
	return nil
}
func stage(folder string, data []byte) (string, error) {
	f, e := os.CreateTemp(folder, ".xcsave-*.tmp")
	if e != nil {
		return "", e
	}
	p := f.Name()
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(p)
		return "", e
	}
	return p, nil
}
func (w *Workspace) Persist(actions map[string]Mutation) error {
	if w.Doc == nil {
		return invalid("缺少符合格式的单一游戏槽")
	}
	if e := w.validate(); e != nil {
		return e
	}
	next, e := w.Doc.Updated(actions)
	if e != nil {
		return e
	}
	committed, e := w.spec.Parse(next.Bytes())
	if e != nil {
		return e
	}
	dir := filepath.Join(w.cfg.Private, "backups")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if e = safe(dir, true); e != nil {
		return e
	}
	backup := filepath.Join(dir, randomID()+".bak")
	f, e := os.OpenFile(backup, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(w.Doc.Bytes())
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	b, e := read(backup, w.spec.Limit)
	if e != nil || !bytes.Equal(b, w.Doc.Bytes()) {
		return invalid("写前备份校验失败")
	}
	pending, e := stage(filepath.Dir(w.file), next.Bytes())
	if e != nil {
		return e
	}
	defer os.Remove(pending)
	b, e = read(pending, w.spec.Limit)
	if e != nil || !bytes.Equal(b, next.Bytes()) {
		return invalid("暂存文件校验失败")
	}
	if e = w.validate(); e != nil {
		return e
	}
	installed, e := os.Stat(pending)
	if e != nil {
		return e
	}
	if e = os.Rename(pending, w.file); e != nil {
		return e
	}
	b, e = read(w.file, w.spec.Limit)
	if e != nil || !bytes.Equal(b, next.Bytes()) {
		current, se := os.Stat(w.file)
		if se == nil && os.SameFile(current, installed) && current.ModTime() == installed.ModTime() {
			restore, re := stage(filepath.Dir(w.file), w.Doc.Bytes())
			if re == nil {
				defer os.Remove(restore)
				_ = os.Rename(restore, w.file)
			}
		}
		return &Error{"保存回读失败，请从模块写前备份或原始导入包恢复", 500}
	}
	w.Doc = committed
	return nil
}
