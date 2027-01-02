package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"xcsavebeta/pcsaves"
)

// PCSaveSyncSlot describes one story slot for the pre-sync review. Conflict is
// true when the target already has a newer (or equally new but different)
// version; such rows are never selected by default.
type PCSaveSyncSlot struct {
	Slot        string  `json:"slot"`
	Title       string  `json:"title"`
	SourceTime  float64 `json:"sourceTime"`
	TargetTime  float64 `json:"targetTime"`
	SourceSize  int     `json:"sourceSize"`
	TargetSize  int     `json:"targetSize"`
	TargetState string  `json:"targetState"` // absent, older, newer, same
	Conflict    bool    `json:"conflict"`
	Selected    bool    `json:"selected"`
}

type PCSaveSyncPreview struct {
	Source        string           `json:"source"`
	Target        string           `json:"target"`
	SourceName    string           `json:"sourceName"`
	TargetName    string           `json:"targetName"`
	SourceFolder  string           `json:"sourceFolder"`
	TargetFolder  string           `json:"targetFolder"`
	Slots         []PCSaveSyncSlot `json:"slots"`
	BackupDir     string           `json:"backupDir"`
	Warnings      []string         `json:"warnings"`
	Running       bool             `json:"running"`
	RunningReason string           `json:"runningReason,omitempty"`
}

type PCSaveSyncEntry struct {
	Slot       string  `json:"slot"`
	Version    int     `json:"version"`
	TargetTime float64 `json:"targetTime"`
}

type PCSaveSyncResult struct {
	Source        string            `json:"source"`
	Target        string            `json:"target"`
	TargetFolder  string            `json:"targetFolder"`
	BackupDir     string            `json:"backupDir"`
	Completed     []PCSaveSyncEntry `json:"completed"`
	Pending       []string          `json:"pending"`
	Failed        string            `json:"failed,omitempty"`
	Verified      bool              `json:"verified"`
	StorageCopied bool              `json:"storageCopied,omitempty"`
}

type pcSlotSnapshot struct {
	Slot     string
	Provider string
	Config   string
	Version  int
	Body     []byte
	Head     []byte
	Time     float64
	Title    string
}

const (
	pcXGameDefaultAccount = "0009000000000001"
	pcCNFDefaultAccount   = "000900002C4E0001"
	pcLegacyConfig        = "00000000-0000-0000-0000-00007952987a"
)

func pcSnapshotDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func pcValidDirName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && filepath.Base(name) == name
}

func pcSnapshotFromBody(provider, config, slot string, version int, body, head []byte) (pcSlotSnapshot, error) {
	if !pcStorySlotPattern.MatchString(slot) || !pcValidDirName(provider) || !pcValidDirName(config) {
		return pcSlotSnapshot{}, errors.New("剧情槽位或账号目录无效")
	}
	if len(head) != 296 || binary.LittleEndian.Uint32(head) != 6 || int(binary.LittleEndian.Uint32(head[4:])) != len(body) {
		return pcSlotSnapshot{}, errors.New("Xbox 存档头部与数据长度不匹配")
	}
	if pcsaves.ASAVVersion(body) != 2 || pcsaves.ASAVSlot(body) != slot {
		return pcSlotSnapshot{}, errors.New("不是匹配的 ASAV 剧情版本")
	}
	saved, title := pcStoryTitle(body, slot)
	return pcSlotSnapshot{Slot: slot, Provider: provider, Config: config, Version: version, Body: body, Head: head, Time: saved, Title: title}, nil
}

