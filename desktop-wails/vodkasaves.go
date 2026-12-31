package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsavebeta/pcsaves"
)

type VodkaOrigin struct {
	Folder        string `json:"folder"`
	Provider      string `json:"provider"`
	Slot          string `json:"slot"`
	Version       int    `json:"version"`
	Digest        string `json:"digest"`
	ImportDigest  string `json:"importDigest,omitempty"`
	ArchiveDigest string `json:"archiveDigest,omitempty"`
}
type VodkaSlot struct {
	Slot      string  `json:"slot"`
	Provider  string  `json:"provider"`
	Version   int     `json:"version"`
	Title     string  `json:"title"`
	Time      float64 `json:"time"`
	Size      int64   `json:"size"`
	Supported bool    `json:"supported"`
	Why       string  `json:"why"`
}
type VodkaLibrary struct {
	AutoDetected bool           `json:"autoDetected,omitempty"`
	Cancelled    bool           `json:"cancelled,omitempty"`
	KeysReady    bool           `json:"keysReady"` // Legacy field; native conversion does not use key files.
	Folder       string         `json:"folder"`
	Saves        []VodkaSlot    `json:"saves"`
	Records      []PCSaveRecord `json:"records"`
	Warnings     []string       `json:"warnings"`
	Running      bool           `json:"running"`
	Writable     bool           `json:"writable"`
	WriteReason  string         `json:"writeReason"`
}
type VodkaWritePreview struct {
	VodkaOrigin
	Record  string `json:"record"`
	Size    int    `json:"size"`
	Changed bool   `json:"changed"`
}
type vodkaRead struct {
	Data    []byte `json:"data"`
	Digest  string `json:"digest"`
	Version int    `json:"version"`
}
type VodkaWriteResult struct {
	Version  int    `json:"version"`
	Backup   string `json:"backup"`
	Verified bool   `json:"verified"`
	Digest   string `json:"digest"`
}

func vodkaConfigPath() string { return filepath.Join(accountDataDir(), "pc", "vodka.json") }
func vodkaSelected() string {
	var cfg struct {
		Folder string `json:"folder"`
	}
	b, _ := os.ReadFile(vodkaConfigPath())
	_ = json.Unmarshal(b, &cfg)
	return cfg.Folder
}

// Normalize only the selected folder and a bounded set of its parents, as
// upstream data_root does. Never scan drives or grant the module a home folder.
func vodkaFolder(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("请选择 VODKA 的 data 存档目录")
	}
	path = filepath.Clean(path)
	for i := 0; i < 8; i++ {
		for _, candidate := range []string{path, filepath.Join(path, "data")} {
			marker := filepath.Join(candidate, "7952987A", "saves")
			info, err := os.Lstat(marker)
			if err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				resolved, err := filepath.EvalSymlinks(candidate)
				if err != nil {
					return "", err
				}
				if err = noModuleLinks(filepath.Join(resolved, "7952987A", "saves")); err != nil {
					return "", err
				}
				return resolved, nil
			}
		}
		next := filepath.Dir(path)
		if next == path {
			break
		}
		path = next
	}
	return "", errors.New("所选目录不含 VODKA 的 7952987A/saves；请先在游戏中保存一次")
}
func vodkaCandidates() []string {
	var found []string
	roaming, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	if roaming != "" {
		found = append(found, filepath.Join(roaming, "app.skuza.vodka", "data"))
	}
	for _, key := range []string{"LARP_DATA_DIR", "LARP_LINUX_DATA"} {
		if p := os.Getenv(key); p != "" {
			found = append(found, p)
		}
	}
	if roaming != "" {
		var cfg struct {
			Paths struct {
				DataDir string `json:"dataDir"`
				GameDir string `json:"gameDir"`
			} `json:"paths"`
		}
		b, _ := os.ReadFile(filepath.Join(roaming, "app.skuza.vodka", "launcher-config.json"))
		if json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &cfg) == nil {
			found = append(found, cfg.Paths.DataDir)
			if cfg.Paths.GameDir != "" {
				found = append(found, filepath.Join(cfg.Paths.GameDir, "data"))
			}
		}
	}
	if local != "" {
		found = append(found, filepath.Join(local, "larp", "data"))
	}
	if runtime.GOOS == "linux" {
		home, _ := os.UserHomeDir()
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		found = append(found, filepath.Join(base, "vodka", "data"))
	}
	return found
}

