package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"xcsave/modulehub"
)

type ModuleTransferStatus struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	ModuleID     string `json:"moduleId,omitempty"`
	Version      string `json:"version"`
	State        string `json:"state"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
	BytesDone    int64  `json:"bytesDone"`
	BytesTotal   int64  `json:"bytesTotal"`
	Path         string `json:"path,omitempty"`
	ArtifactType string `json:"artifactType,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}
type moduleTransferManager struct {
	logs   *clientLog
	source string
	mu     sync.Mutex
	active bool
	cancel context.CancelFunc
	status ModuleTransferStatus
}

func (d *Desktop) moduleTransfers() *moduleTransferManager {
	d.storeMu.Lock()
	defer d.storeMu.Unlock()
	if d.store == nil {
		d.store = &moduleTransferManager{status: ModuleTransferStatus{State: "idle"}}
	}
	return d.store
}
func (d *Desktop) ModuleTransferStatus() ModuleTransferStatus {
	m := d.moduleTransfers()
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}
func (d *Desktop) CancelModuleTransfer() ModuleTransferStatus {
	m := d.moduleTransfers()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active && m.cancel != nil {
		m.cancel()
		m.logs.stage(m.source, "cancelling")
		m.status.State = "cancelling"
		m.status.Message = "正在取消下载"
	}
	return m.status
}
func (d *Desktop) beginModuleTransfer(kind, id string, release modulehub.Release, task func(context.Context, string, *moduleTransferManager) error) (ModuleTransferStatus, error) {
	m := d.moduleTransfers()
	m.mu.Lock()
	if m.active {
		m.mu.Unlock()
		return ModuleTransferStatus{}, fmt.Errorf("已有模块或软件更新下载正在进行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	jobID := fmt.Sprintf("%d", time.Now().UnixNano())
	m.active = true
	m.cancel = cancel
	m.status = ModuleTransferStatus{ID: jobID, Kind: kind, ModuleID: id, Version: release.Version, State: "downloading", Message: "正在下载", BytesTotal: release.Size, ArtifactType: release.ArtifactType, SHA256: release.SHA256}
	m.logs = d.logs
	m.source = "module"
	action := "安装模块"
	if kind == "app" {
		m.source = "update"
		action = "下载软件更新"
	}
	d.logs.info(m.source, "开始"+action, fmt.Sprintf("%d bytes", release.Size))
	initial := m.status
	m.mu.Unlock()
	go func() {
		defer cancel()
		defer d.logs.observePanic("下载与安装任务")
		err := task(ctx, jobID, m)
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil {
			if ctx.Err() != nil {
				d.logs.failure(m.source, action, ctx.Err())
			} else {
				d.logs.failure(m.source, action, err)
			}
		} else {
			d.logs.info(m.source, action+"完成")
		}
		m.active = false
		m.cancel = nil
		if err != nil {
			m.status.Error = err.Error()
			m.status.State = "failed"
			m.status.Message = "操作没有完成"
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				m.status.State = "cancelled"
				m.status.Message = "下载已取消"
				m.status.Error = ""
			}
		} else {
			m.status.State = "complete"
			if kind == "module" {
				m.status.Message = "模块已安装"
			} else {
				m.status.Message = "更新包已下载并验证"
			}
		}
	}()
	return initial, nil
}
func (m *moduleTransferManager) update(state, message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state != m.status.State {
		m.logs.stage(m.source, state)
	}
	m.status.State = state
	m.status.Message = message
}
func (m *moduleTransferManager) progress(done, total int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status.BytesDone = done
	if total > 0 {
		m.status.BytesTotal = total
	}
}
func (d *Desktop) StartModuleInstall(id, version string) (logResult ModuleTransferStatus, logErr error) {
	defer func() { d.logs.failure("module", "准备安装模块", logErr) }()
	if modulehub.MobileHost(runtime.GOOS) {
		return ModuleTransferStatus{}, fmt.Errorf("手机原生模块随客户端发布，请通过应用更新获取")
	}
	auth := d.accountAuthorization()
	if auth == "" {
		return ModuleTransferStatus{}, errors.New("下载模块前请先登录 xcsave")
	}
	if p, e := getModulePrefs(id); e != nil {
		return ModuleTransferStatus{}, e
	} else if p.Pinned {
		return ModuleTransferStatus{}, errors.New("请先在模块管理中解锁此版本")
	}
	base := d.ModuleStoreSettings().URL
	if base != d.account.baseURL {
		return ModuleTransferStatus{}, errors.New("模块服务与账号服务地址不一致")
	}
	entries, e := d.availableModules(context.Background(), base)
	if e != nil {
		return ModuleTransferStatus{}, e
	}
	var chosen *StoreModule
	for _, item := range entries {
		if item.ID == id && item.Release.Version == version {
			copy := item
			chosen = &copy
			break
		}
	}
	if chosen == nil {
		return ModuleTransferStatus{}, fmt.Errorf("找不到指定版本的模块，请刷新模块目录")
	}
	if chosen.CompatibilityError != "" {
		return ModuleTransferStatus{}, fmt.Errorf("%s", chosen.CompatibilityError)
	}
	for _, item := range d.ModuleCatalog() {
		if item.ID == id && item.Running {
			return ModuleTransferStatus{}, fmt.Errorf("请先保存并停止这个编辑器，再安装或更新")
		}
		if item.ID == id && item.Kind == "builtin" {
			return ModuleTransferStatus{}, fmt.Errorf("模块 ID 与内置编辑器冲突")
		}
	}
	downloadURL, downloadAuth := chosen.Release.DownloadURL, auth
	return d.beginModuleTransfer("module", id, chosen.Release, func(ctx context.Context, jobID string, m *moduleTransferManager) error {
		root, e := filepath.Abs(externalModulesRoot())
		if e != nil {
			return e
		}
		if e = os.MkdirAll(root, 0700); e != nil {
			return e
		}
		stage, e := os.MkdirTemp(root, ".install-")
		if e != nil {
			return e
		}
		defer func() {
			if modulehub.Within(root, stage) == nil {
				_ = os.RemoveAll(stage)
			}
		}()
		archive := filepath.Join(stage, "package.zip")
		hash, size, e := modulehub.Download(ctx, downloadURL, archive, modulehub.FetchOptions{AllowHTTP: strings.HasPrefix(base, "http://") && downloadAuth != "", PublicOnly: downloadAuth == "", Limit: modulehub.MaxPackageBytes, Progress: m.progress, Authorization: downloadAuth})
		if errors.Is(e, modulehub.ErrSignInRequired) {
			d.expireAuthorization(auth)
		}
		if e != nil {
			return e
		}
		m.update("verifying", "正在验证安装包")
		if hash != chosen.Release.SHA256 || size != chosen.Release.Size {
			return fmt.Errorf("安装包哈希或大小不匹配，已拒绝安装")
		}
		info, e := modulehub.InspectPackage(archive)
		if e != nil {
			return e
		}
		if info.Manifest.ID != id || info.Manifest.Version != version {
			return fmt.Errorf("安装包的模块 ID 或版本与目录不一致")
		}
		if info.Manifest.Entry.Type != "external" {
			return fmt.Errorf("请安装当前系统的原生模块运行包")
		}
		if e = checkModuleHostVersion(info.Manifest.MinHostVersion); e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.update("installing", "正在安装编辑器")
		content := filepath.Join(stage, "content")
		if e = modulehub.Within(root, content); e != nil {
			return e
		}
		if e = modulehub.ExtractPackage(archive, content, info); e != nil {
			return e
		}
		if e = writeStoreJSON(filepath.Join(content, ".xcsave-install.json"), map[string]any{"source": base, "sha256": hash, "installedAt": time.Now().Unix(), "authors": info.Manifest.Authors}); e != nil {
			return e
		}
		rt := d.externalRuntime()
		rt.operations.Lock()
		defer rt.operations.Unlock()
		rt.mu.Lock()
		running := rt.running[id] != nil
		rt.mu.Unlock()
		if running {
			return fmt.Errorf("编辑器已在下载期间启动，请保存并停止后重试")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return switchModule(root, id, content)
	})
}
func (d *Desktop) StartAppUpdateDownload(version string) (ModuleTransferStatus, error) {
	return d.StartChannelDownload(version, "stable")
}
func (d *Desktop) StartChannelDownload(version, channel string) (logResult ModuleTransferStatus, logErr error) {
	defer func() { d.logs.failure("update", "准备下载更新", logErr) }()
	if runtime.GOOS == "ios" {
		return ModuleTransferStatus{}, fmt.Errorf("请通过 App Store 或 TestFlight 更新 iOS 应用")
	}
	update, e := d.CheckUpdateChannel(channel)
	if e != nil {
		return ModuleTransferStatus{}, e
	}
	if !update.Available || update.Release == nil || update.Release.Version != version {
		return ModuleTransferStatus{}, fmt.Errorf("更新版本已变化，请重新检查")
	}
	release := *update.Release
	return d.beginModuleTransfer("app", "", release, func(ctx context.Context, jobID string, m *moduleTransferManager) error {
		root := filepath.Join(accountDataDir(), "updates")
		if e := os.MkdirAll(root, 0700); e != nil {
			return e
		}
		extension := ".bin"
		if runtime.GOOS == "windows" {
			extension = ".exe"
		}
		filename := filepath.Join(root, "xcsave-"+release.Version+"-"+jobID+extension)
		m.update("downloading", "正在选择更新线路并下载安装包")
		var hash string
		var size int64
		var e error
		if d.storeOverride != "" {
			hash, size, e = modulehub.Download(ctx, release.DownloadURL, filename, modulehub.FetchOptions{AllowHTTP: strings.HasPrefix(d.updateOrigin(), "http://"), Progress: m.progress})
		} else {
			hash, size, e = modulehub.DownloadClientUpdate(ctx, release, filename, m.progress)
		}
		if e != nil {
			return e
		}
		if hash != release.SHA256 || size != release.Size {
			_ = os.Remove(filename)
			return fmt.Errorf("更新包校验失败，文件已删除")
		}
		if ctx.Err() != nil {
			_ = os.Remove(filename)
			return ctx.Err()
		}
		if runtime.GOOS == "darwin" {
			// The API provides an opaque download URL. Let Finder handle
			// only a known package format after the normal integrity check.
			ext, err := macUpdateExtension(filename)
			if err != nil {
				_ = os.Remove(filename)
				return err
			}
			target := strings.TrimSuffix(filename, extension) + ext
			if err := os.Rename(filename, target); err != nil {
				_ = os.Remove(filename)
				return err
			}
			filename = target
		}
		m.mu.Lock()
		m.status.Path = filename
		m.status.SHA256 = hash
		m.mu.Unlock()
		return nil
	})
}
func (d *Desktop) OpenDownloadedUpdateFolder() error {
	status := d.ModuleTransferStatus()
	if status.Kind != "app" || status.State != "complete" || status.Path == "" {
		return fmt.Errorf("更新包尚未下载完成")
	}
	if e := modulehub.Within(filepath.Join(accountDataDir(), "updates"), status.Path); e != nil {
		return e
	}
	if runtime.GOOS == "darwin" {
		digest, _, err := modulehub.HashFile(status.Path)
		if err != nil || digest != status.SHA256 {
			return fmt.Errorf("更新包已变化，请重新下载")
		}
		return exec.Command("/usr/bin/open", "-R", status.Path).Run()
	}
	return openFolderPath(filepath.Dir(status.Path))
}
func (d *Desktop) InstallDownloadedUpdate() (logErr error) {
	defer d.logs.operation("update", "启动安装程序")(&logErr)
	status := d.ModuleTransferStatus()
	if runtime.GOOS != "windows" || status.Kind != "app" || status.State != "complete" || status.ArtifactType != "installer" {
		return fmt.Errorf("当前没有已验证的 Windows 安装包")
	}
	if e := modulehub.Within(filepath.Join(accountDataDir(), "updates"), status.Path); e != nil {
		return e
	}
	hash, _, e := modulehub.HashFile(status.Path)
	if e != nil || hash != status.SHA256 {
		return fmt.Errorf("更新包已变化，请重新下载")
	}
	rt := d.externalRuntime()
	rt.mu.Lock()
	busy := len(rt.running) > 0
	rt.mu.Unlock()
	d.ps5transfer.mu.Lock()
	busy = busy || d.ps5transfer.run != nil || d.ps5transfer.uploadRun != nil
	d.ps5transfer.mu.Unlock()
	if busy {
		return fmt.Errorf("请先保存并停止编辑器，等待 PS5 传输结束后再安装")
	}
	if e = exec.Command(status.Path).Start(); e != nil {
		return e
	}
	d.ExitShell()
	return nil
}
