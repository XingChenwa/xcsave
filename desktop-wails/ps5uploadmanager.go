package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"xcsavebeta/gamemodule"
	"xcsavebeta/ps5"
	"xcsavebeta/rawps5"
)

const (
	transferStateUploadReady           = "upload_ready"
	transferStateUploadPreparing       = "upload_preparing"
	transferStateUploadEncrypting      = "upload_encrypting"
	transferStateUploadVerifying       = "upload_verifying"
	transferStateUploadWaitingConsole  = "upload_waiting_console"
	transferStateUploadTransferring    = "upload_transferring"
	transferStateUploadWaitingReceipts = "upload_waiting_receipts"
	transferStateUploadComplete        = "upload_complete"
)

type PS5UploadStatus struct {
	ModuleID                     string   `json:"moduleId,omitempty"`
	ChangedSaveNames             []string `json:"changedSaveNames,omitempty"`
	ChangedSlots                 []string `json:"changedSlots,omitempty"`
	StartedAt                    int64    `json:"startedAt"`
	PhaseStartedAt               int64    `json:"phaseStartedAt"`
	VerifyRoundTrip              bool     `json:"verifyRoundTrip"`
	State                        string   `json:"state"`
	Message                      string   `json:"message,omitempty"`
	Error                        string   `json:"error,omitempty"`
	Operation                    string   `json:"operation,omitempty"`
	Host                         string   `json:"host,omitempty"`
	HostID                       string   `json:"hostId,omitempty"`
	Name                         string   `json:"name,omitempty"`
	Firmware                     string   `json:"firmware,omitempty"`
	Owner                        string   `json:"owner,omitempty"`
	OwnerName                    string   `json:"ownerName,omitempty"`
	ChangedImages                int      `json:"changedImages"`
	TotalImages                  int      `json:"totalImages"`
	EncryptionDone               int      `json:"encryptionDone"`
	EncryptionTotal              int      `json:"encryptionTotal"`
	EncryptionPhase              string   `json:"encryptionPhase,omitempty"`
	EncryptionFile               string   `json:"encryptionFile,omitempty"`
	EncryptionUploadedBytes      int64    `json:"encryptionUploadedBytes"`
	EncryptionUploadTotalBytes   int64    `json:"encryptionUploadTotalBytes"`
	EncryptionDownloadedBytes    int64    `json:"encryptionDownloadedBytes"`
	EncryptionDownloadTotalBytes int64    `json:"encryptionDownloadTotalBytes"`
	FilesDone                    int      `json:"filesDone"`
	FilesTotal                   int      `json:"filesTotal"`
	BytesDone                    int64    `json:"bytesDone"`
	BytesTotal                   int64    `json:"bytesTotal"`
	File                         string   `json:"file,omitempty"`
	BackupPath                   string   `json:"backupPath,omitempty"`
	LocalSavePath                string   `json:"localSavePath,omitempty"`
}

type ps5UploadPreviewState struct {
	PackPath   string
	Token      string
	EditedHash string
	Preview    PS5UploadPreview
}

func uploadConfirmationToken(packPath, editedHash string) string {
	value := strings.ToLower(filepath.Clean(packPath)) + "\n" + editedHash
	sum := sha256.Sum256([]byte("xcsave-upload-confirm/1\n" + value))
	return hex.EncodeToString(sum[:])
}

func canonicalUploadPackPath(packPath string) (string, error) {
	value := strings.TrimSpace(packPath)
	if value == "" {
		return "", fmt.Errorf("尚未打开要传回的存档")
	}
	absolute, _, err := normalizePS5PackInput(value)
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}

func (m *ps5TransferManager) currentUploadStatus() PS5UploadStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := m.uploadStatus
	status.ChangedSlots = append([]string(nil), status.ChangedSlots...)
	status.ChangedSaveNames = append([]string(nil), status.ChangedSaveNames...)
	if status.State == "" {
		status.State = transferStateIdle
	}
	return status
}

func (m *ps5TransferManager) uploadActive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.uploadRun != nil
}