func vodkaDetectedFolder(selected string) (string, bool) {
	if selected != "" {
		if folder, err := vodkaFolder(selected); err == nil {
			return folder, false
		}
	}
	for _, candidate := range vodkaCandidates() {
		if folder, err := vodkaFolder(candidate); err == nil {
			return folder, true
		}
	}
	return "", false
}
func vodkaGameClosed() error {
	switch runtime.GOOS {
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH")
		cmd.SysProcAttr = externalModuleSysProcAttr()
		b, err := cmd.Output()
		if err != nil {
			return errors.New("无法确认 VODKA 已关闭，本次不会写回")
		}
		for _, line := range strings.Split(strings.ToLower(string(b)), "\n") {
			if strings.HasPrefix(line, `"vodka.exe",`) || strings.HasPrefix(line, `"larp.exe",`) {
				return errors.New("请先关闭 VODKA / larp，再写回存档")
			}
		}
		return nil
	case "linux":
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return errors.New("无法确认 VODKA 已关闭，本次不会写回")
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			b, e := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
			if e != nil {
				continue
			}
			n := strings.ToLower(strings.TrimSpace(string(b)))
			if n == "vodka.exe" || n == "larp.exe" || n == "vodka" || n == "larp" {
				return errors.New("请先关闭 VODKA / larp，再写回存档")
			}
		}
		return nil
	}
	return errors.New("本设备可编辑副本并另存 ASAV；直接写回 VODKA 仅支持 Windows 和 Linux")
}

