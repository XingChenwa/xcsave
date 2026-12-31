package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"xcsavebeta/ps5"
)

const (
	pairingStateIdle       = "idle"
	pairingStateCancelling = "cancelling"
	pairingStateCancelled  = "cancelled"
	pairingStateFailed     = "failed"
)

var (
	pairingManagerHostIDPattern   = regexp.MustCompile(`(?i)^[0-9a-f]{12}$`)
	pairingManagerFirmwarePattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}$`)
)

type PS5PairingStatus struct {
	State       string `json:"state"`
	Message     string `json:"message,omitempty"`
	Error       string `json:"error,omitempty"`
	Host        string `json:"host,omitempty"`
	HostID      string `json:"hostId,omitempty"`
	Name        string `json:"name,omitempty"` // Target PS5.
	SourceName  string `json:"sourceName"`     // PC shown in the PS5 transfer list.
	Firmware    string `json:"firmware,omitempty"`
	Version     string `json:"version,omitempty"`
	PrefixSaved bool   `json:"prefixSaved"`
	PairedAt    int64  `json:"pairedAt,omitempty"`
}

type ps5PairingRun struct {
	cancel   context.CancelFunc
	canceled bool
}

type ps5PairingManager struct {
	logs    *clientLog
	mu      sync.Mutex
	garlic  *garlicClient
	dataDir string
	run     *ps5PairingRun
	status  PS5PairingStatus
	// Tests may override these to avoid the fixed game-transfer ports.
	commandPort   int
	discoveryPort int
}

func newPS5PairingManager(garlic *garlicClient) *ps5PairingManager {
	return &ps5PairingManager{
		garlic:  garlic,
		dataDir: accountDataDir(),
		status:  PS5PairingStatus{State: pairingStateIdle, SourceName: ps5.PairingSourceName},
	}
}

func (m *ps5PairingManager) currentStatus() PS5PairingStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *ps5PairingManager) start(host, hostID, firmware, version, consoleName string) (logResult PS5PairingStatus, logErr error) {
	defer func() { m.logs.failure("pair", "启动配对", logErr) }()
	host = strings.TrimSpace(host)
	hostID = strings.ToLower(strings.TrimSpace(hostID))
	firmware = strings.ToLower(strings.TrimSpace(firmware))
	version = strings.TrimSpace(version)
	if host == "" || !pairingManagerHostIDPattern.MatchString(hostID) ||
		!pairingManagerFirmwarePattern.MatchString(firmware) {
		return PS5PairingStatus{}, fmt.Errorf("PS5 信息不完整")
	}
	if _, _, ok := m.garlic.credentials(); !ok {
		return PS5PairingStatus{}, fmt.Errorf("请先在设置 → 存档服务中连接个人账号")
	}
	m.mu.Lock()
	if m.run != nil {
		m.mu.Unlock()
		return PS5PairingStatus{}, fmt.Errorf("已有配对正在进行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &ps5PairingRun{cancel: cancel}
	m.run = run
	m.status = PS5PairingStatus{
		State:      ps5.PairStagePreparing,
		Message:    "正在准备配对监听",
		Host:       host,
		HostID:     hostID,
		Name:       strings.TrimSpace(consoleName),
		SourceName: ps5.PairingSourceName,
		Firmware:   firmware,
		Version:    version,
	}
	m.mu.Unlock()

	m.logs.stage("pair", "preparing")
	cfg := ps5.PairingConfig{
		Host:          host,
		HostID:        hostID,
		Firmware:      firmware,
		CommandPort:   m.commandPort,
		DiscoveryPort: m.discoveryPort,
	}
	onStage := func(stage, message string) {
		if stage == ps5.PairStagePaired {
			// The host only reports paired after the prefix has been persisted.
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run || run.canceled {
			return
		}
		if m.status.State != stage {
			m.logs.stage("pair", stage)
		}
		m.status.State = stage
		m.status.Message = message
	}
	go func() {
		defer m.logs.observePanic("主机配对")
		defer cancel()
		result, err := ps5.Pair(ctx, cfg, m.derive, onStage)
		m.mu.Lock()
		if m.run != run {
			m.mu.Unlock()
			return
		}
		m.run = nil
		if err != nil {
			if run.canceled || errors.Is(err, context.Canceled) {
				m.status.State = pairingStateCancelled
				m.logs.stage("pair", "cancelled")
				m.status.Message = "配对已取消"
				m.status.Error = ""
			} else {
				m.status.State = pairingStateFailed
				m.logs.failure("pair", "配对", err)
				m.status.Message = "配对没有完成"
				m.status.Error = err.Error()
			}
			m.mu.Unlock()
			return
		}
		saveErr := m.savePrefix(hostID, firmware, result.Prefix[:])
		if saveErr == nil {
			saveErr = m.rememberConsole(ps5.Console{Host: host, HostID: hostID, Firmware: firmware, Version: version, Name: consoleName, Type: "PS5"})
		}
		if saveErr != nil {
			m.status.State = pairingStateFailed
			m.status.Message = "配对没有完成"
			m.logs.failure("pair", "保存配对信息", saveErr)
			m.status.Error = "无法保存配对信息：" + saveErr.Error()
			m.mu.Unlock()
			return
		}
		m.logs.stage("pair", "paired")
		m.status.State = ps5.PairStagePaired
		m.status.Message = "配对成功"
		m.status.Error = ""
		m.status.PrefixSaved = true
		m.status.PairedAt = time.Now().Unix()
		m.mu.Unlock()
	}()
	return m.currentStatus(), nil
}

func (m *ps5PairingManager) derive(ctx context.Context, clientValue, serverValue []byte) ([]byte, error) {
	return m.garlic.deriveKeys(ctx, clientValue, serverValue)
}

func (m *ps5PairingManager) cancel() PS5PairingStatus {
	m.mu.Lock()
	if m.run == nil {
		status := m.status
		m.mu.Unlock()
		return status
	}
	m.run.canceled = true
	m.logs.stage("pair", pairingStateCancelling)
	m.status.State = pairingStateCancelling
	m.status.Message = "正在取消配对"
	run := m.run
	m.mu.Unlock()
	run.cancel()
	return m.currentStatus()
}

func (m *ps5PairingManager) savePrefix(hostID, firmware string, prefix []byte) error {
	if len(prefix) != 32 {
		return fmt.Errorf("配对前缀长度无效")
	}
	if !pairingManagerHostIDPattern.MatchString(hostID) || !pairingManagerFirmwarePattern.MatchString(firmware) {
		return fmt.Errorf("PS5 身份无效")
	}
	dir := ps5ConsoleDirectory(m.dataDir, hostID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	target := ps5PairingPrefixPath(m.dataDir, hostID, firmware)
	temporary := target + ".tmp"
	if err := os.WriteFile(temporary, prefix, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, target); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func (m *ps5PairingManager) available(hostID, firmware string) bool {
	hostID = strings.ToLower(strings.TrimSpace(hostID))
	firmware = strings.ToLower(strings.TrimSpace(firmware))
	if !pairingManagerHostIDPattern.MatchString(hostID) ||
		!pairingManagerFirmwarePattern.MatchString(firmware) {
		return false
	}
	information, err := os.ReadFile(ps5PairingPrefixPath(m.dataDir, hostID, firmware))
	return err == nil && len(information) == 32
}

func ps5ConsoleDirectory(dataDir, hostID string) string {
	return filepath.Join(dataDir, "ps5", "consoles", strings.ToLower(hostID))
}

func ps5PairingPrefixPath(dataDir, hostID, firmware string) string {
	return filepath.Join(ps5ConsoleDirectory(dataDir, hostID), "pairing-"+strings.ToLower(firmware)+".bin")
}

/* ---------- Wails service methods ---------- */

func (d *Desktop) PS5PairingStatus() PS5PairingStatus {
	return d.ps5pair.currentStatus()
}

func (d *Desktop) StartPS5Pairing(host, hostID, firmware, version, consoleName string) (PS5PairingStatus, error) {
	return d.ps5pair.start(host, hostID, firmware, version, consoleName)
}

func (d *Desktop) CancelPS5Pairing() PS5PairingStatus {
	return d.ps5pair.cancel()
}

// PS5PairingAvailable reports whether a valid 32-byte pairing prefix exists for
// the selected console, without exposing the prefix itself.
func (d *Desktop) PS5PairingAvailable(hostID, firmware string) bool {
	return d.ps5pair.available(hostID, firmware)
}
