package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsavebeta/pcsaves"
	"xcsavebeta/saveformat/gta"
	"xcsavebeta/sfo"
)

// This namespace contains standalone copies, never a destination profile.
const pcStandaloneID = "000000000000000000000000"

func pcEditorTitle(title string) bool {
	switch title {
	case "PPSA01547", "PPSA38500", "PPSA29660":
		return true
	}
	return false
}

// Only the two installed legacy editors use this layout. Modules which declare
// native PC workspaces continue to receive the complete, original SARC tree.
func pcEditorFor(m externalModuleManifest) string {
	title := pcEditorCatalogTitle(m.ID, m.Platforms, m.TitleIDs, m.WorkspaceMode)
	if m.ID == "gta6-standard-editor" && m.UI == "editor" || m.ID == "gta6-story-editor" && m.UI == "web" {
		return title
	}
	return ""
}

// Store entries have no UI descriptor. Always recheck the installed manifest
// before creating a workspace.
func pcEditorCatalogTitle(id string, platforms, titles []string, mode string) string {
	if id != "gta6-standard-editor" && id != "gta6-story-editor" {
		return ""
	}
	if mode == "none" || !slices.Contains(platforms, "ps5") || supportsPCModule(platforms, titles, mode) {
		return ""
	}
	for _, title := range titles {
		if title = strings.ToUpper(title); pcEditorTitle(title) {
			return title
		}
	}
	return ""
}

func (d *Desktop) pcStandaloneRoot() (string, error) {
	base, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "pc", "GTA6", pcStandaloneID), nil
}

func (d *Desktop) pcRecordRoot(profile string) (string, error) {
	if profile == pcStandaloneID {
		return d.pcStandaloneRoot()
	}
	_, root, err := d.pcLocation(profile)
	return root, err
}

func pcEditorManifest(root string, r PCSaveRecord) RawWorkspaceManifest {
	return RawWorkspaceManifest{
		Schema: 1, ID: r.ID, CreatedAt: r.Created, Host: "pc", HostName: "PC", LocalOnly: true, DecryptScope: "slot",
		WorkspaceDir: filepath.Join(root, r.ID, "files", "editor"),
		Images:       []RawWorkspaceImage{{Index: 0, Prefix: "image-000", Leaf: "pc-save", TitleID: r.EditorTitle, Title: "GTA VI", ModuleID: r.Module}},
		Titles:       []RawWorkspaceTitle{{TitleID: "GTA6", Name: "GTA VI", ModuleID: r.Module, SaveCount: 1, ImageCount: 1}},
	}
}

func pcEditorLeaf(r PCSaveRecord) string {
	// A user may have saved memory.dat as a .asav file. Slot 15 in a
	// regular PC SARC folder is not necessarily a fixed-size autosave.
	if r.SourceName != "" && r.Slot.Number == "SARC0015" && r.Slot.Size == 2<<20 {
		return "memory.dat"
	}
	return r.Slot.Number
}

func pcEditorFile(r PCSaveRecord) string {
	return filepath.Join("editor", "image-000", "pc-save", pcEditorLeaf(r))
}

func writePCEditorCopy(files, root string, r PCSaveRecord, story []byte) error {
	if r.Vodka != nil {
		return writeVodkaEditorCopy(files, root, r, story)
	}
	if pcsaves.ASAVSlot(story) != r.Slot.Number || pcsaves.ASAVVersion(story) != r.Slot.ASAVVersion {
		return errors.New("ASAV 文件头与槽号不匹配，无法用此编辑器打开")
	}
	// The installed editors support ASAV v1 and JSAV. For v2 place only
	// validated JSAV in the editor and keep the original template outside.
	content := story
	if r.Slot.ASAVVersion == 2 {
		var err error
		content, err = gta.DecodePCV2(story, pcEditorLeaf(r))
		if err != nil {
			return fmt.Errorf("无法读取 ASAV v2：%w", err)
		}
		if r.SourceName != "" {
			if err = os.WriteFile(filepath.Join(files, "source.asav"), story, 0600); err != nil {
				return err
			}
		}
	}
	// Local display metadata only. No account, console or system data is
	// imported from another save or returned to the PC slot.
	fields := map[string]sfo.Field{
		"TITLE_ID": sfoUTF8Field(sfo.Field{}, r.EditorTitle),
		"TITLE":    sfoUTF8Field(sfo.Field{}, "GTA VI"),
		"SUBTITLE": sfoUTF8Field(sfo.Field{}, "PC · "+r.Slot.Number),
	}
	meta, err := rebuildSFO([]byte{0, 'P', 'S', 'F', 1, 1, 0, 0}, &sfo.File{Fields: fields})
	if err != nil {
		return err
	}
	dir := filepath.Join(files, "editor")
	image := filepath.Join(dir, "image-000", "pc-save")
	if err = os.MkdirAll(filepath.Join(image, "sce_sys"), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(image, "sce_sys", "param.sfo"), meta, 0600); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(files, pcEditorFile(r)), content, 0600); err != nil {
		return err
	}
	if err = writeRawWorkspaceManifest(dir, pcEditorManifest(root, r)); err != nil {
		return err
	}
	copy, err := readPCEditorCopy(files, r, story)
	if err != nil {
		return err
	}
	if !bytes.Equal(copy, story) {
		return errors.New("存档校验失败，文件内容已变化")
	}
	return nil
}