func pcReadXGameSlot(container, provider, config, slot string) (pcSlotSnapshot, error) {
	version, err := cnfLatestVersion(container)
	if err != nil {
		return pcSlotSnapshot{}, err
	}
	dir := filepath.Join(container, fmt.Sprintf("v%d", version))
	manifest, err := readPCFileLimited(filepath.Join(dir, "manifest"), 4096)
	if err != nil {
		return pcSlotSnapshot{}, err
	}
	mSlot, _, err := pcReadManifest(manifest, false)
	if err != nil {
		return pcSlotSnapshot{}, err
	}
	if mSlot != slot {
		return pcSlotSnapshot{}, errors.New("容器清单与槽位不一致")
	}
	// VODKA/Tequila write a blobs count file; LarpCity/Darner infer the
	// blobs from the manifest and omit it. Both layouts are valid here.
	if blobs, e := readPCFileLimited(filepath.Join(dir, "blobs"), 64); e == nil {
		if len(blobs) != 4 || binary.LittleEndian.Uint32(blobs) != 2 {
			return pcSlotSnapshot{}, errors.New("剧情容器配套文件不完整")
		}
	} else if !os.IsNotExist(e) {
		return pcSlotSnapshot{}, e
	}
	files := make([][]byte, 2)
	for i := range files {
		files[i], err = readPCFileLimited(filepath.Join(dir, fmt.Sprintf("%d", i)), 48<<20)
		if err != nil {
			return pcSlotSnapshot{}, err
		}
	}
	if !pcASSAVBody(files[0]) && pcASSAVBody(files[1]) {
		files[0], files[1] = files[1], files[0]
	}
	return pcSnapshotFromBody(provider, config, slot, version, files[0], files[1])
}

func pcReadXGameSnapshots(root string) ([]pcSlotSnapshot, error) {
	saves := filepath.Join(root, pcXGameTitle, "saves")
	providers, err := os.ReadDir(saves)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []pcSlotSnapshot
	for _, provider := range providers {
		if !provider.IsDir() || !pcValidDirName(provider.Name()) {
			continue
		}
		configs, err := os.ReadDir(filepath.Join(saves, provider.Name()))
		if err != nil {
			return nil, err
		}
		for _, config := range configs {
			if !config.IsDir() || !pcValidDirName(config.Name()) {
				continue
			}
			containers, err := os.ReadDir(filepath.Join(saves, provider.Name(), config.Name()))
			if err != nil {
				return nil, err
			}
			for _, container := range containers {
				if !container.IsDir() {
					continue
				}
				slot, fnv, ok := strings.Cut(container.Name(), "~")
				if !ok || !pcStorySlotPattern.MatchString(slot) || strings.ToLower(fnv) != pcSlotFNV(slot) {
					continue
				}
				snap, err := pcReadXGameSlot(filepath.Join(saves, provider.Name(), config.Name(), container.Name()), provider.Name(), config.Name(), slot)
				if err != nil {
					continue
				}
				out = append(out, snap)
			}
		}
	}
	return out, nil
}

func pcReadCNFSnapshots(root string) ([]pcSlotSnapshot, error) {
	entries, err := cnfScan(root)
	if err != nil {
		return nil, err
	}
	var out []pcSlotSnapshot
	for _, entry := range entries {
		if !entry.Supported || entry.Body == nil || entry.Head == nil {
			continue
		}
		snap, err := pcSnapshotFromBody(entry.Account, entry.Config, entry.Slot, entry.Version, entry.Body, entry.Head)
		if err != nil {
			continue
		}
		out = append(out, snap)
	}
	return out, nil
}

func pcReadLauncherSnapshots(id, folder string) ([]pcSlotSnapshot, error) {
	if id == pcLauncherCNF {
		return pcReadCNFSnapshots(folder)
	}
	return pcReadXGameSnapshots(folder)
}

func pcSnapshotBySlot(slots []pcSlotSnapshot) map[string]pcSlotSnapshot {
	out := map[string]pcSlotSnapshot{}
	for _, slot := range slots {
		out[slot.Slot] = slot
	}
	return out
}

func pcDuplicateSlots(slots []pcSlotSnapshot) []string {
	seen := map[string]bool{}
	var dup []string
	for _, slot := range slots {
		if seen[slot.Slot] {
			dup = append(dup, slot.Slot)
		}
		seen[slot.Slot] = true
	}
	sort.Strings(dup)
	return dup
}

func pcSyncBackupBase(d *Desktop, targetID string) (string, error) {
	root, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "pc", "sync", targetID), nil
}

func pcSyncBackupDir(d *Desktop, targetID string) (string, error) {
	base, err := pcSyncBackupBase(d, targetID)
	if err != nil {
		return "", err
	}
	name := time.Now().UTC().Format("20060102T150405Z") + "-" + randomSuffix()
	return pcUniqueBackupPath(base, name)
}