func (d *Desktop) VodkaSaveLibrary() (result VodkaLibrary, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("scan", 3, "正在检查 VODKA 存档目录")
	defer p.finish(&operationErr)
	out := VodkaLibrary{Saves: []VodkaSlot{}, Records: []PCSaveRecord{}, Warnings: []string{}}
	out.Folder, out.AutoDetected = vodkaDetectedFolder(vodkaSelected())
	if out.Folder != "" {
		folder, e := vodkaFolder(out.Folder)
		if e != nil {
			out.Warnings = append(out.Warnings, e.Error())
		} else {
			out.Folder = folder
			var listing struct {
				Saves   []VodkaSlot       `json:"saves"`
				Legacy  []json.RawMessage `json:"legacy"`
				Damaged []json.RawMessage `json:"damaged"`
			}
			p.stage(2, "正在读取 VODKA 存档列表")
			if e = vodkaCall(folder, "", map[string]any{"action": "list"}, &listing); e != nil {
				return out, e
			}
			out.Saves = listing.Saves
			if len(listing.Legacy) > 0 {
				out.Warnings = append(out.Warnings, "检测到旧版 VODKA 存档布局，请启动游戏保存一次后重试。")
			}
			if len(listing.Damaged) > 0 {
				out.Warnings = append(out.Warnings, "部分 VODKA 存档不完整，已跳过；请保留备份，不要反复覆盖。")
			}
		}
	}
	if err := vodkaGameClosed(); err == nil {
		out.Writable = true
	} else {
		out.WriteReason = err.Error()
		out.Running = runtime.GOOS == "windows" || runtime.GOOS == "linux"
	}
	p.stage(3, "正在读取独立编辑副本")
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return out, err
	}
	out.Records, err = pcListRecords(root, &out.Warnings)
	return out, err
}
func (d *Desktop) SelectVodkaFolder(path string) (VodkaLibrary, error) {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = pcChoose("选择 VODKA 的 data 存档目录")
		if err != nil {
			return VodkaLibrary{}, err
		}
		if path == "" {
			return VodkaLibrary{Cancelled: true}, nil
		}
	}
	folder, err := vodkaFolder(strings.Trim(strings.TrimSpace(path), `"`))
	if err != nil {
		return VodkaLibrary{}, err
	}
	d.pc.Lock()
	b, _ := json.Marshal(map[string]string{"folder": folder})
	err = os.MkdirAll(filepath.Dir(vodkaConfigPath()), 0700)
	if err == nil {
		err = os.WriteFile(vodkaConfigPath(), b, 0600)
	}
	d.pc.Unlock()
	if err != nil {
		return VodkaLibrary{}, err
	}
	return d.VodkaSaveLibrary()
}
func (d *Desktop) PrepareVodkaSave(folder, provider, slot, module string) (result string, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("prepare", 4, "正在检查编辑器和存档目录")
	defer p.finish(&operationErr)
	tool, err := d.pcTool(module)
	if err != nil {
		return "", err
	}
	if tool.ID != "gta6-story-editor" || tool.UI != "web" || tool.PCEditorTitle == "" {
		return "", errors.New("请安装 Save Garage 内置浏览器模块 1.0.13 或更新版本")
	}
	folder, err = vodkaFolder(folder)
	if err != nil {
		return "", err
	}
	var read vodkaRead
	p.stage(2, "正在读取 VODKA 存档槽位")
	if err = vodkaCall(folder, "", map[string]any{"action": "read", "provider": provider, "slot": slot}, &read); err != nil {
		return "", err
	}
	if pcsaves.ASAVVersion(read.Data) != 2 || pcsaves.ASAVSlot(read.Data) != slot {
		return "", errors.New("VODKA 返回了不匹配的 ASAV 槽位")
	}
	return d.storeVodkaCopy(tool, &VodkaOrigin{Folder: folder, Provider: provider, Slot: slot, Version: read.Version, Digest: read.Digest}, read.Data, p)
}
func (d *Desktop) storeVodkaCopy(tool ExternalModuleInfo, origin *VodkaOrigin, container []byte, progress ...*vodkaProgressHandle) (string, error) {
	var p *vodkaProgressHandle
	if len(progress) > 0 {
		p = progress[0]
	}
	p.stage(3, "正在校验 Xbox 存档")
	plain, err := vodkaContainer("decode", container, nil)
	if err != nil {
		return "", err
	}
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return "", err
	}
	slot := origin.Slot
	r := PCSaveRecord{Kind: "module", Module: tool.ID, EditorTitle: tool.PCEditorTitle, SourceName: slot + ".asav",
		Vodka: origin, vodkaSource: container,
		Slot: pcsaves.Slot{Name: slot, Number: slot, Size: int64(len(container)), Format: "ASAV", ASAVVersion: pcsaves.ASAVVersion(container), Digest: origin.Digest}}
	p.stage(4, "正在生成独立编辑副本")
	r, err = pcStoreRecord(root, r, nil, plain)
	return r.ID, err
}
func (d *Desktop) ChooseVodkaASAV(module string) (result string, operationErr error) {
	path, err := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: "打开 ASAV 副本", CanChooseFiles: true}).PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("prepare", 4, "正在读取 ASAV 文件")
	defer p.finish(&operationErr)
	tool, err := d.pcTool(module)
	if err != nil {
		return "", err
	}
	if tool.ID != "gta6-story-editor" || tool.UI != "web" || tool.PCEditorTitle == "" {
		return "", errors.New("请安装 Save Garage 内置浏览器模块")
	}
	r, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer r.Close()
	data, err := pcReadFile(r, filepath.Base(path))
	if err != nil {
		return "", err
	}
	slot := pcsaves.ASAVSlot(data)
	p.stage(2, "正在检查 Xbox 存档槽位")
	if slot == "" || pcsaves.ASAVVersion(data) != 2 {
		return "", errors.New("请选择 VODKA 的 Xbox ASAV v2 存档文件")
	}
	return d.storeVodkaCopy(tool, &VodkaOrigin{Slot: slot, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}, data, p)
}
func (d *Desktop) SelectVodkaKeys(path string) (bool, error) {
	if path == "" {
		var err error
		path, err = application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: "导入你自己的 VODKA / Xbox 密钥文件", CanChooseFiles: true}).PromptForSingleSelection()
		if err != nil || path == "" {
			return false, err
		}
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return false, err
	}
	defer root.Close()
	data, err := pcReadFile(root, filepath.Base(path))
	if err != nil {
		return false, err
	}
	if len(data) > 1<<20 {
		return false, errors.New("密钥文件过大")
	}
	var verified struct {
		Valid bool `json:"valid"`
	}
	if err = vodkaCall("", "", map[string]any{"action": "keys", "keys": data}, &verified); err != nil {
		return false, errors.New("密钥文件格式无效，请选择你自己的 VODKA / Xbox 密钥 JSON 或 gta6_save_tool.py")
	}
	if !verified.Valid {
		return false, errors.New("密钥文件校验未通过")
	}
	if err = os.MkdirAll(filepath.Dir(vodkaKeysPath()), 0700); err != nil {
		return false, err
	}
	// The imported file stays in private local app storage and is never sent
	// to a service, module web page, log, or public repository.
	tmp, err := os.CreateTemp(filepath.Dir(vodkaKeysPath()), ".vodka-keys-")
	if err != nil {
		return false, err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err == nil {
		_, err = tmp.Write(data)
	}
	closeErr := tmp.Close()
	if err != nil {
		return false, err
	}
	if closeErr != nil {
		return false, closeErr
	}
	if err = os.Rename(name, vodkaKeysPath()); err != nil {
		return false, err
	}
	return true, nil
}
func (d *Desktop) vodkaEdited(id string, p *vodkaProgressHandle, first int) (PCSaveRecord, []byte, error) {
	p.stage(first, "正在读取独立编辑副本")
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return PCSaveRecord{}, nil, err
	}
	r, path, err := pcLoadRecord(root, id)
	if err != nil {
		return r, nil, err
	}
	if r.Vodka == nil {
		return r, nil, errors.New("该副本没有 VODKA 来源，请使用另存 ASAV")
	}
	for _, tool := range d.ExternalModules() {
		if tool.Running && tool.WorkspaceID == id {
			return r, nil, errors.New("请先保存修改并停止编辑器，再预览写回")
		}
	}
	folder, err := vodkaFolder(r.Vodka.Folder)
	if err != nil {
		return r, nil, err
	}
	if folder != r.Vodka.Folder {
		return r, nil, errors.New("VODKA 来源目录已变化，请重新打开")
	}
	var current vodkaRead
	p.stage(first+1, "正在核对 VODKA 当前版本")
	if err = vodkaCall(folder, "", map[string]any{"action": "read", "provider": r.Vodka.Provider, "slot": r.Vodka.Slot}, &current); err != nil {
		return r, nil, err
	}
	if current.Digest != r.Vodka.Digest || current.Version != r.Vodka.Version {
		return r, nil, errors.New("VODKA 原存档已变化，请重新打开副本；本次没有写入")
	}
	p.stage(first+2, "正在校验修改并准备写回")
	data, err := readPCEditorCopy(filepath.Dir(path), r, nil)
	return r, data, err
}
func (d *Desktop) PreviewVodkaSave(id string) (result VodkaWritePreview, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("preview", 4, "正在读取独立编辑副本")
	defer p.finish(&operationErr)
	r, data, err := d.vodkaEdited(id, p, 1)
	if err != nil {
		return VodkaWritePreview{}, err
	}
	p.stage(4, "正在生成写回预览")
	return VodkaWritePreview{VodkaOrigin: *r.Vodka, Record: id, Size: len(data), Changed: fmt.Sprintf("%x", sha256.Sum256(data)) != r.Vodka.Digest}, nil
}
func (d *Desktop) WriteVodkaSave(id string) (result VodkaWriteResult, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("write", 6, "正在确认游戏已关闭")
	defer p.finish(&operationErr)
	var out VodkaWriteResult
	if err := vodkaGameClosed(); err != nil {
		return out, err
	}
	r, data, err := d.vodkaEdited(id, p, 2)
	if err != nil {
		return out, err
	}
	return d.writeVodkaPrepared(r, data, p)
}