func (m *ps5TransferManager) newUploadDirectory(downloadDir string) (string, error) {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	dir := filepath.Join(downloadDir, "uploads", fmt.Sprintf("%d-%s", time.Now().UnixMilli(), hex.EncodeToString(suffix)))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func (m *ps5TransferManager) prepareUpload(packPath string) (PS5UploadPreview, error) {
	m.mu.Lock()
	busy := m.uploadRun != nil || m.run != nil || m.libraryBusy
	m.mu.Unlock()
	if busy {
		return PS5UploadPreview{}, fmt.Errorf("已有传输任务正在进行")
	}
	if _, _, ok := m.garlic.credentials(); !ok {
		return PS5UploadPreview{}, fmt.Errorf("请先在设置 → 存档服务中连接个人账号")
	}
	linkage, err := loadPS5UploadLinkage(packPath, m.dataDir)
	if err != nil {
		return PS5UploadPreview{}, m.recordReturnFailure("preview", err)
	}
	raw := linkage.Record.Raw || strings.TrimSpace(linkage.Record.ModuleID) == ""
	manifest := gamemodule.Manifest{}
	if raw {
		if linkage.WorkspaceDir == "" {
			return PS5UploadPreview{}, fmt.Errorf("找不到 Raw 工作区，无法检查修改")
		}
	} else {
		if m.exportEdited == nil {
			return PS5UploadPreview{}, fmt.Errorf("当前环境无法导出编辑后的存档")
		}
		var ok bool
		manifest, ok = m.resolveModuleManifest(linkage.Record.ModuleID, ps5RecordTitleID(linkage.Record))
		if !ok {
			return PS5UploadPreview{}, fmt.Errorf("下载记录对应的游戏模块 %q 未注册", linkage.Record.ModuleID)
		}
	}
	if _, err := loadPS5PairingPrefix(m.dataDir, linkage.Record.HostID, linkage.Record.Firmware); err != nil {
		return PS5UploadPreview{}, err
	}
	tempDir, err := os.MkdirTemp("", "xcsave-upload-preview-*")
	if err != nil {
		return PS5UploadPreview{}, err
	}
	defer os.RemoveAll(tempDir)
	editedPath := filepath.Join(tempDir, "edited.zip")
	if raw {
		if err := rawps5.WritePack(linkage.WorkspaceDir, editedPath); err != nil {
			return PS5UploadPreview{}, fmt.Errorf("打包 Raw 工作区失败：%v", err)
		}
	} else {
		if err := m.exportEdited(linkage.PackPath, editedPath); err != nil {
			return PS5UploadPreview{}, fmt.Errorf("导出编辑后的存档失败：%v", err)
		}
	}
	editedHash, err := sha256PS5UploadFile(editedPath)
	if err != nil {
		return PS5UploadPreview{}, fmt.Errorf("无法校验编辑后的存档：%v", err)
	}
	changed, err := diffPS5UploadPacks(linkage, editedPath, manifest)
	if err != nil {
		return PS5UploadPreview{}, err
	}
	if len(changed) == 0 {
		return PS5UploadPreview{}, fmt.Errorf("没有可传回的修改，请先在编辑器里修改并保存")
	}
	preview := buildPS5UploadPreview(linkage, changed, editedHash)
	token := uploadConfirmationToken(linkage.PackPath, editedHash)
	preview.ConfirmationToken = token
	state := &ps5UploadPreviewState{
		PackPath:   linkage.PackPath,
		Token:      token,
		EditedHash: editedHash,
		Preview:    preview,
	}
	m.mu.Lock()
	if m.uploadRun != nil || m.run != nil || m.libraryBusy {
		m.mu.Unlock()
		return PS5UploadPreview{}, fmt.Errorf("已有传输任务正在进行")
	}
	preview.Provider = m.garlic.status().Provider
	state.Preview = preview
	m.uploadPreview = state
	m.uploadStatus = PS5UploadStatus{
		ModuleID:         preview.ModuleID,
		ChangedSlots:     append([]string(nil), preview.ChangedSlots...),
		ChangedSaveNames: uploadSaveNames(preview),
		State:            transferStateUploadReady,
		Message:          "已检查传回内容，等待确认",
		Operation:        "upload",
		Host:             preview.Host,
		HostID:           preview.HostID,
		Name:             preview.Name,
		Firmware:         preview.Firmware,
		Owner:            preview.Owner,
		OwnerName:        preview.OwnerName,
		ChangedImages:    len(preview.ChangedImages),
		TotalImages:      preview.TotalImages,
		FilesTotal:       preview.TotalFiles,
		BytesTotal:       preview.TotalBytes,
		BackupPath:       preview.BackupPath,
		LocalSavePath:    preview.PackPath,
	}
	m.mu.Unlock()
	return preview, nil
}

func (m *ps5TransferManager) startUpload(packPath, confirmationToken string, verify ...bool) (PS5UploadStatus, error) {
	token := strings.TrimSpace(confirmationToken)
	if token == "" {
		return PS5UploadStatus{}, fmt.Errorf("请先检查传回内容并明确确认")
	}
	canonical, err := canonicalUploadPackPath(packPath)
	if err != nil {
		return PS5UploadStatus{}, err
	}
	m.mu.Lock()
	if m.uploadRun != nil {
		m.mu.Unlock()
		return PS5UploadStatus{}, fmt.Errorf("已有传回任务正在进行")
	}
	if m.run != nil || m.libraryBusy {
		m.mu.Unlock()
		return PS5UploadStatus{}, fmt.Errorf("已有读取或下载任务正在进行")
	}
	state := m.uploadPreview
	if state == nil || state.Token != token || !strings.EqualFold(filepath.Clean(state.PackPath), canonical) {
		m.mu.Unlock()
		return PS5UploadStatus{}, fmt.Errorf("传回确认已失效，请重新检查传回内容")
	}
	m.mu.Unlock()
	if _, _, ok := m.garlic.credentials(); !ok {
		return PS5UploadStatus{}, fmt.Errorf("请先在设置 → 存档服务中连接个人账号")
	}
	if _, err := loadPS5PairingPrefix(m.dataDir, state.Preview.HostID, state.Preview.Firmware); err != nil {
		return PS5UploadStatus{}, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	run := &ps5TransferRun{cancel: cancel, verifyRoundTrip: len(verify) > 0 && verify[0]}
	m.mu.Lock()
	if m.uploadRun != nil || m.run != nil || m.libraryBusy || m.uploadPreview != state {
		m.mu.Unlock()
		cancel()
		return PS5UploadStatus{}, fmt.Errorf("传回状态已变化，请重新检查传回内容")
	}
	staleSession, staleCancel := m.clearSessionLocked()
	m.uploadRun = run
	m.uploadStatus = PS5UploadStatus{
		ModuleID:         state.Preview.ModuleID,
		ChangedSlots:     append([]string(nil), state.Preview.ChangedSlots...),
		ChangedSaveNames: uploadSaveNames(state.Preview),
		StartedAt:        time.Now().UnixMilli(),
		PhaseStartedAt:   time.Now().UnixMilli(),
		VerifyRoundTrip:  run.verifyRoundTrip,
		State:            transferStateUploadPreparing,
		Message:          "正在准备传回内容",
		Operation:        "upload",
		Host:             state.Preview.Host,
		HostID:           state.Preview.HostID,
		Name:             state.Preview.Name,
		Firmware:         state.Preview.Firmware,
		Owner:            state.Preview.Owner,
		OwnerName:        state.Preview.OwnerName,
		ChangedImages:    len(state.Preview.ChangedImages),
		TotalImages:      state.Preview.TotalImages,
		FilesTotal:       state.Preview.TotalFiles,
		BytesTotal:       state.Preview.TotalBytes,
		BackupPath:       state.Preview.BackupPath,
		LocalSavePath:    state.Preview.PackPath,
	}
	m.mu.Unlock()
	if staleSession != nil {
		staleSession.Close()
	}
	if staleCancel != nil {
		staleCancel()
	}
	go m.runUpload(ctx, run, state)
	return m.currentUploadStatus(), nil
}

func (m *ps5TransferManager) cancelUpload() PS5UploadStatus {
	m.mu.Lock()
	run := m.uploadRun
	if run == nil {
		status := m.uploadStatus
		m.mu.Unlock()
		if status.State == "" {
			status.State = transferStateIdle
		}
		return status
	}
	run.canceled = true
	m.logs.stage("return", transferStateCancelling)
	m.uploadStatus.State = transferStateCancelling
	m.uploadStatus.Message = "正在取消传回"
	m.mu.Unlock()
	run.cancel()
	return m.currentUploadStatus()
}

func (m *ps5TransferManager) uploadCanceled(run *ps5TransferRun) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return run.canceled
}

func (m *ps5TransferManager) updateUpload(run *ps5TransferRun, apply func(*PS5UploadStatus)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.uploadRun != run || run.canceled {
		return
	}
	prior := m.uploadStatus.State
	priorPhase := m.uploadStatus.EncryptionPhase
	apply(&m.uploadStatus)
	if m.uploadStatus.State != prior || m.uploadStatus.EncryptionPhase != priorPhase {
		m.uploadStatus.PhaseStartedAt = time.Now().UnixMilli()
	}
	if m.uploadStatus.State != prior {
		m.logs.stage("return", m.uploadStatus.State)
	}
}

func (m *ps5TransferManager) failUpload(run *ps5TransferRun, message string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.uploadRun != run {
		return
	}
	m.uploadRun = nil
	if run.canceled || errors.Is(err, context.Canceled) {
		m.uploadStatus.State = transferStateCancelled
		m.logs.stage("return", "cancelled")
		m.uploadStatus.Message = "传回已取消"
		m.uploadStatus.Error = ""
		return
	}
	m.logs.failure("return", "传回存档", err)
	m.uploadStatus.State = transferStateFailed
	m.uploadStatus.Message = message
	if err != nil {
		m.uploadStatus.Error = err.Error()
	}
}

func (m *ps5TransferManager) runEncryptUploadImage(ctx context.Context, workspacePath, resultPath, account string, progress func(garlicFileJobProgress)) error {
	if m.encryptImage != nil {
		return m.encryptImage(ctx, workspacePath, resultPath, account, progress)
	}
	return m.garlic.encryptUploadImageWithProgress(ctx, workspacePath, resultPath, account, progress)
}

func (m *ps5TransferManager) runVerifyUploadImage(ctx context.Context, workspacePath, encryptedPath, resultPath, leaf string, adapter gamemodule.PS5SaveAdapter, progress func(garlicFileJobProgress)) error {
	if m.verifyUploadJob != nil {
		return m.verifyUploadJob(ctx, workspacePath, encryptedPath, resultPath, leaf)
	}
	files := []garlicJobFile{{Name: leaf, Path: encryptedPath}}
	if err := m.garlic.decryptSavesWithProgress(ctx, files, resultPath, progress); err != nil {
		return err
	}
	return adapter.VerifyUploadRoundTrip(gamemodule.PS5UploadVerifyRequest{
		WorkspacePath:   workspacePath,
		ReturnedZipPath: resultPath,
		Leaf:            leaf,
	})
}

func (m *ps5TransferManager) runUpload(ctx context.Context, run *ps5TransferRun, state *ps5UploadPreviewState) {
	defer m.logs.observePanic("传回存档")
	defer run.cancel()
	checkCanceled := func() bool {
		return ctx.Err() != nil || m.uploadCanceled(run)
	}
	if checkCanceled() {
		m.failUpload(run, "传回已取消", context.Canceled)
		return
	}
	linkage, err := loadPS5UploadLinkage(state.PackPath, m.dataDir)
	if err != nil {
		m.failUpload(run, "检查传回内容失败", m.recordReturnFailure("recheck", err))
		return
	}
	raw := linkage.Record.Raw || strings.TrimSpace(linkage.Record.ModuleID) == ""
	manifest := gamemodule.Manifest{}
	var adapter gamemodule.PS5SaveAdapter
	if raw {
		if linkage.WorkspaceDir == "" {
			m.failUpload(run, "检查传回内容失败", fmt.Errorf("找不到 Raw 工作区，无法传回"))
			return
		}
		adapter = rawPS5Adapter{}
	} else {
		var ok bool
		manifest, ok = m.resolveModuleManifest(linkage.Record.ModuleID, ps5RecordTitleID(linkage.Record))
		if !ok {
			m.failUpload(run, "检查传回内容失败", fmt.Errorf("下载记录对应的游戏模块 %q 未注册", linkage.Record.ModuleID))
			return
		}
		adapter, err = m.resolvePS5SaveAdapter(linkage.Record.ModuleID, ps5RecordTitleID(linkage.Record))
		if err != nil {
			m.failUpload(run, "检查传回内容失败", err)
			return
		}
	}
	stagingDir, err := m.newUploadDirectory(linkage.DownloadDir)
	if err != nil {
		m.failUpload(run, "无法创建传回暂存目录", err)
		return
	}
	m.mu.Lock()
	if m.uploadRun == run {
		m.lastUploadDir = stagingDir
	}
	m.mu.Unlock()
	m.updateUpload(run, func(status *PS5UploadStatus) {
		status.BackupPath = filepath.Join(linkage.DownloadDir, "files")
		status.LocalSavePath = linkage.PackPath
		status.Error = ""
	})
	editedPath := filepath.Join(stagingDir, "edited.zip")
	if raw {
		if err := rawps5.WritePack(linkage.WorkspaceDir, editedPath); err != nil {
			m.failUpload(run, "打包 Raw 工作区失败", err)
			return
		}
	} else {
		if m.exportEdited == nil {
			m.failUpload(run, "无法导出编辑后的存档", fmt.Errorf("当前环境不支持导出"))
			return
		}
		if err := m.exportEdited(linkage.PackPath, editedPath); err != nil {
			m.failUpload(run, "导出编辑后的存档失败", err)
			return
		}
	}
	editedHash, err := sha256PS5UploadFile(editedPath)
	if err != nil {
		m.failUpload(run, "无法校验编辑后的存档", err)
		return
	}
	if editedHash != state.EditedHash {
		m.failUpload(run, "存档在确认后发生了变化，请重新检查传回内容", fmt.Errorf("edited save changed after confirmation"))
		return
	}
	changed, err := diffPS5UploadPacks(linkage, editedPath, manifest)
	if err != nil {
		m.failUpload(run, "检查修改内容失败", err)
		return
	}
	if len(changed) == 0 {
		m.failUpload(run, "没有可传回的修改", fmt.Errorf("no changes"))
		return
	}
	indices := make([]int, 0, len(changed))
	for index := range changed {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	var reservation *moonPending
	if m.garlic != nil && m.garlic.moonEnabled.Load() {
		reservation, err = m.garlic.moon.beginReturn(ctx, linkage, changed, editedHash)
		if err != nil {
			m.failUpload(run, "SaveNexus(CN) 无法预占本次回传", err)
			return
		}
		ctx = context.WithValue(ctx, moonSessionKey{}, &reservation.Reservation)
		defer func() {
			if !reservation.Confirmed {
				_ = m.garlic.moon.finishReturn(reservation, false)
			}
		}()
	}
	encrypted := make(map[int]ps5UploadEncryptedImage, len(indices))
	commonAccount := ""
	m.updateUpload(run, func(status *PS5UploadStatus) {
		status.State = transferStateUploadEncrypting
		status.Message = "正在重新加密修改的存档"
		status.ChangedImages = len(indices)
		status.TotalImages = len(linkage.Images)
		status.EncryptionTotal = len(indices)
		status.EncryptionDone = 0
	})
	for position, index := range indices {
		if checkCanceled() {
			m.failUpload(run, "传回已取消", context.Canceled)
			return
		}
		image := changed[index]
		m.updateUpload(run, func(status *PS5UploadStatus) {
			status.State = transferStateUploadEncrypting
			status.Message = fmt.Sprintf("正在重新加密 %s（%d/%d）", image.Leaf, position+1, len(indices))
			status.EncryptionFile = image.Leaf
			status.EncryptionPhase = ""
			status.EncryptionUploadedBytes = 0
			status.EncryptionUploadTotalBytes = 0
			status.EncryptionDownloadedBytes = 0
			status.EncryptionDownloadTotalBytes = 0
			status.Error = ""
		})
		workspacePath := filepath.Join(stagingDir, "workspaces", image.Prefix+".zip")
		workspace, err := adapter.BuildUploadWorkspace(gamemodule.PS5UploadWorkspaceRequest{
			EditedPackPath:  editedPath,
			OutputPath:      workspacePath,
			Prefix:          image.Prefix,
			Leaf:            image.Leaf,
			ExpectedAccount: linkage.Account,
		})
		if err != nil {
			m.failUpload(run, "准备重新加密失败", err)
			return
		}
		if workspace.Account == "" {
			m.failUpload(run, "准备重新加密失败", fmt.Errorf("游戏模块未返回存档账号"))
			return
		}
		if commonAccount == "" {
			commonAccount = workspace.Account
		} else if commonAccount != workspace.Account {
			m.failUpload(run, "修改的存档镜像账号不一致，已停止传回", fmt.Errorf("存档镜像账号不一致"))
			return
		}
		resultPath := filepath.Join(stagingDir, "results", image.Prefix+".zip")
		progress := func(progress garlicFileJobProgress) {
			m.updateUpload(run, func(status *PS5UploadStatus) {
				status.State = transferStateUploadEncrypting
				status.EncryptionPhase = progress.Phase
				status.Message = serviceProgressMessage(progress)
				status.EncryptionUploadedBytes = progress.UploadedBytes
				status.EncryptionUploadTotalBytes = progress.UploadTotalBytes
				status.EncryptionDownloadedBytes = progress.DownloadedBytes
				status.EncryptionDownloadTotalBytes = progress.DownloadTotalBytes
			})
		}
		if err := m.runEncryptUploadImage(ctx, workspacePath, resultPath, workspace.Account, progress); err != nil {
			m.failUpload(run, "重新加密存档失败", err)
			return
		}
		if checkCanceled() {
			m.failUpload(run, "传回已取消", context.Canceled)
			return
		}
		stagedPath := filepath.Join(stagingDir, "images", image.Prefix+"-"+image.Leaf)
		size, sha, err := stagePS5UploadEncryptedImage(resultPath, stagedPath)
		if err != nil {
			m.failUpload(run, "处理重新加密结果失败", err)
			return
		}
		if run.verifyRoundTrip {
			m.updateUpload(run, func(status *PS5UploadStatus) {
				status.State = transferStateUploadVerifying
				status.Message = fmt.Sprintf("正在重新解密校验 %s（%d/%d）", image.Leaf, position+1, len(indices))
				status.EncryptionPhase = ""
				status.EncryptionFile = image.Leaf
				status.EncryptionUploadedBytes = 0
				status.EncryptionUploadTotalBytes = 0
				status.EncryptionDownloadedBytes = 0
				status.EncryptionDownloadTotalBytes = 0
			})
			verifyResult := filepath.Join(stagingDir, "verify", image.Prefix+".zip")
			if err := m.runVerifyUploadImage(ctx, workspacePath, stagedPath, verifyResult, image.Leaf, adapter, func(p garlicFileJobProgress) {
				m.updateUpload(run, func(s *PS5UploadStatus) {
					s.EncryptionPhase = p.Phase
					s.Message = serviceProgressMessage(p)
					s.EncryptionUploadedBytes, s.EncryptionUploadTotalBytes = p.UploadedBytes, p.UploadTotalBytes
					s.EncryptionDownloadedBytes, s.EncryptionDownloadTotalBytes = p.DownloadedBytes, p.DownloadTotalBytes
				})
			}); err != nil {
				m.failUpload(run, "重新加密校验失败，尚未连接 PS5，控制台存档未被修改", err)
				return
			}
		}
		encrypted[index] = ps5UploadEncryptedImage{Index: index, Path: stagedPath, Size: size, SHA256: sha}
		m.updateUpload(run, func(status *PS5UploadStatus) {
			status.EncryptionDone = position + 1
			status.EncryptionPhase = ""
		})
	}
	if checkCanceled() {
		m.failUpload(run, "传回已取消", context.Canceled)
		return
	}
	m.updateUpload(run, func(status *PS5UploadStatus) {
		status.State = transferStateUploadPreparing
		status.Message = "正在生成上传目录与传输清单"
		status.EncryptionDone = len(indices)
		status.EncryptionPhase = ""
	})
	prepared, totals, err := preparePS5UploadFiles(linkage, changed, encrypted)
	if err != nil {
		m.failUpload(run, "准备上传文件失败", err)
		return
	}
	filteredMetadataPath := filepath.Join(stagingDir, "metadata.db")
	if _, err := filterPS5UploadMetadata(linkage.MetadataPath, filteredMetadataPath, linkage.Record, totals); err != nil {
		m.failUpload(run, "生成上传目录失败", m.recordReturnFailure("filtered_copy", err))
		return
	}
	metadataBytes, err := os.ReadFile(filteredMetadataPath)
	if err != nil {
		m.failUpload(run, "读取上传目录失败", err)
		return
	}
	payload, err := buildPS5UploadSourcePayload(linkage, prepared, metadataBytes)
	if err != nil {
		m.failUpload(run, "生成上传清单失败", err)
		return
	}
	var totalBytes int64
	for _, file := range prepared {
		totalBytes += file.Size
	}
	if checkCanceled() {
		m.failUpload(run, "传回已取消", context.Canceled)
		return
	}
	m.updateUpload(run, func(status *PS5UploadStatus) {
		status.State = transferStateUploadPreparing
		status.Message = "正在启动本地上传端口"
		status.FilesDone = 0
		status.FilesTotal = len(prepared)
		status.BytesDone = 0
		status.BytesTotal = totalBytes
		status.File = ""
		status.Error = ""
	})
	cfg := ps5.UploadSourceConfig{
		Host:          linkage.Record.Host,
		HostID:        linkage.Record.HostID,
		Firmware:      linkage.Record.Firmware,
		Name:          "xcsaveps5",
		DeviceID:      "020000000001",
		CommandPort:   m.controlPort,
		DataPort:      m.dataPort,
		DiscoveryPort: m.discoveryPort,
	}
	serve := m.uploadSource
	if serve == nil {
		serve = ps5.ServeUploadSource
	}
	report := func(progress ps5.UploadSourceProgress) {
		m.updateUpload(run, func(status *PS5UploadStatus) {
			switch progress.Stage {
			case "waiting":
				status.State = transferStateUploadWaitingConsole
				status.Message = "在 PS5 数据传输中选择 xcsaveps5，并确认接收此存档"
			case "transferring":
				status.State = transferStateUploadTransferring
				if progress.File != "" {
					status.Message = "正在传回：" + ps5UploadSafeLeaf(progress.File)
					status.File = ps5UploadSafeLeaf(progress.File)
				}
				status.FilesDone = progress.FilesDone
				status.FilesTotal = progress.FilesTotal
				status.BytesDone = progress.BytesDone
				status.BytesTotal = progress.BytesTotal
			case "complete":
				status.State = transferStateUploadWaitingReceipts
				status.Message = "存档已发送，等待 PS5 确认完成"
				status.FilesDone = progress.FilesDone
				status.FilesTotal = progress.FilesTotal
				status.BytesDone = progress.BytesDone
				status.BytesTotal = progress.BytesTotal
				status.File = ""
			}
		})
	}
	if err := serve(ctx, cfg, m.garlic.deriveKeys, payload, report); err != nil {
		if checkCanceled() || errors.Is(err, context.Canceled) {
			m.failUpload(run, "传回已取消", context.Canceled)
		} else {
			m.failUpload(run, "传回没有完成，请检查 PS5 上的存档状态", err)
		}
		return
	}
	if checkCanceled() {
		m.failUpload(run, "传回已取消", context.Canceled)
		return
	}
	historyWarning := ""
	if reservation != nil {
		if e := m.garlic.moon.finishReturn(reservation, true); e != nil {
			m.logs.failure("service", "确认 SaveNexus(CN) 回执", e)
			historyWarning = "（SaveNexus(CN) 回执待确认，请在存档服务中重试）"
		}
	}
	if raw {
		if err := recordUploadedVersion(linkage, editedPath); err != nil {
			m.logs.failure("workspace", "记录传回版本", err)
			historyWarning += "（未能记录本地快照）"
		}
	}
	m.mu.Lock()
	if m.uploadRun == run {
		m.uploadRun = nil
		m.logs.stage("return", transferStateUploadComplete)
		m.uploadStatus.State = transferStateUploadComplete
		m.uploadStatus.Message = "存档已成功传回 PS5" + historyWarning
		m.uploadStatus.Error = ""
		m.uploadStatus.File = ""
		m.uploadStatus.FilesDone = m.uploadStatus.FilesTotal
		m.uploadStatus.BytesDone = m.uploadStatus.BytesTotal
	}
	m.mu.Unlock()
}

/* ---------- Wails service methods ---------- */

func (d *Desktop) PreparePS5Upload(packPath string) (logResult PS5UploadPreview, logErr error) {
	defer d.logs.operation("return", "检查传回内容")(&logErr)
	return d.ps5transfer.prepareUpload(packPath)
}

func (d *Desktop) StartPS5Upload(packPath, confirmationToken string, verifyRoundTrip bool) (logResult PS5UploadStatus, logErr error) {
	defer func() { d.logs.failure("return", "启动传回", logErr) }()
	return d.ps5transfer.startUpload(packPath, confirmationToken, verifyRoundTrip)
}

func (d *Desktop) PS5UploadStatus() PS5UploadStatus {
	return d.ps5transfer.currentUploadStatus()
}

func (d *Desktop) CancelPS5Upload() PS5UploadStatus {
	return d.ps5transfer.cancelUpload()
}

// Names come from the linked encrypted containers, not decrypted member names.
func uploadSaveNames(preview PS5UploadPreview) []string {
	names := make([]string, 0, len(preview.ChangedImages))
	for _, image := range preview.ChangedImages {
		name := image.Name
		if image.RemotePath != "" {
			name = ps5UploadSafeLeaf(image.RemotePath)
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}
