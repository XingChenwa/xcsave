package main

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsavebeta/pcsaves"
)

type PCProfile struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Label string `json:"label"`
}

type PCSaveRecord struct {
	vodkaSource   []byte
	vodkaSeed     []byte
	vodkaTemplate []byte
	ImportedFrom  string       `json:"importedFrom,omitempty"`
	Vodka         *VodkaOrigin `json:"vodka,omitempty"`
	EditorTitle   string       `json:"editorTitle,omitempty"`
	SourceName    string       `json:"sourceName,omitempty"`
	ID            string       `json:"id"`
	Kind          string       `json:"kind"`
	Module        string       `json:"module"`
	Created       int64        `json:"created"`
	Slot          pcsaves.Slot `json:"slot"`
}

type PCSaveState struct {
	Standalone []PCSaveRecord `json:"standalone"`
	Profiles   []PCProfile    `json:"profiles"`
	Selected   string         `json:"selected"`
	Folder     string         `json:"folder"`
	Slots      []pcsaves.Slot `json:"slots"`
	Records    []PCSaveRecord `json:"records"`
	Warnings   []string       `json:"warnings"`
}

type PCSavePreview struct {
	Token       string       `json:"token"`
	Source      string       `json:"source"`
	Destination string       `json:"destination"`
	Incoming    pcsaves.Slot `json:"incoming"`
	Previous    pcsaves.Slot `json:"previous"`
}
type pcPending struct {
	PCSavePreview
	share    *PCShareSelection
	slotPath string
	record   PCSaveRecord
	profile  PCProfile
	root     string
	expires  time.Time
}
type pcManager struct {
	sync.Mutex
	pending       pcPending
	vodkaTemplate *vodkaVersionDraft
	progress      vodkaProgressState
}
type pcSettings struct {
	Paths    []string `json:"paths"`
	Selected string   `json:"selected"`
}

func pcID() string {
	var b [12]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func pcProfile(path, label string) (PCProfile, error) {
	if !filepath.IsAbs(path) {
		return PCProfile{}, errors.New("请选择本机存档目录")
	}
	path = filepath.Clean(path)
	if parent, slot := pcSlotParent(path); slot != "" {
		path = parent
	}
	names, err := pcsaves.Names(path)
	if err != nil {
		return PCProfile{}, err
	}
	if len(names) == 0 && !strings.EqualFold(filepath.Base(path), "saves") {
		if f, e := os.Lstat(filepath.Join(path, "saves")); e == nil && f.IsDir() {
			path = filepath.Join(path, "saves")
			names, err = pcsaves.Names(path)
			if err != nil {
				return PCProfile{}, err
			}
		}
	}
	if len(names) == 0 {
		entries, e := os.ReadDir(path)
		if e != nil {
			return PCProfile{}, e
		}
		if !pcProfileMarker(path, entries) {
			return PCProfile{}, errors.New("请选择实际包含 SARC 槽位的目录")
		}
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return PCProfile{}, err
	}
	sum := sha256.Sum256([]byte(strings.ToLower(path)))
	account := filepath.Base(path)
	for dir := path; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if strings.EqualFold(filepath.Base(dir), "saves") {
			account = filepath.Base(filepath.Dir(dir))
			if !equalPS5Path(dir, path) {
				account += " · " + filepath.Base(path)
			}
			break
		}
	}
	return PCProfile{ID: hex.EncodeToString(sum[:12]), Path: path, Label: label + " · " + account}, nil
}

func pcProfiles(cfg pcSettings) []PCProfile {
	seen := map[string]bool{}
	var profiles []PCProfile
	add := func(path, label string) {
		p, err := pcProfile(path, label)
		if err == nil && !seen[p.ID] {
			profiles = append(profiles, p)
			seen[p.ID] = true
		}
	}
	// On macOS UserConfigDir points to ~/Library/Application Support.
	// Never recursively search the home folder or all application data.
	bases := []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("PROGRAMDATA")}
	if runtime.GOOS == "darwin" {
		bases = nil
		if base, err := os.UserConfigDir(); err == nil && filepath.IsAbs(base) {
			bases = []string{base}
		}
	}
	for _, base := range bases {
		if base == "" {
			continue
		}
		for _, app := range []string{"app.skuza.vodka", "VIctoryBogdy", "FusionLarp", "larp", "vodka", "whiskey", "darner", "gimzzy"} {
			if runtime.GOOS == "darwin" {
				if info, err := os.Lstat(filepath.Join(base, app)); err != nil || !info.IsDir() {
					continue
				}
			}
			dir := filepath.Join(base, app, "data")
			for _, hit := range pcAutomaticProfiles(dir) {
				add(hit.Path, app)
			}
		}
	}
	for _, path := range cfg.Paths {
		add(path, "PC")
	}
	return profiles
}

