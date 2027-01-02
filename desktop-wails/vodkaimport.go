package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub/saveshare"
	"xcsavebeta/pcsaves"
	"xcsavebeta/saveformat/gta"
)

type VodkaVersionTemplate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Slot    string `json:"slot"`
	Version int    `json:"version"`
	Size    int64  `json:"size"`
}
type vodkaVersionDraft struct {
	VodkaVersionTemplate
	archive, data []byte
}
type VodkaImportSelection struct {
	ExpectedVersion int    `json:"expectedVersion,omitempty"`
	SourceID        string `json:"sourceId"`
	File            string `json:"file"`
	TemplateID      string `json:"templateId"`
	Folder          string `json:"folder"`
	Provider        string `json:"provider"`
	Slot            string `json:"slot"`
}

const vodkaVersionLimit = 32 << 20

var vodkaVersionName = regexp.MustCompile(`(?i)^v([1-9][0-9]{0,5})\.zip$`)

func vodkaDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func vodkaChooseFile(name, title string) (string, error) {
	if name != "" {
		return name, nil
	}
	return application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: title, CanChooseFiles: true}).PromptForSingleSelection()
}
func readVodkaInput(name string, limit int64) ([]byte, error) {
	r, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	base := filepath.Base(name)
	info, err := r.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("请选择大小有效的普通存档文件")
	}
	f, err := r.Open(base)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != info.Size() || int64(len(data)) > limit {
		return nil, errors.New("读取期间存档文件已变化")
	}
	return data, nil
}

func vodkaSourceStory(title, name string, data []byte) error {
	if !gta.Supports(title, name) || len(data) > pcsaves.MaxSize {
		return errors.New("请选择支持的 GTA VI PS5 剧情存档")
	}
	if bytes.HasPrefix(data, []byte("JSAV")) {
		return gta.ValidateJSAV(data)
	}
	expected := path.Base(name)
	if expected == "memory.dat" {
		expected = "SARC0015"
	}
	if pcsaves.ASAVVersion(data) != 1 || pcsaves.ASAVSlot(data) != expected {
		return errors.New("请选择已解密的 PS5 ASAV v1 或 JSAV 剧情存档；原始镜像需先通过存档服务解密")
	}
	// The existing local codec authenticates the source before conversion.
	return nil
}

func (d *Desktop) InspectVodkaPS5Source(name string) (result SaveSource, operationErr error) {
	name, err := vodkaChooseFile(name, "选择已解密的 PS5 剧情存档 ZIP")
	if err != nil || name == "" {
		return SaveSource{}, err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("source", 3, "正在读取 PS5 存档 ZIP")
	defer p.finish(&operationErr)
	data, err := readVodkaInput(name, saveshare.ZipLimit)
	if err != nil {
		return SaveSource{}, err
	}
	p.stage(2, "正在识别 PS5 游戏和槽位")
	slot, err := saveshare.ReadLocalZip(data)
	if err != nil {
		return SaveSource{}, fmt.Errorf("请选择包含 sce_sys/param.sfo 的已解密 PS5 ZIP：%w", err)
	}
	stories := map[string][]byte{}
	p.stage(3, "正在校验 PS5 剧情文件")
	for name, data := range slot.Files {
		if !gta.Supports(slot.TitleID, name) {
			continue
		}
		if err = vodkaSourceStory(slot.TitleID, name, data); err != nil {
			return SaveSource{}, err
		}
		stories[name] = data
	}
	if len(stories) == 0 {
		return SaveSource{}, errors.New("这个包里没有支持的 GTA VI 剧情存档")
	}
	slot.Files = stories
	return d.shares.set(slot), nil
}

// Accept only the four files of one complete version. Never extract paths
// supplied by an archive or silently discard additional companion blobs.
func vodkaVersionFiles(data []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("VODKA 版本 ZIP 无效")
	}
	if len(z.File) > 12 {
		return nil, errors.New("VODKA 版本 ZIP 内容超限")
	}
	files := map[string][]byte{}
	prefix := ""
	var total int64
	for _, f := range z.File {
		if !fs.ValidPath(strings.TrimSuffix(f.Name, "/")) || strings.ContainsAny(f.Name, "\\:\x00") {
			return nil, errors.New("VODKA ZIP 包含不安全路径")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Base(f.Name)
		if name != "0" && name != "1" && name != "blobs" && name != "manifest" {
			return nil, errors.New("模板须为一个版本的 0、1、blobs、manifest，不能含其他文件")
		}
		parent := path.Dir(f.Name)
		if len(files) == 0 {
			prefix = parent
		}
		if parent != prefix || files[name] != nil || !f.Mode().IsRegular() || f.Flags&1 != 0 || f.UncompressedSize64 > vodkaVersionLimit {
			return nil, errors.New("VODKA ZIP 包含重复、不完整或无效的版本文件")
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, vodkaVersionLimit+1))
		r.Close()
		total += int64(len(b))
		if e != nil || uint64(len(b)) != f.UncompressedSize64 || total > vodkaVersionLimit {
			return nil, errors.New("VODKA ZIP 读取或 CRC 校验失败")
		}
		files[name] = b
	}
	if len(files) != 4 {
		return nil, errors.New("VODKA ZIP 缺少 0、1、blobs 或 manifest")
	}
	return files, nil
}