func pcLauncherSyncFolders(source, target string) (sourceDef, targetDef pcLauncherDef, sourceFolder, targetFolder string, err error) {
	if source == target {
		return sourceDef, targetDef, "", "", errors.New("请选择两个不同的启动器")
	}
	sourceDef, ok := pcLauncherByID(source)
	if !ok {
		return sourceDef, targetDef, "", "", errors.New("来源启动器无效")
	}
	targetDef, ok = pcLauncherByID(target)
	if !ok {
		return sourceDef, targetDef, "", "", errors.New("目标启动器无效")
	}
	cfg := pcLaunchersLoad()
	sourceFolder, _ = pcResolveLauncherFolder(source, cfg.Folders[source])
	targetFolder, _ = pcResolveLauncherFolder(target, cfg.Folders[target])
	if sourceFolder == "" {
		return sourceDef, targetDef, "", "", fmt.Errorf("未找到 %s 的存档目录，请先选择目录", sourceDef.Name)
	}
	if targetFolder == "" {
		return sourceDef, targetDef, "", "", fmt.Errorf("未找到 %s 的存档目录，请先选择目录", targetDef.Name)
	}
	if pcFoldersEqual(sourceFolder, targetFolder) {
		return sourceDef, targetDef, "", "", errors.New("两个启动器当前使用同一个存档目录，无需同步")
	}
	return sourceDef, targetDef, sourceFolder, targetFolder, nil
}

func pcTargetIdentity(sourceID, targetID, targetFolder string, source []pcSlotSnapshot) (provider, config string, warnings []string, err error) {
	existing, e := pcReadLauncherSnapshots(targetID, targetFolder)
	if e != nil {
		return "", "", nil, e
	}
	sourceProvider, sourceConfig := "", ""
	if len(source) > 0 {
		sourceProvider, sourceConfig = source[0].Provider, source[0].Config
	}
	if targetID == pcLauncherCNF {
		if len(existing) > 0 {
			chosen := existing[0]
			for _, slot := range existing {
				if slot.Provider == sourceProvider && slot.Config == sourceConfig {
					chosen = slot
					break
				}
			}
			if chosen.Provider != sourceProvider {
				warnings = append(warnings, fmt.Sprintf("目标启动器已有账号 %s，来源账号为 %s；将写入目标现有账号，其他目标槽位保持不变", chosen.Provider, sourceProvider))
			}
			return chosen.Provider, chosen.Config, warnings, nil
		}
		provider, config = pcCNFDefaultAccount, pcLegacyConfig
		if sourceProvider != provider {
			warnings = append(warnings, "目标启动器尚无存档，将按 CNF Launcher 默认账号写入")
		}
		return provider, config, warnings, nil
	}
	if len(existing) > 0 {
		chosen := existing[0]
		for _, slot := range existing {
			if slot.Provider == sourceProvider && slot.Config == sourceConfig {
				chosen = slot
				break
			}
		}
		if chosen.Provider != sourceProvider {
			warnings = append(warnings, fmt.Sprintf("目标启动器已有账号 %s，来源账号为 %s；将写入目标现有账号，其他目标槽位保持不变", chosen.Provider, sourceProvider))
		}
		return chosen.Provider, chosen.Config, warnings, nil
	}
	if sourceID == pcLauncherCNF {
		if sourceProvider != pcXGameDefaultAccount {
			warnings = append(warnings, "目标启动器尚无存档，将按默认账号写入，来源账号保持不变")
		}
		return pcXGameDefaultAccount, pcLegacyConfig, warnings, nil
	}
	if sourceProvider == "" {
		sourceProvider = pcXGameDefaultAccount
	}
	if sourceConfig == "" {
		sourceConfig = pcLegacyConfig
	}
	return sourceProvider, sourceConfig, warnings, nil
}

