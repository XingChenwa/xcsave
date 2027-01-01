package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"xcsavebeta/gamemodule"
	"xcsavebeta/ps5"
	"xcsavebeta/pstitle"
	"xcsavebeta/savemeta"
)

const (
	transferStateIdle               = "idle"
	transferStateCancelling         = "cancelling"
	transferStateCancelled          = "cancelled"
	transferStateFailed             = "failed"
	transferStateReady              = "ready"
	transferStateDownloadPreparing  = "download_preparing"
	transferStateDownloadChecking   = "download_checking_console"
	transferStateDownloadConnecting = "download_connecting"
	transferStateDownloadNeedPower  = "download_need_power"
	transferStateDownloading        = "downloading"
	transferStateDownloaded         = "downloaded"
	transferStateChooseDecrypt      = "choose_decrypt"
	transferStateDecrypting         = "decrypting"
	transferStateImporting          = "importing"
	transferStateImported           = "imported"
)

type PS5TransferUser struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SaveCount int    `json:"saveCount"`
}

type PS5TransferSave struct {
	ID        int64  `json:"id"`
	Path      string `json:"path"`
	TitleID   string `json:"titleId"`
	TitleName string `json:"titleName,omitempty"`
	Owner     string `json:"owner"`
	Size      int64  `json:"size"`
}

type PS5TransferOtherTitle struct {
	TitleID   string `json:"titleId"`
	Name      string `json:"name"`
	Region    string `json:"region,omitempty"`
	Platform  string `json:"platform,omitempty"`
	SaveCount int    `json:"saveCount"`
}

// PS5TransferTitle reports a game title detected in a Raw download (from the
// console catalogue or from decrypted sce_sys/param.sfo). ModuleID/ModuleName
// are filled when a registered module claims the Title ID.
type PS5TransferTitle struct {
	TitleID    string `json:"titleId"`
	Name       string `json:"name,omitempty"`
	ModuleID   string `json:"moduleId,omitempty"`
	ModuleName string `json:"moduleName,omitempty"`
	SaveCount  int    `json:"saveCount"`
	ImageCount int    `json:"imageCount"`
}

type ps5DownloadSession interface {
	ReadMetadata(ctx context.Context) ([]byte, error)
	ReadRegistry(ctx context.Context, userID uint32) ([]byte, error)
	DownloadEntry(ctx context.Context, entryID int64, entryPath, targetDir string, onProgress func(received, total int64)) (ps5.EntryDownload, error)
	Finish(ctx context.Context) error
	Close()
}

type ps5HeaderSession interface {
	ListEntryHeaders(ctx context.Context, entryID int64, entryPath string) (ps5.EntryDownload, error)
}

