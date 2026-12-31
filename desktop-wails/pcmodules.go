package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"xcsavebeta/pcsaves"
)

func supportsPCModule(platforms, titles []string, mode string) bool {
	if !slices.Contains(platforms, "pc") || mode == "none" {
		return false
	}
	if len(titles) == 0 {
		return mode == "optional" || mode == "required"
	}
	return slices.ContainsFunc(titles, func(id string) bool {
		return strings.EqualFold(id, "GTA6") || strings.EqualFold(id, "GTAVI")
	})
}

func (d *Desktop) pcTool(module string) (ExternalModuleInfo, error) {
	for _, t := range d.ExternalModules() {
		if t.ID != module || !t.Compatible || (t.PCEditorTitle == "" && !supportsPCModule(t.Platforms, t.TitleIDs, t.WorkspaceMode)) {
			continue
		}
		if t.Running {
			return t, errors.New("请先保存修改并停止正在运行的模块")
		}
		return t, nil
	}
	return ExternalModuleInfo{}, errors.New("未找到可用的 GTA6 PC 模块")
}

// PreparePCModule creates an isolated copy. LaunchExternalModule validates the
// manifest again and only accepts a copy associated with the same module.
func (d *Desktop) PreparePCModule(profile, slot, module string) (string, error) {
	if !pcsaves.IsSlot(slot) {
		return "", errors.New("无效的槽位")
	}
	tool, err := d.pcTool(module)
	if err != nil {
		return "", err
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	p, root, err := d.pcLocation(profile)
	if err != nil {
		return "", err
	}
	s, err := pcsaves.Read(filepath.Join(p.Path, slot))
	if err != nil {
		return "", err
	}
	if tool.PCEditorTitle != "" && s.Format != "ASAV" {
		return "", errors.New("ASAV 文件头与槽号不匹配，无法用此编辑器打开")
	}
	r := PCSaveRecord{Kind: "module", Module: module, Slot: s.Slot, EditorTitle: tool.PCEditorTitle}
	record, err := pcStoreRecord(root, r, &s, s.Story())
	if err != nil {
		return "", err
	}
	return record.ID, nil
}

func (d *Desktop) moduleWorkspace(id string) (RawWorkspaceManifest, error) {
	if pcRecordID.MatchString(id) {
		return d.pcWorkspace(id, "")
	}
	return d.ps5transfer.rawWorkspaceByID(id)
}

func (d *Desktop) pcWorkspace(id, module string) (RawWorkspaceManifest, error) {
	var m RawWorkspaceManifest
	match := pcRecordID.FindStringSubmatch(id)
	if match == nil {
		return m, errors.New("无效的 PC 工作区")
	}
	root, err := d.pcRecordRoot(match[1])
	if err != nil {
		return m, err
	}
	r, path, err := pcLoadRecord(root, id)
	if err != nil {
		return m, err
	}
	if r.Kind != "module" || r.Module == "" || (module != "" && r.Module != module) {
		return m, errors.New("该副本不属于此模块")
	}
	if r.EditorTitle != "" {
		if _, err = readPCEditorCopy(filepath.Dir(path), r, nil); err != nil {
			return m, err
		}
		return pcEditorManifest(root, r), nil
	}
	if _, err = pcsaves.Read(path); err != nil {
		return m, err
	}
	m = RawWorkspaceManifest{Schema: 1, ID: id, Host: "pc", HostName: "PC", LocalOnly: true,
		WorkspaceDir: filepath.Dir(path), CreatedAt: r.Created, Images: []RawWorkspaceImage{},
		Titles: []RawWorkspaceTitle{{TitleID: "GTA6", Name: "GTA VI", ModuleID: r.Module, SaveCount: 1}}}
	return m, nil
}