func (d *Desktop) PreviewPCSaveSync(source, target string) (PCSaveSyncPreview, error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	sourceDef, targetDef, sourceFolder, targetFolder, err := pcLauncherSyncFolders(source, target)
	if err != nil {
		return PCSaveSyncPreview{}, err
	}
	preview := PCSaveSyncPreview{
		Source: source, Target: target, SourceName: sourceDef.Name, TargetName: targetDef.Name,
		SourceFolder: sourceFolder, TargetFolder: targetFolder, Slots: []PCSaveSyncSlot{}, Warnings: []string{},
	}
	backupBase, err := pcSyncBackupBase(d, target)
	if err == nil {
		preview.BackupDir = backupBase
	}
	sourceSlots, err := pcReadLauncherSnapshots(source, sourceFolder)
	if err != nil {
		return preview, err
	}
	if dup := pcDuplicateSlots(sourceSlots); len(dup) > 0 {
		return preview, fmt.Errorf("来源启动器存在多个账号/配置包含同名槽位：%s；请先整理账号后再同步", strings.Join(dup, "、"))
	}
	targetSlots, err := pcReadLauncherSnapshots(target, targetFolder)
	if err != nil {
		return preview, err
	}
	targetBySlot := map[string]pcSlotSnapshot{}
	for _, slot := range targetSlots {
		if _, exists := targetBySlot[slot.Slot]; !exists {
			targetBySlot[slot.Slot] = slot
		}
	}
	if len(targetSlots) > len(targetBySlot) {
		preview.Warnings = append(preview.Warnings, "目标启动器存在多个账号/配置的存档，同名槽位只显示第一个；未选中的内容不会被改动")
	}
	_, _, identityWarnings, err := pcTargetIdentity(source, target, targetFolder, sourceSlots)
	if err != nil {
		return preview, err
	}
	preview.Warnings = append(preview.Warnings, identityWarnings...)
	sourceSlots = append([]pcSlotSnapshot(nil), sourceSlots...)
	sort.Slice(sourceSlots, func(i, j int) bool {
		if sourceSlots[i].Time != sourceSlots[j].Time {
			return sourceSlots[i].Time > sourceSlots[j].Time
		}
		return sourceSlots[i].Slot < sourceSlots[j].Slot
	})
	for _, sourceSlot := range sourceSlots {
		row := PCSaveSyncSlot{
			Slot: sourceSlot.Slot, Title: sourceSlot.Title,
			SourceTime: sourceSlot.Time, SourceSize: len(sourceSlot.Body),
			Selected: true, TargetState: "absent",
		}
		if targetSlot, ok := targetBySlot[sourceSlot.Slot]; ok {
			row.TargetTime = targetSlot.Time
			row.TargetSize = len(targetSlot.Body)
			switch {
			case pcSnapshotDigest(sourceSlot.Body) == pcSnapshotDigest(targetSlot.Body):
				row.TargetState = "same"
				row.Selected = false
			case targetSlot.Time >= sourceSlot.Time:
				row.TargetState = "newer"
				row.Conflict = true
				row.Selected = false
			default:
				row.TargetState = "older"
			}
		}
		preview.Slots = append(preview.Slots, row)
	}
	if len(preview.Slots) == 0 {
		return preview, errors.New("来源启动器中没有可同步的剧情存档")
	}
	running, supported, runErr := pcLauncherRunning()
	isRunning, _, reason := pcLauncherWriteState(running, supported, runErr)
	preview.Running, preview.RunningReason = isRunning, reason
	return preview, nil
}

func pcWriteXGameSnapshot(root, provider, config string, snap pcSlotSnapshot) (int, error) {
	container := filepath.Join(root, pcXGameTitle, "saves", provider, config, snap.Slot+"~"+pcSlotFNV(snap.Slot))
	version := 1
	if latest, err := cnfLatestVersion(container); err == nil {
		version = latest + 1
	} else if !os.IsNotExist(err) {
		return 0, err
	}
	if err := os.MkdirAll(container, 0700); err != nil {
		return 0, err
	}
	temp, err := os.MkdirTemp(container, fmt.Sprintf(".v%d-", version))
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(temp)
	files := map[string][]byte{
		"manifest": pcStandardManifest(snap.Slot),
		"blobs":    {2, 0, 0, 0},
		"0":        snap.Body,
		"1":        snap.Head,
	}
	for name, content := range files {
		if err := writeFileMode(filepath.Join(temp, name), content); err != nil {
			return 0, err
		}
	}
	finalDir := filepath.Join(container, fmt.Sprintf("v%d", version))
	if _, err := os.Lstat(finalDir); err == nil {
		return 0, errors.New("目标版本目录已存在，未覆盖")
	}
	if err := os.Rename(temp, finalDir); err != nil {
		return 0, err
	}
	check, err := pcReadXGameSlot(container, provider, config, snap.Slot)
	if err != nil || check.Version != version || pcSnapshotDigest(check.Body) != pcSnapshotDigest(snap.Body) {
		_ = os.RemoveAll(finalDir)
		return 0, errors.New("目标写入回读校验失败，已保留备份")
	}
	return version, nil
}