func readPCEditorCopy(files string, r PCSaveRecord, template []byte) ([]byte, error) {
	if r.Vodka != nil {
		return readVodkaEditorCopy(files, r)
	}
	root, err := os.OpenRoot(files)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := pcEditorFile(r)
	for _, path := range []string{"editor", filepath.Dir(filepath.Dir(name)), filepath.Dir(name)} {
		info, e := root.Lstat(path)
		if e != nil {
			return nil, e
		}
		if !info.IsDir() {
			return nil, errors.New("副本文件目录无效")
		}
	}
	data, err := pcReadFile(root, name)
	if err != nil {
		return nil, err
	}
	if r.Slot.ASAVVersion == 2 {
		if r.SourceName != "" {
			template, err = pcReadFile(root, "source.asav")
			if err != nil {
				return nil, err
			}
			if fmt.Sprintf("%x", sha256.Sum256(template)) != r.Slot.Digest {
				return nil, errors.New("副本的原槽位已变化，无法写回")
			}
		} else if template == nil {
			s, err := pcsaves.Read(filepath.Join(files, r.Slot.Name))
			if err != nil {
				return nil, err
			}
			if s.Digest != r.Slot.Digest {
				return nil, errors.New("副本的原槽位已变化，无法写回")
			}
			template = s.Story()
		}
		if pcsaves.ASAVSlot(template) != r.Slot.Number {
			return nil, errors.New("ASAV 副本已损坏或槽号不匹配")
		}
		return gta.EncodePCV2(data, template, pcEditorLeaf(r))
	}
	if pcsaves.ASAVVersion(data) != 1 || pcsaves.ASAVSlot(data) != r.Slot.Number {
		return nil, errors.New("ASAV 副本已损坏或槽号不匹配")
	}
	if _, err = gta.Decode(data, pcEditorLeaf(r)); err != nil {
		return nil, err
	}
	return data, nil
}

func pcReadFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > pcsaves.MaxSize {
		return nil, errors.New("ASAV 文件长度无效")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, pcsaves.MaxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() {
		return nil, errors.New("ASAV 副本已损坏或槽号不匹配")
	}
	return data, nil
}

// Standalone ASAV files have no verified PC companion files. Give the editor a
// private copy and offer Save As only, without registering a live destination.
func (d *Desktop) PreparePCASAV(path, module string) (string, error) {
	tool, err := d.pcTool(module)
	if err != nil {
		return "", err
	}
	if tool.PCEditorTitle == "" {
		return "", errors.New("请选择支持独立 ASAV 文件的 GTA6 编辑器")
	}
	path, err = pcSavePath(path)
	if err != nil {
		return "", err
	}
	number, err := pcASAVHeader(path)
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, pcsaves.MaxSize+1))
	if err != nil {
		return "", err
	}
	if len(data) > pcsaves.MaxSize || pcsaves.ASAVSlot(data) != number {
		return "", errors.New("ASAV 文件长度无效")
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return "", err
	}
	record := PCSaveRecord{Kind: "module", Module: module, EditorTitle: tool.PCEditorTitle, SourceName: filepath.Base(path),
		Slot: pcsaves.Slot{Name: number, Number: number, Size: int64(len(data)), Format: "ASAV", ASAVVersion: pcsaves.ASAVVersion(data), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}}
	r, err := pcStoreRecord(root, record, nil, data)
	return r.ID, err
}

func pcReadSource(path string, r PCSaveRecord) (pcsaves.Snapshot, error) {
	s, err := pcsaves.Read(path)
	if err != nil || r.EditorTitle == "" {
		return s, err
	}
	if r.SourceName != "" || s.Digest != r.Slot.Digest {
		return s, errors.New("副本的原槽位已变化，无法写回")
	}
	edited, err := readPCEditorCopy(filepath.Dir(path), r, s.Story())
	if err != nil {
		return s, err
	}
	return s.WithStory(edited)
}

func (d *Desktop) ExportPCASAV(id string) (result bool, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("export-asav", 3, "正在读取 ASAV 导出副本")
	defer p.finish(&operationErr)
	match := pcRecordID.FindStringSubmatch(id)
	if match == nil {
		return false, errors.New("无效的 PC 副本编号")
	}
	root, err := d.pcRecordRoot(match[1])
	if err != nil {
		return false, err
	}
	r, path, err := pcLoadRecord(root, id)
	if err != nil {
		return false, err
	}
	if r.EditorTitle == "" {
		return false, errors.New("无效的 PC 副本编号")
	}
	p.stage(1, "请选择 ASAV 保存位置")
	target, err := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title: "另存 ASAV / Save ASAV as", Filename: r.Slot.Number + "-edited.asav",
	}).PromptForSingleSelection()
	if err != nil || target == "" {
		if err == nil {
			p.cancel()
		}
		return false, err
	}
	if !strings.EqualFold(filepath.Ext(target), ".asav") {
		target += ".asav"
	}
	folder, err := pcExportFolder(filepath.Dir(target), root)
	if err != nil {
		return false, err
	}
	target = filepath.Join(folder, filepath.Base(target))
	p.stage(2, "正在校验 ASAV 编辑副本")
	data, err := readPCEditorCopy(filepath.Dir(path), r, nil)
	if err != nil {
		return false, err
	}
	p.stage(3, "正在保存并校验 ASAV 文件")
	if err = pcSaveNewASAV(target, data); err != nil {
		return false, err
	}
	return true, nil
}

func pcSaveNewASAV(target string, data []byte) error {
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return errors.New("目标文件已存在，请另选文件名")
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(target)
		return err
	}
	saved, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(saved, data) {
		return errors.New("存档校验失败，文件内容已变化")
	}
	return nil
}