func pcConfigPath() string { return filepath.Join(accountDataDir(), "pc", "gta6.json") }

func pcConfig() (pcSettings, error) {
	var cfg pcSettings
	raw, err := os.ReadFile(pcConfigPath())
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(raw, &cfg)
	return cfg, err
}

func pcChoose(title string) (string, error) {
	return application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title: title, CanChooseDirectories: true, CanChooseFiles: false,
	}).PromptForSingleSelection()
}

func (d *Desktop) pcRoot(profile PCProfile) (string, error) {
	base, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return "", err
	}
	dir, err := pcBackupDir(base)
	if err != nil {
		return "", err
	}
	if pcInside(dir, profile.Path) || pcInside(profile.Path, dir) {
		return "", errors.New("PC 存档目录与备份目录不能相互包含")
	}
	return filepath.Join(dir, profile.ID), nil
}

func (d *Desktop) pcLocation(id string) (PCProfile, string, error) {
	cfg, err := pcConfig()
	if err != nil {
		return PCProfile{}, "", err
	}
	for _, p := range pcProfiles(cfg) {
		if p.ID == id {
			root, err := d.pcRoot(p)
			return p, root, err
		}
	}
	return PCProfile{}, "", errors.New("存档目录已变化，请重新选择")
}

// PCSaveLibrary remembers only folders selected by the user.
func (d *Desktop) PCSaveLibrary(id string, choose bool) (PCSaveState, error) {
	var path string
	var err error
	if choose {
		path, err = pcChoose("选择 GTA6 的 saves 目录 / Select the GTA6 saves folder")
		if err != nil {
			return PCSaveState{}, err
		}
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	return d.pcLibrary(id, path)
}

func (d *Desktop) pcLibrary(id, path string) (PCSaveState, error) {
	var out PCSaveState
	cfg, err := pcConfig()
	if err != nil {
		return out, err
	}
	changed := false
	if path != "" {
		p, e := pcProfile(path, "PC")
		if e != nil {
			return out, e
		}
		if _, e = d.pcRoot(p); e != nil {
			return out, e
		}
		if !slices.ContainsFunc(cfg.Paths, func(v string) bool { return equalPS5Path(v, p.Path) }) {
			cfg.Paths = append(cfg.Paths, p.Path)
			changed = true
		}
		id = p.ID
	}
	looseRoot, err := d.pcStandaloneRoot()
	if err != nil {
		return out, err
	}
	out.Standalone, err = pcListRecords(looseRoot, &out.Warnings)
	if err != nil {
		return out, err
	}
	out.Profiles = pcProfiles(cfg)
	if len(out.Profiles) == 0 {
		return out, nil
	}
	if id == "" {
		id = cfg.Selected
	}
	index := slices.IndexFunc(out.Profiles, func(p PCProfile) bool { return p.ID == id })
	if index < 0 {
		if id != "" {
			out.Warnings = append(out.Warnings, "上次选择的目录不可用，请核对当前目录。")
		}
		index = 0
	}
	p := out.Profiles[index]
	out.Selected = p.ID
	out.Folder, err = d.pcRoot(p)
	if err != nil {
		return out, err
	}
	if changed || (id == p.ID && id != cfg.Selected) {
		cfg.Selected = p.ID
		b, e := json.Marshal(cfg)
		if e != nil {
			return out, e
		}
		if e = writePS5UploadFileAtomic(pcConfigPath(), b, 0600); e != nil {
			return out, e
		}
	}
	names, err := pcsaves.Names(p.Path)
	if err != nil {
		return out, err
	}
	for _, name := range names {
		s, err := pcsaves.Read(filepath.Join(p.Path, name))
		if err != nil {
			out.Warnings = append(out.Warnings, name+" · "+err.Error())
		} else {
			out.Slots = append(out.Slots, s.Slot)
		}
	}
	out.Records, err = pcListRecords(out.Folder, &out.Warnings)
	return out, err
}

func pcListRecords(root string, warnings *[]string) ([]PCSaveRecord, error) {
	var records []PCSaveRecord
	entries, e := os.ReadDir(root)
	if e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	for _, entry := range entries {
		if !entry.IsDir() || !pcRecordID.MatchString(entry.Name()) {
			continue
		}
		record, _, err := pcLoadRecord(root, entry.Name())
		if err != nil {
			*warnings = append(*warnings, entry.Name()+" · "+err.Error())
			continue
		}
		records = append(records, record)
	}
	slices.SortFunc(records, func(a, b PCSaveRecord) int { return cmp.Compare(b.Created, a.Created) })
	return records, nil
}

var pcRecordID = regexp.MustCompile("^pc-([a-f0-9]{24})-[a-f0-9]{24}$")

func pcLoadRecord(root, id string) (PCSaveRecord, string, error) {
	var record PCSaveRecord
	match := pcRecordID.FindStringSubmatch(id)
	if match == nil || match[1] != filepath.Base(root) {
		return record, "", errors.New("无效的 PC 副本编号")
	}
	dir := filepath.Join(root, id)
	info, err := os.Lstat(dir)
	if err != nil {
		return record, "", err
	}
	if !info.IsDir() {
		return record, "", errors.New("PC 副本目录无效")
	}
	meta := filepath.Join(dir, "record.json")
	info, err = os.Lstat(meta)
	if err != nil {
		return record, "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 16384 {
		return record, "", errors.New("PC 副本记录损坏")
	}
	raw, err := os.ReadFile(meta)
	if err != nil {
		return record, "", err
	}
	if json.Unmarshal(raw, &record) != nil || record.ID != id || !pcsaves.IsSlot(record.Slot.Name) ||
		record.Slot.Number != strings.ToUpper(record.Slot.Name[:8]) ||
		(record.EditorTitle != "" && (record.Kind != "module" || !pcEditorTitle(record.EditorTitle))) ||
		((match[1] == pcStandaloneID) != (record.SourceName != "")) ||
		(record.Kind != "backup" && record.Kind != "auto" && record.Kind != "module") {
		return record, "", errors.New("PC 副本记录损坏")
	}
	files := filepath.Join(dir, "files")
	f, err := os.Lstat(files)
	if err != nil {
		return record, "", err
	}
	if !f.IsDir() {
		return record, "", errors.New("副本文件目录无效")
	}
	return record, filepath.Join(files, record.Slot.Name), nil
}

// Immutable backups and editable module copies are always different records.
func pcStore(root, kind, module string, s pcsaves.Snapshot) (PCSaveRecord, error) {
	record := PCSaveRecord{Kind: kind, Module: module, Slot: s.Slot}
	return pcStoreRecord(root, record, &s, nil)
}

func pcStoreRecord(root string, r PCSaveRecord, s *pcsaves.Snapshot, story []byte) (PCSaveRecord, error) {
	r.ID = "pc-" + filepath.Base(root) + "-" + pcID()
	r.Created = time.Now().UnixMilli()
	if err := os.MkdirAll(root, 0700); err != nil {
		return r, err
	}
	dir, err := os.MkdirTemp(root, ".pending-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	files := filepath.Join(dir, "files")
	if err = os.Mkdir(files, 0700); err != nil {
		return r, err
	}
	if s != nil {
		if err = s.WriteNew(files); err != nil {
			return r, err
		}
	}
	if r.EditorTitle != "" {
		if err = writePCEditorCopy(files, root, r, story); err != nil {
			return r, err
		}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	if err = os.WriteFile(filepath.Join(dir, "record.json"), b, 0600); err != nil {
		return r, err
	}
	if err = os.Rename(dir, filepath.Join(root, r.ID)); err != nil {
		return r, err
	}
	_, path, err := pcLoadRecord(root, r.ID)
	if err != nil {
		return r, err
	}
	if s != nil {
		return r, s.Verify(path)
	}
	return r, nil
}

func (d *Desktop) BackupPCSave(profile, name string) (int, error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p, root, err := d.pcLocation(profile)
	if err != nil {
		return 0, err
	}
	names, err := pcsaves.Names(p.Path)
	if err != nil {
		return 0, err
	}
	if name != "" {
		if !slices.Contains(names, name) {
			return 0, errors.New("找不到所选槽位")
		}
		names = []string{name}
	}
	if len(names) == 0 {
		return 0, errors.New("没有可备份的槽位")
	}
	for i, n := range names {
		s, err := pcsaves.Read(filepath.Join(p.Path, n))
		if err == nil {
			_, err = pcStore(root, "backup", "", s)
		}
		if err != nil {
			return i, fmt.Errorf("已备份 %d 个槽位，%s 失败：%w", i, n, err)
		}
	}
	return len(names), nil
}

func (d *Desktop) ExportPCSave(profile, name string) (bool, error) {
	if !pcsaves.IsSlot(name) {
		return false, errors.New("无效的槽位")
	}
	dest, err := pcChoose("选择导出目录 / Select an export folder")
	if err != nil || dest == "" {
		return false, err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	p, root, err := d.pcLocation(profile)
	if err != nil {
		return false, err
	}
	s, err := pcsaves.Read(filepath.Join(p.Path, name))
	if err != nil {
		return false, err
	}
	dest, err = pcExportFolder(dest, root)
	if err != nil {
		return false, err
	}
	if err = s.Export(dest); err != nil {
		return false, err
	}
	return true, nil
}

func pcExportFolder(dest, root string) (string, error) {
	dest, err := pcSavePath(dest)
	if err != nil {
		return "", err
	}
	cfg, err := pcConfig()
	if err != nil {
		return "", err
	}
	protected := []string{filepath.Dir(root)}
	for _, other := range pcProfiles(cfg) {
		protected = append(protected, other.Path)
	}
	for _, dir := range protected {
		if pcInside(dir, dest) {
			return "", errors.New("请选择游戏存档以外的目录")
		}
	}
	for parent := dest; parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
		if pcsaves.IsSlot(filepath.Base(parent)) {
			return "", errors.New("请选择游戏存档以外的目录")
		}
	}
	return dest, nil
}

func (d *Desktop) OpenPCSaveFolder(profile string, backups bool) error {
	p, root, err := d.pcLocation(profile)
	if err != nil {
		return err
	}
	if !backups {
		return openFolderPath(p.Path)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	return openFolderPath(root)
}

func (d *Desktop) PreviewPCSave(profile, recordID string) (PCSavePreview, error) {
	path := ""
	if recordID == "" {
		var err error
		path, err = pcChoose("选择 SARC 槽位文件夹 / Select a SARC slot folder")
		if err != nil || path == "" {
			return PCSavePreview{}, err
		}
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	return d.pcPreview(profile, recordID, path)
}

func (d *Desktop) pcPreview(profile, recordID, path string) (PCSavePreview, error) {
	d.pc.pending = pcPending{}
	var view PCSavePreview
	p, root, err := d.pcLocation(profile)
	if err != nil {
		return view, err
	}
	var record PCSaveRecord
	if recordID != "" {
		record, path, err = pcLoadRecord(root, recordID)
	} else {
		path, err = pcsaves.ResolveSource(path)
	}
	if err != nil {
		return view, err
	}
	next, err := pcReadSource(path, record)
	if err != nil {
		return view, err
	}
	if recordID != "" && record.Kind != "module" && record.Slot.Digest != next.Digest {
		return view, errors.New("备份校验失败，已停止恢复")
	}
	before, err := pcsaves.Target(p.Path, next.Number)
	if err != nil {
		return view, err
	}
	if before.Digest == next.Digest {
		return view, errors.New("该槽位内容相同，无需替换")
	}
	if record.EditorTitle != "" && (before.Name != record.Slot.Name || before.Digest != record.Slot.Digest) {
		return view, errors.New("原槽位在编辑期间已变化，请导出副本或重新打开")
	}
	view = PCSavePreview{Token: pcID(), Source: path, Destination: p.Path, Incoming: next.Slot, Previous: before.Slot}
	if record.EditorTitle != "" {
		view.Source = filepath.Join(filepath.Dir(path), pcEditorFile(record))
	}
	d.pc.pending = pcPending{PCSavePreview: view, slotPath: path, record: record, profile: p, root: root, expires: time.Now().Add(5 * time.Minute)}
	return view, nil
}

func (d *Desktop) ApplyPCSave(token string) (logErr error) {
	defer d.logs.operation("workspace", "写入 PC 存档")(&logErr)
	d.pc.Lock()
	defer d.pc.Unlock()
	v := d.pc.pending
	d.pc.pending = pcPending{}
	if token == "" || token != v.Token || time.Now().After(v.expires) {
		return errors.New("预览已失效，请重新选择存档")
	}
	p, root, err := d.pcLocation(v.profile.ID)
	if err != nil {
		return err
	}
	if p != v.profile || root != v.root {
		return errors.New("存档或备份目录已变化，请重新确认")
	}
	before, err := pcsaves.Target(p.Path, v.Incoming.Number)
	if err != nil {
		return err
	}
	if before.Slot != v.Previous {
		return errors.New("存档已变化，请重新预览")
	}
	var s pcsaves.Snapshot
	if v.share != nil {
		s, _, err = d.pcShareStory(*v.share, before)
	} else {
		s, err = pcReadSource(v.slotPath, v.record)
	}
	if err != nil {
		return err
	}
	if s.Slot != v.Incoming {
		return errors.New("存档已变化，请重新预览")
	}
	if before.Name != "" {
		if _, err = pcStore(root, "auto", "", before); err != nil {
			return fmt.Errorf("原档备份失败，已停止替换：%w", err)
		}
	}
	return pcsaves.Install(p.Path, before, s)
}
