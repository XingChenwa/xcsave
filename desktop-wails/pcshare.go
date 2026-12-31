package main

import (
	"errors"
	"path"
	"time"

	"xcsavebeta/pcsaves"
	"xcsavebeta/saveformat/gta"
)

// PCShareSelection references a validated share draft and a single existing
// slot. Neither archive entries nor UI-supplied paths are used for writes.
type PCShareSelection struct {
	SourceID string `json:"sourceId"`
	File     string `json:"file"`
	Profile  string `json:"profile"`
	Target   string `json:"target"`
	Digest   string `json:"digest"`
}

func (d *Desktop) pcShareStory(selection PCShareSelection, before pcsaves.Snapshot) (pcsaves.Snapshot, string, error) {
	var empty pcsaves.Snapshot
	if selection.Target != before.Name || selection.Digest == "" || selection.Digest != before.Digest {
		return empty, "", errors.New("目标进度已变化，请重新确认")
	}
	if before.Format != "ASAV" {
		return empty, "", errors.New("请选择已有的 PC ASAV 槽位")
	}
	source, err := d.shares.get(selection.SourceID)
	if err != nil {
		return empty, "", err
	}
	name := selection.File
	story, ok := source.Files[name]
	if !ok || !gta.Supports(source.TitleID, name) || replacementEncoding(story) != "JSAV" {
		return empty, "", errors.New("这份分享没有可用于 PC 的 GTA VI 剧情存档")
	}
	// The local target supplies the original container version, slot name,
	// allocation and companion files. Never copy PS5 metadata or other files.
	var encoded []byte
	switch before.ASAVVersion {
	case 1:
		encoded, err = gta.Convert(story, before.Story(), path.Base(name), before.Number)
	case 2:
		encoded, err = gta.EncodePCV2(story, before.Story(), before.Number)
	default:
		return empty, "", errors.New("请选择已有的 PC ASAV 槽位")
	}
	if err != nil {
		return empty, "", err
	}
	next, err := before.WithStory(encoded)
	return next, "PS5 · " + source.TitleID + " · " + name, err
}

func (d *Desktop) pcSharePlan(selection PCShareSelection) (pcPending, pcsaves.Snapshot, pcsaves.Snapshot, error) {
	var plan pcPending
	var before, next pcsaves.Snapshot
	if !pcsaves.IsSlot(selection.Target) || selection.Profile == pcStandaloneID {
		return plan, before, next, errors.New("请选择已有的 PC ASAV 槽位")
	}
	p, root, err := d.pcLocation(selection.Profile)
	if err != nil {
		return plan, before, next, err
	}
	before, err = pcsaves.Target(p.Path, selection.Target[:8])
	if err != nil {
		return plan, before, next, err
	}
	next, label, err := d.pcShareStory(selection, before)
	if err != nil {
		return plan, before, next, err
	}
	plan = pcPending{
		PCSavePreview: PCSavePreview{Source: label, Destination: p.Path, Incoming: next.Slot, Previous: before.Slot},
		profile:       p, root: root, share: &selection,
	}
	return plan, before, next, nil
}

// PreviewPCShare only renders a replacement in memory. ApplyPCSave will
// revalidate both inputs and back up the current slot before installation.
func (d *Desktop) PreviewPCShare(selection PCShareSelection) (PCSavePreview, error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	d.pc.pending = pcPending{}
	plan, before, next, err := d.pcSharePlan(selection)
	if err != nil {
		return PCSavePreview{}, err
	}
	if next.Digest == before.Digest {
		return PCSavePreview{}, errors.New("该槽位内容相同，无需替换")
	}
	plan.Token = pcID()
	plan.expires = time.Now().Add(5 * time.Minute)
	d.pc.pending = plan
	return plan.PCSavePreview, nil
}

// PreparePCShareModule retains the unmodified target as the local template.
// The editor only receives a copy seeded with the selected story.
func (d *Desktop) PreparePCShareModule(selection PCShareSelection, module string) (string, error) {
	tool, err := d.pcTool(module)
	if err != nil {
		return "", err
	}
	if tool.PCEditorTitle == "" {
		return "", errors.New("请选择支持独立 ASAV 文件的 GTA6 编辑器")
	}
	d.pc.Lock()
	defer d.pc.Unlock()
	plan, before, next, err := d.pcSharePlan(selection)
	if err != nil {
		return "", err
	}
	r := PCSaveRecord{Kind: "module", Module: module, EditorTitle: tool.PCEditorTitle, Slot: before.Slot}
	record, err := pcStoreRecord(plan.root, r, &before, next.Story())
	return record.ID, err
}