func pcWriteCNFSnapshot(root, account, config string, snap pcSlotSnapshot) (int, error) {
	container := filepath.Join(root, cnfSaveDir, account, cnfScidPrefix+config, pcSlotFNV(snap.Slot))
	version := 1
	if latest, err := cnfLatestVersion(container); err == nil {
		version = latest + 1
	} else if !os.IsNotExist(err) {
		return 0, err
	}
	if err := os.MkdirAll(container, 0700); err != nil {
		return 0, err
	}
	temp, err := os.MkdirTemp(container, fmt.Sprintf(".v%d-", version))
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(temp)
	if err := writeFileMode(filepath.Join(temp, "manifest"), cnfManifest(snap.Slot)); err != nil {
		return 0, err
	}
	if err := writeFileMode(filepath.Join(temp, "0"), snap.Body); err != nil {
		return 0, err
	}
	if err := writeFileMode(filepath.Join(temp, "1"), snap.Head); err != nil {
		return 0, err
	}
	finalDir := filepath.Join(container, fmt.Sprintf("v%d", version))
	if _, err := os.Lstat(finalDir); err == nil {
		return 0, errors.New("目标版本目录已存在，未覆盖")
	}
	if err := os.Rename(temp, finalDir); err != nil {
		return 0, err
	}
	check, err := cnfReadVersion(container, version, snap.Slot, pcSlotFNV(snap.Slot))
	if err != nil || !check.Supported || pcSnapshotDigest(check.Body) != pcSnapshotDigest(snap.Body) {
		_ = os.RemoveAll(finalDir)
		return 0, errors.New("CNF 目标写入回读校验失败，已保留备份")
	}
	return version, nil
}

func pcTargetXGamePath(root, provider, config, slot string) string {
	return filepath.Join(root, pcXGameTitle, "saves", provider, config, slot+"~"+pcSlotFNV(slot))
}

func pcTargetCNFPath(root, account, config, slot string) string {
	return filepath.Join(root, cnfSaveDir, account, cnfScidPrefix+config, pcSlotFNV(slot))
}