type ps5DownloadFileRecord struct {
	EntryID    int64  `json:"entryId"`
	RemotePath string `json:"path"`
	Local      string `json:"local"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Header     string `json:"header"`
	Image      bool   `json:"image,omitempty"`
	Replace    bool   `json:"replace,omitempty"`
}

type ps5DownloadFinalHeader struct {
	EntryID int64  `json:"entryId"`
	Header  string `json:"header"`
}

type ps5DownloadRegistry struct {
	UserID string `json:"userId"`
	Hex    string `json:"hex"`
}

type ps5DownloadRecord struct {
	LocalOnly      bool                     `json:"localOnly,omitempty"`
	DirectImport   bool                     `json:"directImport,omitempty"`
	DecryptScope   string                   `json:"decryptScope,omitempty"`
	SelectedImage  string                   `json:"selectedImage,omitempty"`
	Schema         int                      `json:"schema"`
	CreatedAt      int64                    `json:"createdAt"`
	Host           string                   `json:"host"`
	HostID         string                   `json:"hostId"`
	Name           string                   `json:"name,omitempty"`
	Firmware       string                   `json:"firmware"`
	Version        string                   `json:"version,omitempty"`
	ModuleID       string                   `json:"moduleId"`
	ModuleName     string                   `json:"moduleName"`
	Raw            bool                     `json:"raw,omitempty"`
	Workspace      string                   `json:"workspace,omitempty"`
	DetectedTitles []PS5TransferTitle       `json:"detectedTitles,omitempty"`
	Owner          string                   `json:"owner"`
	OwnerName      string                   `json:"ownerName,omitempty"`
	Metadata       string                   `json:"metadata,omitempty"`
	Users          []PS5TransferUser        `json:"users,omitempty"`
	Entries        []PS5TransferSave        `json:"entries"`
	Files          []ps5DownloadFileRecord  `json:"files"`
	FinalHeaders   []ps5DownloadFinalHeader `json:"finalHeaders,omitempty"`
	Registries     []ps5DownloadRegistry    `json:"registries,omitempty"`
}

type PS5TransferStatus struct {
	DecryptScope            string                  `json:"decryptScope,omitempty"`
	DecryptTitleID          string                  `json:"decryptTitleId,omitempty"`
	DecryptChoices          []PS5DecryptChoice      `json:"decryptChoices,omitempty"`
	DecryptSlot             string                  `json:"decryptSlot,omitempty"`
	TotalImages             int                     `json:"totalImages"`
	State                   string                  `json:"state"`
	Message                 string                  `json:"message,omitempty"`
	Error                   string                  `json:"error,omitempty"`
	Host                    string                  `json:"host,omitempty"`
	HostID                  string                  `json:"hostId,omitempty"`
	Name                    string                  `json:"name,omitempty"`
	Firmware                string                  `json:"firmware,omitempty"`
	Version                 string                  `json:"version,omitempty"`
	ModuleID                string                  `json:"moduleId,omitempty"`
	ModuleName              string                  `json:"moduleName,omitempty"`
	Raw                     bool                    `json:"raw,omitempty"`
	WorkspacePath           string                  `json:"workspacePath,omitempty"`
	DetectedTitles          []PS5TransferTitle      `json:"detectedTitles,omitempty"`
	Users                   []PS5TransferUser       `json:"users"`
	Saves                   []PS5TransferSave       `json:"saves"`
	OtherTitles             []PS5TransferOtherTitle `json:"otherTitles"`
	MetadataSaved           bool                    `json:"metadataSaved"`
	Operation               string                  `json:"operation,omitempty"`
	Owner                   string                  `json:"owner,omitempty"`
	OwnerName               string                  `json:"ownerName,omitempty"`
	DownloadEntries         int                     `json:"downloadEntries"`
	DownloadEntriesDone     int                     `json:"downloadEntriesDone"`
	DownloadBytes           int64                   `json:"downloadBytes"`
	DownloadComplete        bool                    `json:"downloadComplete"`
	LocalSavePath           string                  `json:"localSavePath,omitempty"`
	DecryptPhase            string                  `json:"decryptPhase,omitempty"`
	DecryptFiles            int                     `json:"decryptFiles"`
	DecryptFilesDone        int                     `json:"decryptFilesDone"`
	DecryptBytes            int64                   `json:"decryptBytes"`
	DecryptTotalBytes       int64                   `json:"decryptTotalBytes"`
	DecryptResultBytes      int64                   `json:"decryptResultBytes"`
	DecryptResultTotalBytes int64                   `json:"decryptResultTotalBytes"`
}

type ps5TransferRun struct {
	choice          chan int
	cancel          context.CancelFunc
	canceled        bool
	verifyRoundTrip bool
}

type ps5TransferManager struct {
	workspaceLookupMu    sync.Mutex
	workspaceLookupRoots string
	workspaceLookup      map[string]string
	logs                 *clientLog
	libraryBusy          bool
	libraryProgress      LibraryProgress
	mu                   sync.Mutex
	garlic               *garlicClient
	dataDir              string
	run                  *ps5TransferRun
	status               PS5TransferStatus
	session              ps5DownloadSession

	sessionCtx      context.Context
	sessionCancel   context.CancelFunc
	sessionHostID   string
	sessionFirmware string
	metadataPath    string
	metadataHostID  string

	uploadStatus                             PS5UploadStatus
	uploadRun                                *ps5TransferRun
	uploadPreview                            *ps5UploadPreviewState
	returnDiagnosticID, returnDiagnosticText string

	// Test hooks.
	moduleManifest     func() (gamemodule.Manifest, error)
	moduleCatalog      *gamemodule.Registry
	openSession        func(ctx context.Context, cfg ps5.TransferConfig, derive ps5.DeriveKeys, onStage ps5.TransferStage) (ps5DownloadSession, error)
	decryptJob         func(ctx context.Context, files []garlicJobFile, resultPath string, progress func(garlicFileJobProgress)) error
	importBatch        func(batchPath, outputPath string, sourceNames, originalNames []string) error
	exportEdited       func(packPath, outputPath string) error
	uploadSource       func(ctx context.Context, cfg ps5.UploadSourceConfig, derive ps5.DeriveKeys, payload ps5.UploadSourcePayload, onProgress ps5.UploadSourceProgressFunc) error
	encryptImage       func(ctx context.Context, workspacePath, resultPath, account string, progress func(garlicFileJobProgress)) error
	verifyUploadJob    func(ctx context.Context, workspacePath, encryptedPath, resultPath, leaf string) error
	lastDownloadDir    string
	lastUploadDir      string
	backupRootOverride string
	controlPort        int
	dataPort           int
	discoveryPort      int
}

func newPS5TransferManager(garlic *garlicClient, moduleManifest func() (gamemodule.Manifest, error)) *ps5TransferManager {
	return &ps5TransferManager{
		garlic:         garlic,
		dataDir:        accountDataDir(),
		status:         PS5TransferStatus{State: transferStateIdle},
		uploadStatus:   PS5UploadStatus{State: transferStateIdle},
		moduleManifest: moduleManifest,
		openSession: func(ctx context.Context, cfg ps5.TransferConfig, derive ps5.DeriveKeys, onStage ps5.TransferStage) (ps5DownloadSession, error) {
			return ps5.OpenTransferSession(ctx, cfg, derive, onStage)
		},
	}
}

func (m *ps5TransferManager) currentStatus() PS5TransferStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *ps5TransferManager) start(host, hostID, firmware, version, name string) (logResult PS5TransferStatus, logErr error) {
	defer func() { m.logs.failure("download", "准备读取主机目录", logErr) }()
	host = strings.TrimSpace(host)
	hostID = strings.ToLower(strings.TrimSpace(hostID))
	firmware = strings.ToLower(strings.TrimSpace(firmware))
	version = strings.TrimSpace(version)
	name = strings.TrimSpace(name)
	if host == "" || !pairingManagerHostIDPattern.MatchString(hostID) ||
		!pairingManagerFirmwarePattern.MatchString(firmware) {
		return PS5TransferStatus{}, fmt.Errorf("PS5 信息不完整")
	}
	if _, _, ok := m.garlic.credentials(); !ok {
		return PS5TransferStatus{}, fmt.Errorf("请先在设置 → 存档服务中连接个人账号")
	}
	prefix, err := loadPS5PairingPrefix(m.dataDir, hostID, firmware)
	if err != nil {
		return PS5TransferStatus{}, err
	}
	m.mu.Lock()
	uploading := m.uploadRun != nil
	if m.run != nil || m.libraryBusy || uploading {
		m.mu.Unlock()
		if uploading {
			return PS5TransferStatus{}, fmt.Errorf("已有传回任务正在进行")
		}
		return PS5TransferStatus{}, fmt.Errorf("已有读取任务正在进行")
	}
	reuse := m.session != nil && m.sessionCtx != nil && m.sessionCancel != nil &&
		m.sessionHostID == hostID && m.sessionFirmware == firmware
	var ctx context.Context
	var cancel context.CancelFunc
	var staleSession ps5DownloadSession
	var staleCancel context.CancelFunc
	if reuse {
		ctx = m.sessionCtx
		cancel = m.sessionCancel
	} else {
		if m.session != nil {
			staleSession, staleCancel = m.clearSessionLocked()
		}
		ctx, cancel = context.WithCancel(context.Background())
	}
	run := &ps5TransferRun{cancel: cancel}
	m.run = run
	m.status = PS5TransferStatus{
		State:       "preparing",
		Message:     "正在准备读取控制台用户列表",
		Host:        host,
		HostID:      hostID,
		Name:        name,
		Firmware:    firmware,
		Version:     version,
		Raw:         true,
		Operation:   "read",
		Users:       []PS5TransferUser{},
		Saves:       []PS5TransferSave{},
		OtherTitles: []PS5TransferOtherTitle{},
	}
	// Return the start snapshot even when the worker advances immediately.
	initial := m.status
	m.mu.Unlock()
	if staleSession != nil {
		staleSession.Close()
	}
	if staleCancel != nil {
		staleCancel()
	}

	cfg := ps5.TransferConfig{
		Host:          host,
		HostID:        hostID,
		Firmware:      firmware,
		Prefix:        prefix,
		ControlPort:   m.controlPort,
		DataPort:      m.dataPort,
		DiscoveryPort: m.discoveryPort,
	}
	onStage := func(stage, message string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run || run.canceled {
			return
		}
		if m.status.State != stage {
			m.logs.stage("download", stage)
		}
		m.status.State = stage
		m.status.Message = message
		m.status.Error = ""
	}
	go m.runCatalogue(ctx, run, cfg, hostID, firmware, reuse, onStage)
	return initial, nil
}

func (m *ps5TransferManager) runCatalogue(ctx context.Context, run *ps5TransferRun, cfg ps5.TransferConfig,
	hostID, firmware string, reuse bool, onStage ps5.TransferStage) {
	defer m.logs.observePanic("读取主机目录")
	fail := func(message string, err error) {
		m.mu.Lock()
		if m.run != run {
			m.mu.Unlock()
			return
		}
		m.run = nil
		staleSession, _ := m.clearSessionLocked()
		if run.canceled || errors.Is(err, context.Canceled) {
			m.status.State = transferStateCancelled
			m.logs.stage("download", "cancelled")
			m.status.Message = "读取已取消"
			m.status.Error = ""
		} else {
			m.logs.failure("download", "下载任务", err)
			m.status.State = transferStateFailed
			m.status.Message = message
			m.status.Error = err.Error()
		}
		m.mu.Unlock()
		if staleSession != nil {
			staleSession.Close()
		}
		run.cancel()
	}
	var session ps5DownloadSession
	if reuse {
		m.mu.Lock()
		session = m.session
		m.mu.Unlock()
		if session == nil {
			fail("读取控制台用户列表失败", fmt.Errorf("PS5 传输会话已关闭"))
			return
		}
	} else {
		opened, err := m.openNewSession(ctx, cfg, m.garlic.deriveKeys, onStage)
		if err != nil {
			fail("读取控制台用户列表失败", err)
			return
		}
		session = opened
		m.mu.Lock()
		if m.run != run {
			m.mu.Unlock()
			session.Close()
			return
		}
		m.session = session
		m.sessionCtx = ctx
		m.sessionCancel = run.cancel
		m.sessionHostID = hostID
		m.sessionFirmware = firmware
		m.mu.Unlock()
	}
	onStage(ps5.TransferStageReadingList, "正在读取存档目录")
	body, err := session.ReadMetadata(ctx)
	if err != nil {
		fail("读取控制台用户列表失败", err)
		return
	}
	path, saveErr := m.saveMetadata(hostID, body)
	if saveErr != nil {
		fail("读取控制台用户列表失败", fmt.Errorf("无法保存控制台存档目录：%w", saveErr))
		return
	}
	m.mu.Lock()
	if m.run == run {
		m.metadataPath = path
		m.metadataHostID = hostID
	}
	m.mu.Unlock()
	// Game-agnostic catalogue: read every valid game save from metadata.db.
	catalogue, parseErr := savemeta.Load(path, nil)
	if parseErr != nil {
		fail("读取控制台用户列表失败", parseErr)
		return
	}
	users := make([]PS5TransferUser, 0, len(catalogue.Users))
	for _, user := range catalogue.Users {
		users = append(users, PS5TransferUser{ID: user.ID, Name: user.Name, SaveCount: user.SaveCount})
	}
	saves := make([]PS5TransferSave, 0, len(catalogue.Saves))
	for _, save := range catalogue.Saves {
		saves = append(saves, PS5TransferSave{
			ID:        save.ID,
			Path:      save.Path,
			TitleID:   save.TitleID,
			TitleName: titleDisplayName(save.TitleID, save.TitleName),
			Owner:     save.Owner,
			Size:      save.Size,
		})
	}
	otherTitles := buildOtherTitles(catalogue.OtherSaves)
	m.mu.Lock()
	if m.run != run {
		m.mu.Unlock()
		return
	}
	m.run = nil
	m.logs.info("download", "存档目录已读取", fmt.Sprintf("%d 个存档", len(saves)))
	m.status.State = transferStateReady
	message := fmt.Sprintf("已读取 %d 个控制台用户、%d 个存档（全部游戏）", len(users), len(saves))
	if len(otherTitles) > 0 {
		message += fmt.Sprintf("，另识别 %d 个其他游戏", len(otherTitles))
	}
	m.status.Message = message
	m.status.Error = ""
	m.status.Users = users
	m.status.Saves = saves
	m.status.OtherTitles = otherTitles
	m.status.MetadataSaved = true
	m.mu.Unlock()
}

func (m *ps5TransferManager) openNewSession(ctx context.Context, cfg ps5.TransferConfig, derive ps5.DeriveKeys, onStage ps5.TransferStage) (ps5DownloadSession, error) {
	if m.openSession != nil {
		return m.openSession(ctx, cfg, derive, onStage)
	}
	return ps5.OpenTransferSession(ctx, cfg, derive, onStage)
}

// clearSessionLocked detaches the retained catalogue session. The caller must
// hold m.mu and is responsible for closing the session and cancelling its
// context after unlocking.
func (m *ps5TransferManager) clearSessionLocked() (ps5DownloadSession, context.CancelFunc) {
	session := m.session
	cancel := m.sessionCancel
	m.session = nil
	m.sessionCtx = nil
	m.sessionCancel = nil
	m.sessionHostID = ""
	m.sessionFirmware = ""
	return session, cancel
}

func downloadStageState(stage string) string {
	switch stage {
	case ps5.TransferStageChecking:
		return transferStateDownloadChecking
	case ps5.TransferStageConnecting:
		return transferStateDownloadConnecting
	case ps5.TransferStageNeedPower:
		return transferStateDownloadNeedPower
	default:
		return ""
	}
}

// startDownload downloads the saves of one console user. When the catalogue
// session is still open it is reused; otherwise a fresh PS5 session is opened.
func (m *ps5TransferManager) startDownload(owner, scope, titleID string) (PS5TransferStatus, error) {
	owner = strings.ToLower(strings.TrimSpace(owner))
	if owner == "" {
		return PS5TransferStatus{}, fmt.Errorf("请选择控制台用户")
	}
	m.mu.Lock()
	uploading := m.uploadRun != nil
	if m.run != nil || m.libraryBusy || uploading {
		m.mu.Unlock()
		if uploading {
			return PS5TransferStatus{}, fmt.Errorf("已有传回任务正在进行")
		}
		return PS5TransferStatus{}, fmt.Errorf("已有读取任务正在进行")
	}
	status := m.status
	if status.Host == "" || status.HostID == "" || status.Firmware == "" || len(status.Saves) == 0 {
		m.mu.Unlock()
		return PS5TransferStatus{}, fmt.Errorf("请先读取控制台用户与存档目录")
	}
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	entries, err := ps5DownloadEntries(status.Saves, owner, scope, titleID)
	if err != nil {
		m.mu.Unlock()
		return PS5TransferStatus{}, err
	}
	if _, _, ok := m.garlic.credentials(); !ok {
		m.mu.Unlock()
		return PS5TransferStatus{}, fmt.Errorf("请先在设置 → 存档服务中连接个人账号")
	}
	prefix, err := loadPS5PairingPrefix(m.dataDir, status.HostID, status.Firmware)
	if err != nil {
		m.mu.Unlock()
		return PS5TransferStatus{}, err
	}
	ownerName := owner
	for _, user := range status.Users {
		if strings.EqualFold(user.ID, owner) {
			if name := strings.TrimSpace(user.Name); name != "" {
				ownerName = name
			}
			break
		}
	}
	existingSession := m.session
	var ctx context.Context
	var cancel context.CancelFunc
	var staleSession ps5DownloadSession
	var staleCancel context.CancelFunc
	if existingSession != nil && m.sessionCtx != nil && m.sessionCancel != nil &&
		m.sessionHostID == status.HostID && m.sessionFirmware == status.Firmware {
		ctx = m.sessionCtx
		cancel = m.sessionCancel
	} else {
		if existingSession != nil {
			staleSession, staleCancel = m.clearSessionLocked()
			existingSession = nil
		}
		ctx, cancel = context.WithCancel(context.Background())
	}
	run := &ps5TransferRun{cancel: cancel}
	next := status
	next.Operation = "download"
	next.State = transferStateDownloadPreparing
	next.Message = "正在准备下载控制台存档"
	next.Error = ""
	next.Owner = owner
	next.OwnerName = ownerName
	next.DecryptScope = scope
	next.DecryptTitleID = titleID
	next.DecryptChoices = nil
	next.DecryptSlot = ""
	next.TotalImages = 0
	next.DetectedTitles = nil
	next.WorkspacePath = ""
	next.DownloadEntries = len(entries)
	next.DownloadEntriesDone = 0
	next.DownloadBytes = 0
	next.DownloadComplete = false
	next.LocalSavePath = ""
	next.DecryptPhase = ""
	next.DecryptFiles = 0
	next.DecryptFilesDone = 0
	next.DecryptBytes = 0
	next.DecryptTotalBytes = 0
	next.DecryptResultBytes = 0
	next.DecryptResultTotalBytes = 0
	m.run = run
	m.status = next
	m.mu.Unlock()
	if staleSession != nil {
		staleSession.Close()
	}
	if staleCancel != nil {
		staleCancel()
	}

	record := ps5DownloadRecord{
		DecryptScope: scope,
		Schema:       1,
		CreatedAt:    time.Now().Unix(),
		Host:         status.Host,
		HostID:       status.HostID,
		Name:         status.Name,
		Firmware:     status.Firmware,
		Version:      status.Version,
		ModuleID:     status.ModuleID,
		ModuleName:   status.ModuleName,
		Raw:          true,
		Owner:        owner,
		OwnerName:    ownerName,
		Users:        append([]PS5TransferUser(nil), status.Users...),
		Entries:      entries,
	}
	cfg := ps5.TransferConfig{
		Host:          status.Host,
		HostID:        status.HostID,
		Firmware:      status.Firmware,
		Prefix:        prefix,
		ControlPort:   m.controlPort,
		DataPort:      m.dataPort,
		DiscoveryPort: m.discoveryPort,
	}
	m.logs.info("download", "开始下载存档", logScope(scope), fmt.Sprintf("%d 个存档", len(entries)))
	go m.runDownload(ctx, run, cfg, record, existingSession)
	return m.currentStatus(), nil
}

func (m *ps5TransferManager) runDownload(ctx context.Context, run *ps5TransferRun, cfg ps5.TransferConfig,
	record ps5DownloadRecord, existingSession ps5DownloadSession) {
	defer m.logs.observePanic("下载存档")
	defer run.cancel()
	update := func(state, message string, entriesDone int, bytesDownloaded int64) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run || run.canceled {
			return
		}
		if state != "" {
			if m.status.State != state {
				m.logs.stage("download", state)
			}
			m.status.State = state
		}
		if message != "" {
			m.status.Message = message
			m.status.Error = ""
		}
		m.status.DownloadEntriesDone = entriesDone
		m.status.DownloadBytes = bytesDownloaded
	}
	fail := func(message string, err error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run {
			return
		}
		m.run = nil
		m.status.DecryptChoices = nil
		_, _ = m.clearSessionLocked()
		if run.canceled || errors.Is(err, context.Canceled) {
			m.status.State = transferStateCancelled
			m.logs.stage("download", "cancelled")
			m.status.Message = "下载已取消"
			m.status.Error = ""
		} else {
			m.logs.failure("download", "下载任务", err)
			m.status.State = transferStateFailed
			m.status.Message = message
			m.status.Error = err.Error()
		}
	}
	onStage := func(stage, message string) {
		state := downloadStageState(stage)
		if state != "" {
			update(state, message, 0, 0)
		}
	}
	session := existingSession
	if session == nil {
		opened, openErr := m.openNewSession(ctx, cfg, m.garlic.deriveKeys, onStage)
		if openErr != nil {
			fail("下载没有完成", openErr)
			return
		}
		session = opened
	}
	closeSession := sync.OnceFunc(session.Close)
	defer closeSession()
	if len(record.Users) > 0 {
		update(transferStateDownloading, "正在读取 PS5 用户注册表", 0, 0)
		for _, user := range record.Users {
			uid, parseErr := strconv.ParseUint(strings.TrimSpace(user.ID), 16, 32)
			if parseErr != nil {
				continue
			}
			registry, registryErr := session.ReadRegistry(ctx, uint32(uid))
			if registryErr != nil {
				fail("下载没有完成", fmt.Errorf("读取 PS5 用户注册表失败：%w", registryErr))
				return
			}
			if len(registry) == 0 {
				continue
			}
			record.Registries = append(record.Registries, ps5DownloadRegistry{
				UserID: user.ID,
				Hex:    hex.EncodeToString(registry),
			})
		}
	}
	dir, err := m.newDownloadDirectory(record)
	if err != nil {
		fail("下载没有完成", err)
		return
	}
	filesDir := filepath.Join(dir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		fail("下载没有完成", err)
		return
	}
	m.mu.Lock()
	metadataPath, metadataHost := m.metadataPath, m.metadataHostID
	m.mu.Unlock()
	if metadataPath != "" && strings.EqualFold(metadataHost, cfg.HostID) {
		if metadata, readErr := os.ReadFile(metadataPath); readErr == nil {
			if writeErr := os.WriteFile(filepath.Join(dir, "metadata.db"), metadata, 0o600); writeErr == nil {
				record.Metadata = "metadata.db"
			}
		}
	}
	update(transferStateDownloading, fmt.Sprintf("正在下载 0/%d 个存档", len(record.Entries)), 0, 0)
	var bytesDownloaded int64
	for index, entry := range record.Entries {
		if err := ctx.Err(); err != nil {
			fail("下载没有完成", err)
			return
		}
		update("", fmt.Sprintf("正在下载 %s（%d/%d）", entry.TitleID, index+1, len(record.Entries)), index, bytesDownloaded)
		lastReport := time.Now()
		result, err := session.DownloadEntry(ctx, entry.ID, entry.Path, filesDir, func(received, total int64) {
			if received < total && time.Since(lastReport) < 200*time.Millisecond {
				return
			}
			lastReport = time.Now()
			update("", fmt.Sprintf("正在下载 %s（%d/%d）", entry.TitleID, index+1, len(record.Entries)), index, bytesDownloaded+received)
		})
		if err != nil {
			fail("下载没有完成", fmt.Errorf("下载存档 %s 失败：%w", entry.TitleID, err))
			return
		}
		for _, file := range result.Files {
			relative, relErr := filepath.Rel(dir, file.LocalPath)
			if relErr != nil {
				fail("下载没有完成", relErr)
				return
			}
			record.Files = append(record.Files, ps5DownloadFileRecord{
				EntryID:    entry.ID,
				RemotePath: file.Path,
				Local:      filepath.ToSlash(relative),
				Size:       file.Size,
				SHA256:     file.SHA256,
				Header:     hex.EncodeToString(file.Header),
				Image:      file.Image,
			})
			bytesDownloaded += file.Size
		}
		if len(result.FinalHeader) > 0 {
			record.FinalHeaders = append(record.FinalHeaders, ps5DownloadFinalHeader{
				EntryID: entry.ID,
				Header:  hex.EncodeToString(result.FinalHeader),
			})
		}
		update("", "", index+1, bytesDownloaded)
	}
	_ = session.Finish(ctx)
	closeSession()
	m.mu.Lock()
	if m.run == run {
		_, _ = m.clearSessionLocked()
	}
	m.mu.Unlock()
	if err := record.writeManifest(dir); err != nil {
		fail("下载没有完成", err)
		return
	}
	images, err := m.selectDecryptImages(ctx, run, &record)
	if err != nil {
		fail("解密没有完成", err)
		return
	}
	if record.SelectedImage != "" {
		if err := record.writeManifest(dir); err != nil {
			fail("无法记录所选存档槽", err)
			return
		}
	}
	if err := ctx.Err(); err != nil {
		fail("解密已取消", err)
		return
	}
	reportDecrypt := func(progress garlicFileJobProgress) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run || run.canceled {
			return
		}
		m.status.DecryptPhase = progress.Phase
		m.status.Message = serviceProgressMessage(progress)
		m.status.DecryptFiles = progress.FilesTotal
		m.status.DecryptFilesDone = progress.FilesDone
		m.status.DecryptBytes = progress.UploadedBytes
		m.status.DecryptTotalBytes = progress.UploadTotalBytes
		m.status.DecryptResultBytes = progress.DownloadedBytes
		m.status.DecryptResultTotalBytes = progress.DownloadTotalBytes
	}
	decryptResult, sourceNames, originalNames, err := m.decryptImages(ctx, dir, images, func(message string) {
		update(transferStateDecrypting, message, len(record.Entries), bytesDownloaded)
	}, reportDecrypt)
	if err != nil {
		fail("解密没有完成", err)
		return
	}
	titleID := ""
	if len(record.Entries) > 0 {
		titleID = record.Entries[0].TitleID
	}
	packPath := filepath.Join(dir, "local", "imported.zip")
	rawDownload := record.Raw || strings.TrimSpace(record.ModuleID) == ""
	var (
		importResult gamemodule.PS5ImportPackResult
		workspace    RawWorkspaceManifest
		detected     []PS5TransferTitle
		importDir    = packPath
		message      = "存档已解密并导入，可在编辑器中打开"
	)
	if rawDownload {
		update(transferStateImporting, "正在为已解密的存档生成工作区", len(record.Entries), bytesDownloaded)
		workspace, err = m.importRawDownload(dir, packPath, decryptResult, sourceNames, originalNames, record)
		if err != nil {
			fail("导入没有完成", err)
			return
		}
		detected = rawTitlesForStatus(workspace)
		record.Raw = true
		record.Workspace = filepath.ToSlash(rawWorkspaceRel)
		record.DetectedTitles = detected
		if err := record.writeManifest(dir); err != nil {
			fail("导入没有完成", err)
			return
		}
		importDir = workspace.WorkspaceDir
		message = fmt.Sprintf("存档已解密为 Raw 工作区（%d 个镜像、%d 个游戏），可外部修改后传回 PS5", len(workspace.Images), len(workspace.Titles))
	} else {
		update(transferStateImporting, "正在导入解密后的存档", len(record.Entries), bytesDownloaded)
		importResult, err = m.importDecryptedPack(decryptResult, packPath, sourceNames, originalNames, record.ModuleID, titleID)
		if err != nil {
			fail("导入没有完成", err)
			return
		}
		if err := m.validateImportedPack(packPath, record.ModuleID, titleID); err != nil {
			fail("导入校验没有完成", err)
			return
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run != run {
		return
	}
	m.run = nil
	_, _ = m.clearSessionLocked()
	if run.canceled {
		m.status.State = transferStateCancelled
		m.logs.stage("download", "cancelled")
		m.status.Message = "下载已取消"
		m.status.Error = ""
		return
	}
	m.logs.info("download", "下载与工作区导入完成", fmt.Sprintf("%d 个存档 · %d bytes", len(record.Entries), bytesDownloaded))
	m.lastDownloadDir = dir
	m.status.State = transferStateImported
	m.status.Message = message
	if importResult.Notice != "" {
		m.status.Message = fmt.Sprintf("%s（%s）", message, importResult.Notice)
	}
	m.status.Error = ""
	m.status.DownloadEntriesDone = len(record.Entries)
	m.status.DownloadBytes = bytesDownloaded
	m.status.DownloadComplete = true
	m.status.LocalSavePath = importDir
	m.status.WorkspacePath = importDir
	m.status.Raw = rawDownload
	m.status.DetectedTitles = detected
}

// decryptImages shares the exact provider, upload mapping and result layout
// between a live console download and an explicit save-library request.
func (m *ps5TransferManager) decryptImages(ctx context.Context, dir string, images []ps5DownloadFileRecord, reportStage func(string), reportDecrypt func(garlicFileJobProgress)) (logPath string, logSources, logOriginals []string, logErr error) {
	defer m.logs.operation("decrypt", "解密存档镜像", fmt.Sprintf("%d 个镜像", len(images)))(&logErr)
	priorPhase := ""
	report := func(p garlicFileJobProgress) {
		if p.Phase != priorPhase {
			if label := map[string]string{"uploading": "上传待解密文件", "processing": "等待解密处理", "downloading": "下载解密结果"}[p.Phase]; label != "" {
				m.logs.info("decrypt", label, fmt.Sprintf("%d 个文件", p.FilesTotal))
			}
			priorPhase = p.Phase
		}
		if reportDecrypt != nil {
			reportDecrypt(p)
		}
	}
	uploads, sourceNames, originalNames, err := buildDecryptImageUploads(dir, images)
	if err != nil {
		return "", nil, nil, err
	}
	encryptedArchive := filepath.Join(dir, "encrypted-save.zip")
	if reportStage != nil {
		reportStage(fmt.Sprintf("正在打包 %d 个存档镜像", len(uploads)))
	}
	if _, err := buildEncryptedImageArchive(encryptedArchive, uploads); err != nil {
		return "", nil, nil, err
	}
	decryptFiles := []garlicJobFile{{Name: filepath.Base(encryptedArchive), Path: encryptedArchive}}
	decryptDir := filepath.Join(dir, "decrypted")
	if err := os.MkdirAll(decryptDir, 0o700); err != nil {
		return "", nil, nil, err
	}
	decryptResult := filepath.Join(decryptDir, "batch-v1.zip")
	if reportStage != nil {
		reportStage(fmt.Sprintf("正在解密 1 个 ZIP（包含 %d 个存档镜像）", len(uploads)))
	}
	if err := m.runDecryptJob(ctx, decryptFiles, decryptResult, report); err != nil {
		return "", nil, nil, err
	}
	mapping, err := json.MarshalIndent(map[string]any{
		"sourceNames":   sourceNames,
		"originalNames": originalNames,
		"archive":       filepath.Base(encryptedArchive),
	}, "", "  ")
	if err != nil {
		return "", nil, nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "decrypt.json"), mapping, 0o600); err != nil {
		return "", nil, nil, err
	}
	return decryptResult, sourceNames, originalNames, nil
}

func (m *ps5TransferManager) runDecryptJob(ctx context.Context, files []garlicJobFile, resultPath string, progress func(garlicFileJobProgress)) error {
	if m.decryptJob != nil {
		return m.decryptJob(ctx, files, resultPath, progress)
	}
	return m.garlic.decryptSavesWithProgress(ctx, files, resultPath, progress)
}

// importDecryptedPack lets the owning module turn the decrypted console batch
// into its editable pack. Game-specific byte handling stays inside the
// module's PS5 adapter; the host only orchestrates the transfer.
func (m *ps5TransferManager) importDecryptedPack(batchPath, outputPath string, sourceNames, originalNames []string, moduleID, titleID string) (gamemodule.PS5ImportPackResult, error) {
	if m.importBatch != nil {
		return gamemodule.PS5ImportPackResult{}, m.importBatch(batchPath, outputPath, sourceNames, originalNames)
	}
	adapter, err := m.resolvePS5SaveAdapter(moduleID, titleID)
	if err != nil {
		return gamemodule.PS5ImportPackResult{}, err
	}
	return adapter.BuildImportPack(gamemodule.PS5ImportPackRequest{
		BatchPath:     batchPath,
		OutputPath:    outputPath,
		SourceNames:   sourceNames,
		OriginalNames: originalNames,
	})
}

func (m *ps5TransferManager) newDownloadDirectory(record ps5DownloadRecord) (string, error) {
	root, err := m.effectiveBackupRoot()
	if err != nil {
		return "", err
	}
	owner := safePS5BackupSegment(strings.ToLower(strings.TrimSpace(record.Owner)), "unknown-user")
	title := ""
	for _, entry := range record.Entries {
		if titleID := strings.ToUpper(strings.TrimSpace(entry.TitleID)); titleID != "" {
			title = titleID
			break
		}
	}
	title = safePS5BackupSegment(title, "unknown-title")
	// The configured root is the shared saves directory (for example
	// Documents\xcsave\save); PS5 downloads live under its ps5/ subdirectory.
	base := filepath.Join(root, "ps5", owner, title)
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", fmt.Errorf("无法创建 PS5 备份目录：%w", err)
	}
	stamp := time.Now().Format("20060102-150405")
	for attempt := 1; attempt < 1000; attempt++ {
		name := stamp
		if attempt > 1 {
			name = fmt.Sprintf("%s-%d", stamp, attempt)
		}
		dir := filepath.Join(base, name)
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) {
			return "", fmt.Errorf("无法创建 PS5 备份目录：%w", err)
		}
	}
	return "", fmt.Errorf("无法为本次下载生成唯一的备份时间戳目录")
}

func titleDisplayName(titleID, stored string) string {
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	stored = strings.TrimSpace(stored)
	if stored != "" && !strings.EqualFold(stored, titleID) {
		return stored
	}
	if title, ok := pstitle.Lookup(titleID); ok {
		if name := strings.TrimSpace(title.Name); name != "" {
			return name
		}
	}
	return stored
}

func buildOtherTitles(entries []savemeta.SaveEntry) []PS5TransferOtherTitle {
	counts := make(map[string]int)
	storedNames := make(map[string]string)
	for _, entry := range entries {
		titleID := strings.ToUpper(strings.TrimSpace(entry.TitleID))
		if titleID == "" {
			continue
		}
		counts[titleID]++
		if storedNames[titleID] == "" {
			stored := strings.TrimSpace(entry.TitleName)
			if stored != "" && !strings.EqualFold(stored, titleID) {
				storedNames[titleID] = stored
			}
		}
	}
	titles := make([]PS5TransferOtherTitle, 0, len(counts))
	for titleID, count := range counts {
		info, known := pstitle.Lookup(titleID)
		name := storedNames[titleID]
		if name == "" && known {
			name = strings.TrimSpace(info.Name)
		}
		if name == "" {
			name = titleID
		}
		item := PS5TransferOtherTitle{
			TitleID:   titleID,
			Name:      name,
			SaveCount: count,
		}
		if known {
			item.Region = info.Region
			item.Platform = info.Platform
		}
		titles = append(titles, item)
	}
	sort.Slice(titles, func(i, j int) bool {
		if titles[i].SaveCount != titles[j].SaveCount {
			return titles[i].SaveCount > titles[j].SaveCount
		}
		left := strings.ToLower(titles[i].Name)
		right := strings.ToLower(titles[j].Name)
		if left != right {
			return left < right
		}
		return titles[i].TitleID < titles[j].TitleID
	})
	return titles
}

func (m *ps5TransferManager) readModule() (gamemodule.Manifest, string, []string, error) {
	if m.moduleManifest == nil {
		return gamemodule.Manifest{}, "", nil, fmt.Errorf("当前游戏模块不可用")
	}
	manifest, err := m.moduleManifest()
	if err != nil {
		return gamemodule.Manifest{}, "", nil, err
	}
	supportsPS5 := false
	for _, platform := range manifest.Platforms {
		if platform == gamemodule.PlatformPS5 {
			supportsPS5 = true
			break
		}
	}
	name := strings.TrimSpace(manifest.Name.Zh)
	if name == "" {
		name = strings.TrimSpace(manifest.Name.En)
	}
	if name == "" {
		name = manifest.ID
	}
	if !supportsPS5 {
		return gamemodule.Manifest{}, "", nil, fmt.Errorf("当前游戏模块 %s 不支持 PS5 存档", name)
	}
	titleIDs := make([]string, 0, len(manifest.TitleIDs))
	seen := make(map[string]struct{}, len(manifest.TitleIDs))
	for _, raw := range manifest.TitleIDs {
		titleID := strings.ToUpper(strings.TrimSpace(raw))
		if titleID == "" {
			continue
		}
		if _, exists := seen[titleID]; exists {
			continue
		}
		seen[titleID] = struct{}{}
		titleIDs = append(titleIDs, titleID)
	}
	if len(titleIDs) == 0 {
		return gamemodule.Manifest{}, "", nil, fmt.Errorf("当前游戏模块 %s 没有配置 Title ID，无法识别存档", name)
	}
	return manifest, name, titleIDs, nil
}

func (m *ps5TransferManager) cancel() PS5TransferStatus {
	m.mu.Lock()
	if m.run == nil {
		status := m.status
		m.mu.Unlock()
		return status
	}
	m.run.canceled = true
	m.logs.stage("download", transferStateCancelling)
	m.status.State = transferStateCancelling
	if m.status.Operation == "download" {
		m.status.Message = "正在取消下载"
	} else {
		m.status.Message = "正在取消读取"
	}
	run := m.run
	m.mu.Unlock()
	run.cancel()
	return m.currentStatus()
}

func (m *ps5TransferManager) saveMetadata(hostID string, body []byte) (string, error) {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	dir := filepath.Join(ps5ConsoleDirectory(m.dataDir, hostID), "sessions",
		fmt.Sprintf("%d-%s", time.Now().UnixMilli(), hex.EncodeToString(suffix)))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "metadata.db")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func loadPS5PairingPrefix(dataDir, hostID, firmware string) ([32]byte, error) {
	var prefix [32]byte
	path := ps5PairingPrefixPath(dataDir, hostID, firmware)
	information, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return prefix, fmt.Errorf("请先完成这台 PS5 的配对")
		}
		return prefix, fmt.Errorf("读取配对信息失败：%v", err)
	}
	if len(information) != len(prefix) {
		return prefix, fmt.Errorf("配对信息损坏，请重新配对")
	}
	copy(prefix[:], information)
	return prefix, nil
}

/* ---------- Wails service methods ---------- */

func (d *Desktop) StartPS5Transfer(host, hostID, firmware, version, name string) (PS5TransferStatus, error) {
	return d.ps5transfer.start(host, hostID, firmware, version, name)
}

func (d *Desktop) StartPS5Download(owner, scope, titleID string) (logResult PS5TransferStatus, logErr error) {
	defer func() { d.logs.failure("download", "启动存档下载", logErr) }()
	if d.accountAuthorization() == "" {
		return PS5TransferStatus{}, fmt.Errorf("下载存档前请先登录 xcsave")
	}
	return d.ps5transfer.startDownload(owner, scope, titleID)
}

func (d *Desktop) StartPS5DirectImport(workspacePath, owner string) (logResult PS5TransferStatus, logErr error) {
	defer func() { d.logs.failure("download", "直接导入到 PS5", logErr) }()
	return d.ps5transfer.startDirectImport(workspacePath, owner)
}

func (d *Desktop) PS5TransferStatus() PS5TransferStatus {
	return d.ps5transfer.currentStatus()
}

func (d *Desktop) CancelPS5Transfer() PS5TransferStatus {
	return d.ps5transfer.cancel()
}