func (d *Desktop) writeVodkaPrepared(r PCSaveRecord, data []byte, p *vodkaProgressHandle) (VodkaWriteResult, error) {
	var out VodkaWriteResult
	// A second process check follows the potentially slow edit/verification.
	if err := vodkaGameClosed(); err != nil {
		return out, err
	}
	backupRoot, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return out, err
	}
	backups := filepath.Join(backupRoot, "pc", "VODKA", fmt.Sprintf("%x", sha256.Sum256([]byte(r.Vodka.Folder+r.Vodka.Provider)))[:24])
	request := map[string]any{"action": "write", "provider": r.Vodka.Provider, "slot": r.Vodka.Slot, "digest": r.Vodka.Digest, "version": r.Vodka.Version, "data": data}
	p.stage(5, "正在备份、写入并回读校验新版本")
	if err = vodkaCall(r.Vodka.Folder, backups, request, &out); err != nil {
		return out, err
	}
	if !out.Verified {
		return out, errors.New("VODKA 写回校验未通过，请检查备份与存档状态")
	}
	p.stage(6, "正在确认写入结果")
	out.Backup = strings.Replace(out.Backup, "/backup", backups, 1)
	// The original record remains bound to its original version. Reopening the
	// new version creates a fresh edit copy, so double-clicks cannot write twice.
	return out, nil
}
func (d *Desktop) OpenVodkaBackups() error {
	root, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "pc")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return openFolderPath(dir)
}