func pcSyncBackupTarget(targetID, targetFolder, source, backupDir string, slots []string) error {
	if targetID == pcLauncherCNF {
		sourceDir := filepath.Join(targetFolder, cnfSaveDir)
		if info, err := os.Stat(sourceDir); err == nil && info.IsDir() {
			if err := pcCopyTree(sourceDir, filepath.Join(backupDir, cnfSaveDir)); err != nil {
				return err
			}
		}
	} else {
		titleDir := filepath.Join(targetFolder, pcXGameTitle)
		for _, part := range []string{"saves", "storage"} {
			sourceDir := filepath.Join(titleDir, part)
			if info, err := os.Stat(sourceDir); err == nil && info.IsDir() {
				if err := pcCopyTree(sourceDir, filepath.Join(backupDir, part)); err != nil {
					return err
				}
			}
		}
	}
	meta, err := json.MarshalIndent(map[string]any{
		"source": source, "target": targetID, "targetFolder": targetFolder,
		"slots": slots, "createdAt": time.Now().UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(backupDir, "metadata.json"), meta, 0600)
}

func (d *Desktop) syncPCSavesLocked(source, target string, requested []string) (PCSaveSyncResult, error) {
	result := PCSaveSyncResult{Source: source, Target: target, Completed: []PCSaveSyncEntry{}, Pending: []string{}, Verified: false}
	_, _, sourceFolder, targetFolder, err := pcLauncherSyncFolders(source, target)
	if err != nil {
		return result, err
	}
	result.TargetFolder = targetFolder
	if len(requested) == 0 {
		return result, errors.New("请选择至少一个要同步的存档槽位")
	}
	seen := map[string]bool{}
	for _, slot := range requested {
		if !pcStorySlotPattern.MatchString(slot) || seen[slot] {
			return result, errors.New("存档槽位重复或无效")
		}
		seen[slot] = true
	}
	sourceSlots, err := pcReadLauncherSnapshots(source, sourceFolder)
	if err != nil {
		return result, err
	}
	if dup := pcDuplicateSlots(sourceSlots); len(dup) > 0 {
		return result, fmt.Errorf("来源启动器存在多个账号/配置包含同名槽位：%s；请先整理账号后再同步", strings.Join(dup, "、"))
	}
	sourceBySlot := pcSnapshotBySlot(sourceSlots)
	for _, slot := range requested {
		if _, ok := sourceBySlot[slot]; !ok {
			return result, fmt.Errorf("来源启动器中不存在槽位 %s", slot)
		}
	}
	provider, config, _, err := pcTargetIdentity(source, target, targetFolder, sourceSlots)
	if err != nil {
		return result, err
	}
	backupDir, err := pcSyncBackupDir(d, target)
	if err != nil {
		return result, err
	}
	if err = os.MkdirAll(backupDir, 0700); err != nil {
		return result, err
	}
	if err = pcSyncBackupTarget(target, targetFolder, source, backupDir, requested); err != nil {
		return result, fmt.Errorf("备份目标启动器存档失败，未写入：%w", err)
	}
	result.BackupDir = backupDir
	if target != pcLauncherCNF {
		targetStorage := filepath.Join(targetFolder, pcXGameTitle, "storage")
		sourceStorage := filepath.Join(sourceFolder, pcXGameTitle, "storage")
		if source != pcLauncherCNF {
			if info, e := os.Stat(sourceStorage); e == nil && info.IsDir() {
				if _, e = os.Lstat(targetStorage); os.IsNotExist(e) {
					if err = pcCopyTree(sourceStorage, targetStorage); err != nil {
						result.Failed = "复制来源 storage 失败：" + err.Error()
						result.Pending = append([]string(nil), requested...)
						return result, nil
					}
					result.StorageCopied = true
				}
			}
		}
	}
	// Write selected slots one by one. Any failure stops immediately and leaves
	// completed/pending slots exact; the full backup above is always retained.
	pending := append([]string(nil), requested...)
	for i, slotName := range requested {
		snap := sourceBySlot[slotName]
		var version int
		if target == pcLauncherCNF {
			version, err = pcWriteCNFSnapshot(targetFolder, provider, config, snap)
		} else {
			version, err = pcWriteXGameSnapshot(targetFolder, provider, config, snap)
		}
		if err != nil {
			result.Failed = err.Error()
			result.Pending = append([]string(nil), pending[i:]...)
			break
		}
		result.Completed = append(result.Completed, PCSaveSyncEntry{Slot: slotName, Version: version, TargetTime: snap.Time})
		result.Pending = append([]string(nil), pending[i+1:]...)
	}
	if result.Failed == "" {
		// Verify every written slot can be read back with the expected body.
		for _, entry := range result.Completed {
			snap := sourceBySlot[entry.Slot]
			var check pcSlotSnapshot
			if target == pcLauncherCNF {
				check, err = pcReadCNFSlot(targetFolder, provider, config, entry.Slot)
			} else {
				check, err = pcReadXGameSlot(pcTargetXGamePath(targetFolder, provider, config, entry.Slot), provider, config, entry.Slot)
			}
			if err != nil || pcSnapshotDigest(check.Body) != pcSnapshotDigest(snap.Body) || check.Version < entry.Version {
				result.Failed = "目标回读校验失败：" + entry.Slot
				result.Pending = append([]string{entry.Slot}, result.Pending...)
				break
			}
		}
	}
	result.Verified = result.Failed == "" && len(result.Completed) == len(requested) && len(result.Pending) == 0
	return result, nil
}

func pcReadCNFSlot(root, account, config, slot string) (pcSlotSnapshot, error) {
	entry, ok, err := cnfContainerEntries(root, account, config, pcSlotFNV(slot))
	if err != nil {
		return pcSlotSnapshot{}, err
	}
	if !ok || !entry.Supported {
		return pcSlotSnapshot{}, errors.New("CNF 目标槽位无法读取")
	}
	return pcSnapshotFromBody(account, config, slot, entry.Version, entry.Body, entry.Head)
}

func (d *Desktop) SyncPCSaves(source, target string, slots []string) (PCSaveSyncResult, error) {
	d.pc.Lock()
	defer d.pc.Unlock()
	if err := pcsaveGameClosed(""); err != nil {
		return PCSaveSyncResult{Source: source, Target: target, Completed: []PCSaveSyncEntry{}, Pending: []string{}}, err
	}
	return d.syncPCSavesLocked(source, target, slots)
}