func (d *Desktop) InspectVodkaTemplate(name string) (result VodkaVersionTemplate, operationErr error) {
	name, err := vodkaChooseFile(name, "选择自己的 VODKA vN.zip 模板")
	if err != nil || name == "" {
		return VodkaVersionTemplate{}, err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("template", 3, "正在读取 VODKA 版本 ZIP")
	defer p.finish(&operationErr)
	match := vodkaVersionName.FindStringSubmatch(filepath.Base(name))
	if match == nil {
		return VodkaVersionTemplate{}, errors.New("模板请命名为 v数字.zip（例如 v32.zip），以便生成下一个版本")
	}
	version, _ := strconv.Atoi(match[1])
	data, err := readVodkaInput(name, vodkaVersionLimit)
	if err != nil {
		return VodkaVersionTemplate{}, err
	}
	p.stage(2, "正在检查版本配套文件")
	files, err := vodkaVersionFiles(data)
	if err != nil {
		return VodkaVersionTemplate{}, err
	}
	p.stage(3, "正在校验 Xbox 存档")
	container, slot, _, err := vodkaVersionParts(files)
	if err != nil {
		return VodkaVersionTemplate{}, err
	}
	info := VodkaVersionTemplate{ID: saveKey(), Name: filepath.Base(name), Slot: slot, Version: version, Size: int64(len(container))}
	d.pc.vodkaTemplate = &vodkaVersionDraft{VodkaVersionTemplate: info, archive: data, data: container}
	return info, nil
}

func (d *Desktop) PrepareVodkaImport(selection VodkaImportSelection) (result string, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("import", 5, "正在校验 PS5 来源")
	defer p.finish(&operationErr)
	return d.prepareVodkaImport(selection, p)
}

func (d *Desktop) prepareVodkaImport(selection VodkaImportSelection, p *vodkaProgressHandle) (string, error) {
	source, err := d.shares.get(selection.SourceID)
	if err != nil {
		return "", err
	}
	story, ok := source.Files[selection.File]
	if !ok {
		return "", errors.New("请选择这次 PS5 来源中的剧情槽位")
	}
	if err = validateVodkaImportStory(source, selection.File, story); err != nil {
		return "", err
	}
	var container, archive []byte
	origin := &VodkaOrigin{}
	p.stage(2, "正在读取 VODKA 目标槽位")
	if selection.TemplateID != "" {
		template := d.pc.vodkaTemplate
		if template == nil || template.ID != selection.TemplateID {
			return "", errors.New("VODKA 模板预览已失效，请重新选择")
		}
		container, archive = template.data, template.archive
		origin.Slot, origin.Version, origin.ArchiveDigest = template.Slot, template.Version, vodkaDigest(archive)
	} else {
		folder, _, e := pcsaveFolder(selection.Folder)
		if e != nil {
			return "", e
		}
		var read vodkaRead
		if err = vodkaCall(folder, "", map[string]any{"action": "read", "provider": selection.Provider, "slot": selection.Slot}, &read); err != nil {
			return "", err
		}
		if selection.ExpectedVersion > 0 && read.Version != selection.ExpectedVersion {
			return "", errors.New("目标版本已变化，请刷新后重新确认")
		}
		container = read.Data
		origin.Launcher, origin.Folder, origin.Provider, origin.Slot, origin.Version = pcLauncherForFolder(folder), folder, selection.Provider, selection.Slot, read.Version
	}
	if pcsaves.ASAVVersion(container) != 2 || pcsaves.ASAVSlot(container) != origin.Slot {
		return "", errors.New("VODKA 目标槽位信息不匹配")
	}
	p.stage(3, "正在转换 PS5 剧情存档")
	converted, err := gta.ImportPCV2(story, container, path.Base(selection.File), origin.Slot, time.Now().Unix())
	if err != nil {
		return "", err
	}
	p.stage(4, "正在回读校验转换结果")
	plain, err := gta.Decode(story, path.Base(selection.File))
	if err != nil {
		return "", err
	}
	back, err := gta.DecodePCV2(converted, origin.Slot)
	if err != nil || !bytes.Equal(back, plain) {
		return "", errors.New("转换结果与 PS5 剧情内容不一致")
	}
	if pcsaves.ASAVVersion(converted) != 2 || pcsaves.ASAVSlot(converted) != origin.Slot {
		return "", errors.New("转换后的 VODKA 槽位不匹配")
	}
	if err = gta.ValidateJSAV(plain); err != nil {
		return "", err
	}
	origin.Digest, origin.ImportDigest = vodkaDigest(container), vodkaDigest(converted)
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return "", err
	}
	label := "PS5"
	if source.Platform == "pc" {
		label = "PC"
	}
	r := PCSaveRecord{Kind: "module", Module: "gta6-story-editor", EditorTitle: "PPSA01547", SourceName: origin.Slot + ".asav",
		ImportedFrom: label + " · " + path.Base(selection.File), Vodka: origin, vodkaSource: container, vodkaSeed: converted, vodkaTemplate: archive,
		Slot: pcsaves.Slot{Name: origin.Slot, Number: origin.Slot, Size: int64(len(container)), Format: "ASAV", ASAVVersion: 2, Digest: origin.Digest}}
	p.stage(5, "正在保存独立导入副本")
	r, err = pcStoreRecord(root, r, nil, plain)
	return r.ID, err
}

