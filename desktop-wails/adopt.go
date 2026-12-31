package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"xcsavebeta/pstitle"
	"xcsavebeta/sfo"
)

func adoptedTitleName(titleID, fallback string) string {
	if info, ok := pstitle.Lookup(titleID); ok && strings.TrimSpace(info.Name) != "" {
		return info.Name
	}
	return fallback
}

func (d *Desktop) applyAdoptedIdentity(downloadDir, titleID, account string) error {
	m, err := d.PS5RawWorkspace(downloadDir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(m.WorkspaceDir)
	if err != nil {
		return err
	}
	defer root.Close()
	titleName := adoptedTitleName(titleID, "")
	for i, image := range m.Images {
		if image.Prefix != fmt.Sprintf("image-%03d", image.Index) || image.Leaf == "" || image.Leaf == "." || image.Leaf == ".." || image.Leaf != filepath.Base(image.Leaf) {
			return errors.New("工作区路径无效")
		}
		name := image.Prefix + "/" + image.Leaf + "/sce_sys/param.sfo"
		raw, e := root.ReadFile(name)
		if e != nil {
			return e
		}
		data, e := sfoWithIdentity(raw, titleID, account)
		if e != nil {
			return e
		}
		if e = root.WriteFile(name, data, 0600); e != nil {
			return e
		}
		parsed, _ := sfo.Parse(data)
		m.Images[i].TitleID = titleID
		if titleName != "" {
			m.Images[i].Title = titleName
		} else if parsed != nil && parsed.Title() != "" {
			m.Images[i].Title = parsed.Title()
		}
		if parsed != nil {
			m.Images[i].Account = parsed.AccountID()
		}
	}
	for i := range m.Titles {
		m.Titles[i].TitleID = titleID
		if titleName != "" {
			m.Titles[i].Name = titleName
		}
	}
	m.TargetAccount = account
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(m.WorkspaceDir, rawWorkspaceManifestName), manifest, 0600); err != nil {
		return err
	}
	recordPath := filepath.Join(m.DownloadDir, "download.json")
	raw, err := os.ReadFile(recordPath)
	if err != nil {
		return err
	}
	var record ps5DownloadRecord
	if err = json.Unmarshal(raw, &record); err != nil {
		return err
	}
	for i := range record.Entries {
		record.Entries[i].TitleID = titleID
		if titleName != "" {
			record.Entries[i].TitleName = titleName
		}
	}
	for i := range record.DetectedTitles {
		record.DetectedTitles[i].TitleID = titleID
		if titleName != "" {
			record.DetectedTitles[i].Name = titleName
		}
	}
	return record.writeManifest(m.DownloadDir)
}

// AdoptSaveSource creates a local working copy from a decrypted save, retargets
// it to the chosen regional Title ID and optionally binds a destination PSN account.
func (d *Desktop) AdoptSaveSource(key, titleID, account string) (logResult PS5Backup, logErr error) {
	defer d.logs.operation("library", "导入使用存档")(&logErr)
	slot, err := d.shares.get(key)
	if err != nil {
		return PS5Backup{}, err
	}
	if slot.TitleID == "" || len(slot.Files) == 0 {
		return PS5Backup{}, errors.New("请选择含 param.sfo 的已解密存档")
	}
	account, err = optionalTargetAccountHex(account)
	if err != nil {
		return PS5Backup{}, err
	}
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if titleID == "" {
		titleID = slot.TitleID
	}
	if !compatibleSaveTitle(slot.TitleID, titleID) {
		return PS5Backup{}, errors.New("只能导入到同一游戏的其他地区版本")
	}
	slot.TitleID = titleID
	if name := adoptedTitleName(titleID, slot.Title); name != "" {
		slot.Title = name
	}
	packed, err := slot.Pack()
	if err != nil {
		return PS5Backup{}, err
	}
	dir, err := os.MkdirTemp("", "xcsave-adopt-*")
	if err != nil {
		return PS5Backup{}, err
	}
	defer os.RemoveAll(dir)
	zipPath := filepath.Join(dir, titleID+"-save.zip")
	if err = os.WriteFile(zipPath, packed, 0600); err != nil {
		return PS5Backup{}, err
	}
	backup, err := d.ps5transfer.importLocal(zipPath)
	if err != nil {
		return PS5Backup{}, err
	}
	if err = d.applyAdoptedIdentity(backup.DownloadDir, titleID, account); err != nil {
		_ = os.RemoveAll(backup.DownloadDir)
		return PS5Backup{}, fmt.Errorf("无法写入目标游戏和账号：%w", err)
	}
	root, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		return backup, nil
	}
	if updated, ok := loadPS5Backup(backup.DownloadDir, root, d.ps5transfer.resolveModuleManifest); ok {
		return updated, nil
	}
	return backup, nil
}
