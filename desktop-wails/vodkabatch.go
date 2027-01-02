package main

import (
	"errors"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/saveformat/gta"
)

func validateVodkaImportStory(source saveshare.Slot, name string, data []byte) error {
	if source.Platform == "pc" {
		if source.TitleID != "GTA6" || !pcSourceName.MatchString(name) {
			return errors.New("PC 来源槽位无效")
		}
		return gta.ValidateJSAV(data)
	}
	return vodkaSourceStory(source.TitleID, name, data)
}

func vodkaImportSlot(name string) string {
	leaf := path.Base(name)
	if leaf == "memory.dat" {
		return "SARC0015"
	}
	return leaf
}

// All means all requested story slots, with a unique existing target for each.
// Missing/ambiguous slots reject the whole preparation rather than silently skip.
func vodkaBatchSelections(source saveshare.Slot, sourceID, folder, provider string, files []string, saves []VodkaSlot) ([]VodkaImportSelection, error) {
	if len(files) == 0 || len(files) > 64 {
		return nil, errors.New("请选择 1 至 64 个剧情槽位")
	}
	selections := make([]VodkaImportSelection, 0, len(files))
	seen := map[string]bool{}
	selectedProvider := provider
	for _, name := range files {
		data, ok := source.Files[name]
		if !ok {
			return nil, errors.New("来源预览已变化，请重新选择")
		}
		if err := validateVodkaImportStory(source, name, data); err != nil {
			return nil, err
		}
		slot := vodkaImportSlot(name)
		if seen[slot] {
			return nil, fmt.Errorf("%s 有多个来源，请分别导入或重新选择整包", slot)
		}
		seen[slot] = true
		var hits []VodkaSlot
		for _, candidate := range saves {
			if candidate.Supported && candidate.Slot == slot && (provider == "" || candidate.Provider == provider) {
				hits = append(hits, candidate)
			}
		}
		if len(hits) != 1 {
			return nil, fmt.Errorf("%s 未找到唯一目标槽位，请选择正确的玩家目录；本次没有替换", slot)
		}
		if selectedProvider != "" && selectedProvider != hits[0].Provider {
			return nil, errors.New("全部槽位必须来自同一个目标玩家目录")
		}
		selectedProvider = hits[0].Provider
		selections = append(selections, VodkaImportSelection{SourceID: sourceID, File: name, Folder: folder, Provider: hits[0].Provider, Slot: slot, ExpectedVersion: hits[0].Version})
	}
	return selections, nil
}

func (d *Desktop) PrepareVodkaImports(sourceID, folder, provider string, files []string) (result []string, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	p := d.vodkaProgress("import-batch", len(files)+2, "正在检查全部来源和目标槽位")
	defer p.finish(&operationErr)
	folder, _, err := pcsaveFolder(folder)
	if err != nil {
		return nil, err
	}
	source, err := d.shares.get(sourceID)
	if err != nil {
		return nil, err
	}
	var listing struct {
		Saves []VodkaSlot `json:"saves"`
	}
	if err = vodkaCall(folder, "", map[string]any{"action": "list"}, &listing); err != nil {
		return nil, err
	}
	selections, err := vodkaBatchSelections(source, sourceID, folder, provider, files, listing.Saves)
	if err != nil {
		return nil, err
	}
	for i, selection := range selections {
		p.stage(i+2, fmt.Sprintf("正在生成导入副本：%s", selection.Slot))
		id, e := d.prepareVodkaImport(selection, nil)
		if e != nil {
			return result, e
		}
		result = append(result, id)
	}
	p.stage(len(files)+2, "全部导入副本已生成，尚未替换游戏存档")
	return result, nil
}

type VodkaBatchEntry struct {
	Record string `json:"record"`
	Slot   string `json:"slot"`
	VodkaWriteResult
	Unchanged bool `json:"unchanged,omitempty"`
}
type VodkaBatchResult struct {
	Total        int               `json:"total"`
	Completed    []VodkaBatchEntry `json:"completed"`
	Failed       string            `json:"failed,omitempty"`
	Pending      []string          `json:"pending"`
	PendingSlots []string          `json:"pendingSlots,omitempty"`
}

func validateVodkaRecordIDs(ids []string) error {
	if len(ids) == 0 || len(ids) > 64 {
		return errors.New("请选择 1 至 64 个编辑副本")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !pcRecordID.MatchString(id) || seen[id] {
			return errors.New("编辑副本重复或无效")
		}
		seen[id] = true
	}
	return nil
}

func (d *Desktop) PreviewVodkaSaves(ids []string) (result []VodkaWritePreview, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	if err := validateVodkaRecordIDs(ids); err != nil {
		return nil, err
	}
	p := d.vodkaProgress("preview-batch", len(ids)+1, "正在检查全部编辑副本")
	defer p.finish(&operationErr)
	seen := map[string]bool{}
	for i, id := range ids {
		p.stage(i+1, "正在核对目标版本和修改内容")
		r, data, err := d.vodkaEdited(id, nil, 1)
		if err != nil {
			return nil, err
		}
		key := strings.Join([]string{r.Vodka.Folder, r.Vodka.Provider, r.Vodka.Slot}, "\x00")
		if seen[key] {
			return nil, errors.New("同一目标槽位不能同时替换两次")
		}
		seen[key] = true
		result = append(result, VodkaWritePreview{VodkaOrigin: *r.Vodka, Record: id, Size: len(data), Changed: vodkaDigest(data) != r.Vodka.Digest})
	}
	p.stage(len(ids)+1, "全部写回预览已生成")
	return result, nil
}

