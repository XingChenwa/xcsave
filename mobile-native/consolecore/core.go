package consolecore

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"xcsavebeta/ps5"
	"xcsavebeta/savemeta"
)

var active = &coordinator{status: emptyStatus(), previews: map[string]preparedPreview{}}
var hexID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var hostID = regexp.MustCompile(`(?i)^[a-f0-9]{12}$`)
var firmwareID = regexp.MustCompile(`(?i)^[a-f0-9]{8}$`)
var userID = regexp.MustCompile(`^[a-f0-9]{8}$`)
var titleID = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}$`)
var imageLeaf = regexp.MustCompile(`^sdimg_[A-Za-z0-9_.-]{1,114}$`)
var digestID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func emptyStatus() Status {
	return Status{State: "idle", Consoles: []Console{}, Users: []User{}, Entries: []Entry{}, Backups: []Backup{}}
}
func SetService(service Service) { active.mu.Lock(); active.service = service; active.mu.Unlock() }

func envelope(data any, status int, err error) string {
	value := map[string]any{"ok": err == nil, "status": status}
	if err != nil {
		value["error"] = err.Error()
	} else {
		value["data"] = data
	}
	raw, e := json.Marshal(value)
	if e != nil {
		return `{"ok":false,"status":500,"error":"无法编码主机操作结果"}`
	}
	return string(raw)
}

func Request(payload string) (output string) {
	defer func() {
		if recover() != nil {
			output = envelope(nil, 500, errors.New("主机操作没有完成，请重试"))
		}
	}()
	if len(payload) > 1<<20 {
		return envelope(nil, 413, errors.New("请求过大"))
	}
	var q request
	if err := json.Unmarshal([]byte(payload), &q); err != nil {
		return envelope(nil, 400, errors.New("主机请求格式无效"))
	}
	c := active
	c.operations.Lock()
	defer c.operations.Unlock()
	var result any
	var err error
	switch q.Op {
	case "console.configure":
		result, err = c.configure(q.DataDir, q.LocalPorts)
	case "console.status":
		result = c.snapshot()
	case "console.network":
		result, err = c.setNetwork(q.NetworkProfile)
	case "console.cancel":
		c.stopIfRunning(true)
		result = c.snapshot()
	case "console.close":
		c.stop(true)
		result = c.snapshot()
	case "console.discover":
		result, err = c.start("discovering", "正在搜索同一网络的 PS5", func(ctx context.Context, id string) error { return c.discover(ctx, id, q) })
	case "console.pair":
		result, err = c.start("pairing", "正在准备配对", func(ctx context.Context, id string) error { return c.pair(ctx, id, q.Console) })
	case "console.catalog":
		result, err = c.start("connecting", "正在连接主机读取目录", func(ctx context.Context, id string) error { return c.catalog(ctx, id, q.Console) })
	case "console.download":
		result, err = c.start("downloading", "正在下载选定工作副本", func(ctx context.Context, id string) error { return c.download(ctx, id, q) })
	case "console.backups":
		result, err = c.listBackups()
	case "console.legacyBackups":
		result, err = c.legacyBackups()
	case "console.exportLegacyBackup":
		result, err = c.start("exporting_legacy", "正在复制旧版主机备份归档", func(ctx context.Context, id string) error { return c.exportLegacyBackup(ctx, id, q.BackupID) })
	case "console.preview":
		result, err = c.preview(q.BackupID)
	case "console.return":
		result, err = c.start("preparing_return", "正在校验确认后的传回副本", func(ctx context.Context, id string) error { return c.returnBackup(ctx, id, q) })
	case "console.retryReceipts":
		result, err = c.start("settling", "正在重试主机已确认的回执", c.retryReceipts)
	case "console.abandonReturn":
		result, err = c.start("settling", "正在放弃尚未确认的服务预占", func(ctx context.Context, id string) error { return c.abandonReturn(ctx, id, q.BackupID) })
	default:
		err = errors.New("不支持的主机操作")
	}
	code := 200
	if err != nil {
		code = 400
	}
	return envelope(result, code, err)
}

func (c *coordinator) snapshot() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	copy := c.status
	copy.Consoles = append([]Console{}, copy.Consoles...)
	copy.Users = append([]User{}, copy.Users...)
	copy.Entries = append([]Entry{}, copy.Entries...)
	copy.Backups = append([]Backup{}, copy.Backups...)
	copy.NetworkProfile = copy.NetworkProfile.Snapshot()
	if copy.DiscoveryDiagnostics != nil {
		diagnostics := copy.DiscoveryDiagnostics.Snapshot()
		copy.DiscoveryDiagnostics = &diagnostics
	}
	return copy
}
func (c *coordinator) update(id, state, message string, progress *Progress) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.OperationID != id {
		return
	}
	if state != "" {
		c.status.State = state
	}
	if message != "" {
		c.status.Message = message
	}
	if progress != nil {
		c.status.Progress = *progress
	}
}
func (c *coordinator) configure(directory string, configuredPorts ...LocalPorts) (Status, error) {
	ports := LocalPorts{}
	if len(configuredPorts) > 0 {
		ports = configuredPorts[0]
	}
	seen := map[int]bool{}
	for _, port := range []int{ports.LocalControlPort, ports.LocalDataPort, ports.LocalDiscoveryPort} {
		if port < 0 || port > 65535 || port != 0 && seen[port] {
			return c.snapshot(), errors.New("本机监听端口无效或重复")
		}
		if port != 0 {
			seen[port] = true
		}
	}
	if !filepath.IsAbs(directory) {
		return c.snapshot(), errors.New("主机资料目录必须为应用私有绝对路径")
	}
	c.mu.Lock()
	busy := c.status.Busy || c.workerID != ""
	c.mu.Unlock()
	if busy {
		return c.snapshot(), errors.New("请先完成或取消当前主机任务")
	}
	// iOS exposes its private container under /var, an OS alias for /private/var.
	// Canonicalize the native-granted root once, then reject links inside it.
	if err := os.MkdirAll(filepath.Clean(directory), 0700); err != nil {
		return c.snapshot(), err
	}
	canonical, err := filepath.EvalSymlinks(filepath.Clean(directory))
	if err != nil {
		return c.snapshot(), err
	}
	root := filepath.Join(canonical, "console")
	if err := ensureDirectory(root); err != nil {
		return c.snapshot(), err
	}
	c.stop(true)
	c.mu.Lock()
	c.root = root
	c.localPorts = ports
	c.network = ps5.NetworkProfile{}
	c.status = emptyStatus()
	c.status.LocalPorts = ports
	c.previews = map[string]preparedPreview{}
	c.mu.Unlock()
	backups, err := c.listBackups()
	if err != nil {
		return c.snapshot(), err
	}
	c.mu.Lock()
	c.status.Backups = backups
	c.mu.Unlock()
	return c.snapshot(), nil
}
func (c *coordinator) start(state, message string, work func(context.Context, string) error) (Status, error) {
	c.mu.Lock()
	if c.root == "" {
		c.mu.Unlock()
		return c.snapshot(), errors.New("请先初始化主机资料目录")
	}
	if c.status.Busy || c.workerID != "" {
		c.mu.Unlock()
		return c.snapshot(), errors.New("已有主机任务运行，请先完成或取消")
	}
	id := randomID()
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.workerID = id
	c.status.OperationID = id
	c.status.Busy = true
	c.status.State = state
	c.status.Message = message
	c.status.Error = ""
	c.status.Progress = Progress{}
	if state == "discovering" {
		c.status.DiscoveryDiagnostics = nil
	}
	c.status.ExportPath = ""
	c.status.ExportName = ""
	c.mu.Unlock()
	go func() {
		var err error
		func() {
			defer func() {
				if recover() != nil {
					err = errors.New("主机任务意外中断，请重新连接后重试")
				}
			}()
			err = work(ctx, id)
		}()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.workerID == id {
			c.workerID = ""
		}
		if c.status.OperationID != id {
			return
		}
		c.status.Busy = false
		if ctx.Err() != nil {
			c.status.State = "cancelled"
			c.status.Message = "主机任务已取消"
			c.status.Error = ""
		} else if err != nil {
			c.status.State = "failed"
			c.status.Message = "主机任务没有完成"
			c.status.Error = err.Error()
		}
		// Catalog's channels deliberately keep their own context alive until the
		// chosen download or explicit close, instead of rebooting after a list.
		if c.session == nil {
			cancel()
		}
	}()
	return c.snapshot(), nil
}
func (c *coordinator) stop(closeSession bool) {
	c.stopWhen(closeSession, false)
}

func (c *coordinator) stopIfRunning(closeSession bool) {
	c.stopWhen(closeSession, true)
}

func (c *coordinator) stopWhen(closeSession, onlyIfRunning bool) {
	c.mu.Lock()
	// The worker can finish after the native UI's most recent busy snapshot.
	// Check and mutate under the same lock so a late cancel cannot overwrite a
	// completed/sealed result or close an idle catalogue's retained channels.
	if onlyIfRunning && !c.status.Busy && c.workerID == "" {
		c.mu.Unlock()
		return
	}
	cancel := c.cancel
	id := c.status.OperationID
	service := c.service
	c.status.Busy = false
	c.status.State = "cancelled"
	c.status.Message = "已停止主机任务"
	c.status.OperationID = randomID()
	c.cancel = nil
	var session *ps5.TransferSession
	var sessionCancel context.CancelFunc
	if closeSession {
		session = c.session
		sessionCancel = c.sessionCancel
		c.session = nil
		c.sessionCancel = nil
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if sessionCancel != nil {
		sessionCancel()
	}
	if session != nil {
		session.Close()
	}
	if service != nil && id != "" {
		go func() {
			defer func() { _ = recover() }()
			raw, _ := json.Marshal(map[string]any{"op": "console.service.cancel", "operationId": id})
			_ = service.Execute(string(raw))
		}()
	}
}
func validateConsole(value Console) (Console, error) {
	value.Host = strings.TrimSpace(value.Host)
	value.HostID = strings.ToLower(strings.TrimSpace(value.HostID))
	value.Firmware = strings.ToLower(strings.TrimSpace(value.Firmware))
	if net.ParseIP(value.Host) == nil || net.ParseIP(value.Host).To4() == nil || !hostID.MatchString(value.HostID) || !firmwareID.MatchString(value.Firmware) {
		return value, errors.New("请选择有效的主机地址、身份与固件")
	}
	for _, port := range []int{value.ControlPort, value.DataPort, value.DiscoveryPort} {
		if port < 0 || port > 65535 {
			return value, errors.New("主机端口无效")
		}
	}
	if value.Name == "" {
		value.Name = "PS5"
	}
	return value, nil
}
func (c *coordinator) discover(ctx context.Context, id string, q request) error {
	timeout := time.Duration(q.TimeoutMS) * time.Millisecond
	if timeout < 250*time.Millisecond || timeout > 8*time.Second {
		timeout = 4 * time.Second
	}
	c.mu.Lock()
	profile := c.network.Snapshot()
	c.mu.Unlock()
	// Active SRCH uses an ephemeral source port like the established upstream.
	// localDiscoveryPort configures the pairing/return service, not this query.
	found, diagnostics, err := ps5.DiscoverWithDiagnostics(ps5.DiscoveryConfig{Context: ctx, Network: profile, Target: q.Target, Timeout: timeout, LocalPort: 0, RemotePort: q.DiscoveryPort, OnDiagnostics: func(d ps5.DiscoveryDiagnostics) {
		c.mu.Lock()
		if c.status.OperationID == id {
			copy := d.Snapshot()
			c.status.DiscoveryDiagnostics = &copy
		}
		c.mu.Unlock()
	}})
	c.mu.Lock()
	if c.status.OperationID == id {
		c.status.DiscoveryDiagnostics = &diagnostics
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	consoles := []Console{}
	for _, item := range found {
		consoles = append(consoles, Console{Host: item.Host, HostID: strings.ToLower(item.HostID), Firmware: strings.ToLower(item.Firmware), Name: item.Name})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.OperationID == id {
		c.status.Consoles = consoles
		c.status.State = "discovered"
		c.status.Message = fmt.Sprintf("找到 %d 台主机", len(consoles))
	}
	return nil
}
func (c *coordinator) pairingPath(console Console) string {
	return filepath.Join(c.root, "pairings", console.HostID, "pairing-"+console.Firmware+".bin")
}
func (c *coordinator) pair(ctx context.Context, id string, value Console) error {
	value, err := validateConsole(value)
	if err != nil {
		return err
	}
	c.mu.Lock()
	ports := c.localPorts
	profile := c.network.Snapshot()
	c.mu.Unlock()
	commandPort, discoveryPort := value.ControlPort, value.DiscoveryPort
	if ports.LocalControlPort != 0 {
		commandPort = ports.LocalControlPort
	}
	if ports.LocalDiscoveryPort != 0 {
		discoveryPort = ports.LocalDiscoveryPort
	}
	result, err := ps5.Pair(ctx, ps5.PairingConfig{Network: profile, Host: value.Host, HostID: value.HostID, Firmware: value.Firmware, CommandPort: commandPort, DiscoveryPort: discoveryPort, Announce: ports.LocalDiscoveryPort != 0 && ports.LocalDiscoveryPort != ps5.DefaultDiscoveryPort}, c.derive(ctx, id), func(state, message string) { c.update(id, state, message, nil) })
	if err != nil {
		return err
	}
	if err := writeAtomic(c.pairingPath(value), result.Prefix[:]); err != nil {
		return err
	}
	c.mu.Lock()
	c.selected = value
	c.mu.Unlock()
	c.update(id, "paired", "配对已保存，可读取主机用户和存档目录", nil)
	return nil
}
func (c *coordinator) transferConfig(value Console) (ps5.TransferConfig, error) {
	raw, err := os.ReadFile(c.pairingPath(value))
	if err != nil || len(raw) != 32 {
		return ps5.TransferConfig{}, errors.New("这台主机或固件尚未配对，请先配对")
	}
	config := ps5.TransferConfig{Host: value.Host, HostID: value.HostID, Firmware: value.Firmware, ControlPort: value.ControlPort, DataPort: value.DataPort, DiscoveryPort: value.DiscoveryPort}
	c.mu.Lock()
	config.Network = c.network.Snapshot()
	c.mu.Unlock()
	copy(config.Prefix[:], raw)
	return config, nil
}
func (c *coordinator) catalog(ctx context.Context, id string, value Console) error {
	value, err := validateConsole(value)
	if err != nil {
		return err
	}
	config, err := c.transferConfig(value)
	if err != nil {
		return err
	}
	c.mu.Lock()
	old, oldCancel := c.session, c.sessionCancel
	c.session = nil
	c.sessionCancel = nil
	c.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if old != nil {
		old.Close()
	}
	sessionCtx, cancel := context.WithCancel(ctx)
	session, err := ps5.OpenTransferSession(sessionCtx, config, c.derive(sessionCtx, id), func(state, message string) { c.update(id, state, message, nil) })
	if err != nil {
		cancel()
		return err
	}
	metadata, err := session.ReadMetadata(ctx)
	if err != nil {
		session.Close()
		cancel()
		return err
	}
	file := filepath.Join(c.root, "catalogs", value.HostID+"-"+id+".db")
	if err = writeAtomic(file, metadata); err != nil {
		session.Close()
		cancel()
		return err
	}
	manifest, err := savemeta.Load(file, nil)
	if err != nil {
		session.Close()
		cancel()
		return err
	}
	users := []User{}
	for _, u := range manifest.Users {
		users = append(users, User{ID: u.ID, Name: u.Name})
	}
	entries := []Entry{}
	for _, entry := range manifest.Saves {
		entries = append(entries, Entry{ID: entry.ID, Path: entry.Path, Owner: entry.Owner, TitleID: entry.TitleID, Title: entry.TitleName, Size: entry.Size})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.OperationID != id {
		session.Close()
		cancel()
		return context.Canceled
	}
	c.session = session
	c.sessionCancel = cancel
	c.selected = value
	c.metadata = file
	c.metadataHash = hashBytes(metadata)
	c.status.Users = users
	c.status.Entries = entries
	c.status.State = "catalog_ready"
	c.status.Message = "请选择主机用户、游戏与要下载的存档"
	return nil
}

func (c *coordinator) derive(ctx context.Context, id string) ps5.DeriveKeys {
	return c.deriveWithSession(ctx, id, "")
}

func (c *coordinator) deriveWithSession(ctx context.Context, id, sid string) ps5.DeriveKeys {
	return func(callCtx context.Context, client, server []byte) ([]byte, error) {
		var result struct {
			Keys string `json:"keys"`
		}
		fields := map[string]any{"clientValue": hex.EncodeToString(client), "serverValue": hex.EncodeToString(server)}
		if sid != "" {
			fields["sid"] = sid
		}
		if err := c.callService(callCtx, id, "derive", fields, &result); err != nil {
			return nil, err
		}
		keys, err := hex.DecodeString(result.Keys)
		if err != nil || len(keys) != 40 {
			return nil, errors.New("存档服务返回的 DT 会话参数无效")
		}
		return keys, nil
	}
}
