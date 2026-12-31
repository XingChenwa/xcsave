package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	decryptAll  = "all"
	decryptGame = "game"
	decryptSlot = "slot"
)

// The console catalogue identifies a title directory, not individual images.
// Resolve requests against that catalogue before consuming the live session.
func ps5DownloadEntries(saves []PS5TransferSave, owner, scope, titleID string) ([]PS5TransferSave, error) {
	switch scope {
	case decryptAll:
		if titleID != "" {
			return nil, fmt.Errorf("全部解密时不能同时指定游戏")
		}
	case decryptGame, decryptSlot:
		if titleID == "" {
			return nil, fmt.Errorf("请先选择游戏")
		}
	default:
		return nil, fmt.Errorf("请选择有效的解密范围")
	}
	var entries []PS5TransferSave
	for _, save := range saves {
		if strings.EqualFold(save.Owner, owner) && (scope == decryptAll || strings.EqualFold(save.TitleID, titleID)) {
			entries = append(entries, save)
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("该控制台用户在所选范围内没有可下载的存档")
	}
	return entries, nil
}

func (r ps5DownloadRecord) writeManifest(dir string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writePS5UploadFileAtomic(filepath.Join(dir, "download.json"), data, 0600)
}

// Preserve every original file for transfer back. Only selected images receive
// workspace indices, in exactly the same order as sent to the save service.
func (r ps5DownloadRecord) editableImage(f ps5DownloadFileRecord) bool {
	if !f.Image {
		return false
	}
	if r.DirectImport {
		return f.Replace
	}
	if r.DecryptScope == decryptSlot || r.SelectedImage != "" {
		return r.SelectedImage != "" && f.Local == r.SelectedImage
	}
	return true
}

type PS5DecryptChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func (m *ps5TransferManager) selectDecryptImages(ctx context.Context, run *ps5TransferRun, r *ps5DownloadRecord) ([]ps5DownloadFileRecord, error) {
	var images []ps5DownloadFileRecord
	for _, file := range r.Files {
		if file.Image {
			images = append(images, file)
		}
	}
	if len(images) == 0 {
		return nil, fmt.Errorf("下载目录中没有可解密的存档镜像")
	}
	var choices []PS5DecryptChoice
	if r.DecryptScope == decryptSlot {
		for _, f := range images {
			choices = append(choices, PS5DecryptChoice{ID: rand.Text(), Name: ps5UploadSafeLeaf(f.RemotePath), Size: f.Size})
		}
	}

	m.mu.Lock()
	if m.run != run || run.canceled {
		m.mu.Unlock()
		return nil, context.Canceled
	}
	m.status.TotalImages = len(images)
	if len(choices) == 0 {
		m.mu.Unlock()
		return images, nil
	}
	selected := make(chan int, 1)
	run.choice = selected
	m.logs.stage("decrypt", transferStateChooseDecrypt)
	m.status.State = transferStateChooseDecrypt
	m.status.Message = "下载已完成，请选择一个存档槽解密"
	m.status.DecryptChoices = choices
	m.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case index := <-selected:
		f := images[index]
		r.SelectedImage = f.Local
		return []ps5DownloadFileRecord{f}, nil
	}
}

// Only opaque IDs issued for this pending operation can select an image.
func (m *ps5TransferManager) chooseDecrypt(id string) (PS5TransferStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run == nil || m.run.canceled || m.status.State != transferStateChooseDecrypt || m.run.choice == nil {
		return PS5TransferStatus{}, fmt.Errorf("本次存档选择已结束")
	}
	for index, choice := range m.status.DecryptChoices {
		if id == choice.ID {
			m.logs.stage("decrypt", transferStateDecrypting)
			m.status.State = transferStateDecrypting
			m.status.Message = "正在准备解密 " + choice.Name
			m.status.DecryptSlot = choice.Name
			m.status.DecryptChoices = nil
			m.run.choice <- index
			m.run.choice = nil
			return m.status, nil
		}
	}
	return PS5TransferStatus{}, fmt.Errorf("请从当前游戏中选择有效的存档槽")
}

func (d *Desktop) ChoosePS5Decrypt(id string) (logResult PS5TransferStatus, logErr error) {
	defer func() { d.logs.failure("decrypt", "选择存档槽", logErr) }()
	if d.accountAuthorization() == "" {
		return PS5TransferStatus{}, fmt.Errorf("解密存档前请先登录 xcsave")
	}
	return d.ps5transfer.chooseDecrypt(id)
}