// Preflight every record before the first write. Each write retains upstream
// backup, exclusive version creation and readback. A later failure is returned
// with exact completed/pending slots, never as an all-or-nothing success.
func (d *Desktop) WriteVodkaSaves(ids []string) (result VodkaBatchResult, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	result = VodkaBatchResult{Total: len(ids), Completed: []VodkaBatchEntry{}, Pending: slices.Clone(ids)}
	if err := validateVodkaRecordIDs(ids); err != nil {
		return result, err
	}
	p := d.vodkaProgress("write-batch", 2*len(ids)+2, "正在确认游戏已关闭")
	defer func() {
		if result.Failed != "" {
			progressErr := errors.New(result.Failed)
			p.finish(&progressErr)
		} else {
			p.finish(&operationErr)
		}
	}()
	if err := pcsaveGameClosed(""); err != nil {
		return result, err
	}
	type prepared struct {
		record PCSaveRecord
		data   []byte
	}
	items := make([]prepared, 0, len(ids))
	seen := map[string]bool{}
	totalSize := 0
	for i, id := range ids {
		p.stage(i+2, "正在校验全部目标版本和修改内容")
		r, data, err := d.vodkaEdited(id, nil, 1)
		if err != nil {
			return result, err
		}
		key := strings.Join([]string{r.Vodka.Folder, r.Vodka.Provider, r.Vodka.Slot}, "\x00")
		if seen[key] {
			return result, errors.New("同一目标槽位不能同时替换两次")
		}
		seen[key] = true
		totalSize += len(data)
		if totalSize > saveshare.Limit {
			return result, errors.New("批量存档合计最多 64 MB，请分批替换")
		}
		items = append(items, prepared{r, data})
		result.PendingSlots = append(result.PendingSlots, r.Vodka.Slot)
	}
	for i, item := range items {
		p.stage(len(ids)+i+2, fmt.Sprintf("正在备份、替换并校验：%s", item.record.Vodka.Slot))
		entry := VodkaBatchEntry{Record: ids[i], Slot: item.record.Vodka.Slot}
		if vodkaDigest(item.data) == item.record.Vodka.Digest {
			entry.Unchanged = true
			entry.Version = item.record.Vodka.Version
		} else {
			written, err := d.writeVodkaPrepared(item.record, item.data, nil)
			if err != nil {
				result.Failed = err.Error()
				return result, nil
			}
			entry.VodkaWriteResult = written
		}
		result.Completed = append(result.Completed, entry)
		result.Pending = slices.Clone(ids[i+1:])
		result.PendingSlots = result.PendingSlots[1:]
	}
	p.stage(2*len(ids)+2, "全部目标槽位已处理并校验")
	return result, nil
}

func (d *Desktop) ExportVodkaCollection(ids []string) (result bool, operationErr error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	if err := validateVodkaRecordIDs(ids); err != nil {
		return false, err
	}
	p := d.vodkaProgress("export-collection", len(ids)+2, "正在读取全部编辑副本")
	defer p.finish(&operationErr)
	root, err := d.pcStandaloneRoot()
	if err != nil {
		return false, err
	}
	collection := saveshare.Slot{Platform: "pc", Title: "Grand Theft Auto VI", TitleID: "GTA6", Files: map[string][]byte{}}
	totalSize := 0
	for i, id := range ids {
		p.stage(i+1, "正在校验并打包剧情槽位")
		r, location, err := pcLoadRecord(root, id)
		if err != nil {
			return false, err
		}
		for _, tool := range d.ExternalModules() {
			if tool.Running && tool.WorkspaceID == id {
				return false, errors.New("请先保存修改并停止编辑器，再导出")
			}
		}
		data, err := readPCEditorCopy(filepath.Dir(location), r, nil)
		if err != nil {
			return false, err
		}
		slot, err := pcSourceASAV(data)
		if err != nil {
			return false, err
		}
		for name, payload := range slot.Files {
			totalSize += len(payload)
			if totalSize > saveshare.Limit {
				return false, errors.New("整份 PC 存档最多 64 MB，请分批导出")
			}
			if collection.Files[name] != nil {
				return false, fmt.Errorf("%s 有多个副本，请分别导出", name)
			}
			collection.Files[name] = payload
		}
	}
	p.stage(len(ids)+1, "正在生成 PC 存档分享包")
	packed, err := collection.Pack()
	if err != nil {
		return false, err
	}
	if _, err = saveshare.ReadZip(packed); err != nil {
		return false, err
	}
	p.stage(len(ids)+2, "请选择整份 PC 存档 ZIP 的保存位置")
	name, err := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: "导出整份 PC 存档", Filename: "GTA6-pc-saves.zip"}).PromptForSingleSelection()
	if err != nil || name == "" {
		if err == nil {
			p.cancel()
		}
		return false, err
	}
	if !strings.EqualFold(filepath.Ext(name), ".zip") {
		name += ".zip"
	}
	if err = writeExclusive(name, packed); err != nil {
		return false, err
	}
	return true, nil
}