func (d *Desktop) vodkaVersionExport(id string, progress ...*vodkaProgressHandle) ([]byte, int, error) {
	var p *vodkaProgressHandle
	if len(progress) > 0 {
		p = progress[0]
	}
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return nil, 0, err
	}
	r, location, err := pcLoadRecord(root, id)
	if err != nil {
		return nil, 0, err
	}
	if r.Vodka == nil || r.Vodka.ArchiveDigest == "" || r.Vodka.Version < 1 {
		return nil, 0, errors.New("该副本没有 VODKA 版本 ZIP 模板")
	}
	for _, tool := range d.ExternalModules() {
		if tool.Running && tool.WorkspaceID == id {
			return nil, 0, errors.New("请先保存修改并停止编辑器，再导出")
		}
	}
	dir := filepath.Dir(location)
	fsroot, err := os.OpenRoot(dir)
	if err != nil {
		return nil, 0, err
	}
	defer fsroot.Close()
	p.stage(2, "正在校验 VODKA 版本模板")
	archive, err := pcReadFile(fsroot, "vodka-version-template.zip")
	if err != nil || vodkaDigest(archive) != r.Vodka.ArchiveDigest {
		return nil, 0, errors.New("VODKA 版本模板副本已变化，请重新导入")
	}
	files, err := vodkaVersionFiles(archive)
	if err != nil {
		return nil, 0, err
	}
	p.stage(3, "正在生成并校验 Xbox 版本 ZIP")
	data, err := readPCEditorCopy(dir, r, nil)
	if err != nil {
		return nil, 0, err
	}
	out, err := vodkaReplaceVersion(files, data)
	if err != nil {
		return nil, 0, err
	}
	var packed bytes.Buffer
	if err = writeVodkaVersionZIP(&packed, out); err != nil {
		return nil, 0, err
	}
	if _, err = vodkaVersionFiles(packed.Bytes()); err != nil {
		return nil, 0, err
	}
	return packed.Bytes(), r.Vodka.Version + 1, nil
}

func (d *Desktop) ExportVodkaVersion(id string) (result bool, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("export-zip", 4, "正在读取导出副本")
	defer p.finish(&operationErr)
	data, version, err := d.vodkaVersionExport(id, p)
	if err != nil {
		return false, err
	}
	p.stage(4, "请选择 ZIP 保存位置")
	name, err := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: "另存 VODKA 新版本 ZIP", Filename: fmt.Sprintf("v%d.zip", version)}).PromptForSingleSelection()
	if err != nil || name == "" {
		if err == nil {
			p.cancel()
		}
		return false, err
	}
	p.stage(4, "正在保存 VODKA 版本 ZIP")
	if err = writeExclusive(name, data); err != nil {
		return false, err
	}
	return true, nil
}
