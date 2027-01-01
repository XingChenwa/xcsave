package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	logCapacity  = 1000
	logFileLimit = 512 << 10
	logFilename  = "client.jsonl"
	logMarker    = "session.active"
	logSetting   = "save-logs.json"
)

// Messages consist of host labels and counters only. Do not pass errors,
// command lines, paths, module output, request data or response bodies here.
type ClientLogEntry struct {
	Event      string `json:"event"`
	DurationMs *int64 `json:"durationMs,omitempty"`
	HTTPStatus *int   `json:"httpStatus,omitempty"`
	Category   string `json:"category"`
	Provider   string `json:"provider,omitempty"`
	Time       string `json:"time"`
	Version    string `json:"version"`
	Build      string `json:"build"`
	Platform   string `json:"platform,omitempty"`
	Arch       string `json:"arch,omitempty"`
	Level      string `json:"level"`
	Source     string `json:"source"`
	Message    string `json:"message"`
	Detail     string `json:"detail"`
}

type ClientLogSnapshot struct {
	Saving   bool             `json:"saving"`
	Warning  string           `json:"warning"`
	Revision int64            `json:"revision"`
	Entries  []ClientLogEntry `json:"entries"`
}

// One per profile. Never share a logger across test desktops or with modules.
type clientLog struct {
	mu             sync.Mutex
	dir            string
	saving, active bool
	warning        string
	revision       int64
	entries        []ClientLogEntry
}

func newClientLog(profile string) *clientLog {
	l := &clientLog{dir: profile, revision: 1}
	b, err := os.ReadFile(filepath.Join(profile, logSetting))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		l.warning = "无法读取日志偏好，本次仅保留在内存中"
	}
	if strings.TrimSpace(string(b)) == "true" {
		l.saving = true
		l.load(logFilename + ".1")
		l.load(logFilename)
	}
	return l
}
func (l *clientLog) path(name string) string { return filepath.Join(l.dir, "logs", name) }

func (l *clientLog) load(name string) {
	f, err := os.Open(l.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		l.warning = "无法读取已保存的日志"
		return
	}
	defer f.Close()
	s := bufio.NewScanner(io.LimitReader(f, logFileLimit+4096))
	for s.Scan() {
		var e ClientLogEntry
		if len(s.Bytes()) > 4096 || json.Unmarshal(s.Bytes(), &e) != nil || e.Message == "" {
			continue
		}
		if _, err := time.Parse(time.RFC3339Nano, e.Time); err != nil {
			continue
		}
		l.remember(e)
	}
	if s.Err() != nil {
		l.warning = "部分历史日志无法读取"
	}
}

func (l *clientLog) remember(e ClientLogEntry) {
	completeLogMetadata(&e)
	if quietClientLog(e.Level, e.Source, e.Message) {
		return
	}
	e.Category = logCategory(e.Source)
	e.Message = englishLogText(e.Message)
	e.Detail = englishLogText(sanitizeLogDetail(e.Detail))
	if e.Message == "" {
		e.Message = e.Source + " operation"
	}
	l.entries = append(l.entries, e)
	if len(l.entries) > logCapacity {
		l.entries[0] = ClientLogEntry{}
		l.entries = l.entries[1:]
	}
	l.revision++
}

func (l *clientLog) appendFile(e ClientLogEntry) error {
	if err := os.MkdirAll(l.path(""), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	name := l.path(logFilename)
	if st, err := os.Stat(name); err == nil && st.Size()+int64(len(b))+1 > logFileLimit {
		if err = os.Rename(name, name+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

func (l *clientLog) add(level, source, message, detail string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.addLocked(level, source, message, detail)
}

func (l *clientLog) addLocked(level, source, message, detail string) {
	if quietClientLog(level, source, message) {
		return
	}
	provider := ""
	if strings.Contains(message, "SaveNexus(CN)") || strings.Contains(detail, "SaveNexus(CN)") {
		provider = "moon"
	} else if strings.Contains(message, "GarlicSaves") || strings.Contains(detail, "GarlicSaves") {
		provider = "garlic"
	}
	message = englishLogText(message)
	detail = englishLogText(sanitizeLogDetail(detail))
	if message == "" {
		message = source + " operation"
	}

	entry := ClientLogEntry{Category: logCategory(source), Provider: provider, Time: time.Now().Format(time.RFC3339Nano), Version: betaVersion, Build: betaBuild, Platform: runtime.GOOS, Arch: runtime.GOARCH, Level: level, Source: source, Message: message, Detail: detail}
	completeLogMetadata(&entry)
	l.remember(entry)
	if l.saving && l.appendFile(entry) != nil {
		l.warning = "日志写入失败，本次记录仍可在这里查看和导出。请检查磁盘空间和写入权限。"
	}
}

// Only the process that acquired the single instance lock can own the
// session marker. A missing shutdown may also mean a power loss or kill.
func (l *clientLog) beginSession() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active {
		return
	}
	l.active = true
	if l.saving {
		if _, err := os.Stat(l.path(logMarker)); err == nil {
			l.addLocked("warn", "app", "上次运行意外中断", "可能是崩溃、强制退出或断电")
		}
		l.markActive()
	}
}

func (l *clientLog) markActive() {
	if os.MkdirAll(l.path(""), 0700) != nil || os.WriteFile(l.path(logMarker), []byte("1"), 0600) != nil {
		l.warning = "无法记录运行状态，重启后可能无法识别异常退出"
	}
}

func (l *clientLog) endSession() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.active {
		return
	}
	l.active = false
	if l.saving {
		_ = os.Remove(l.path(logMarker))
	}
}

func (l *clientLog) setSaving(enabled bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if enabled == l.saving {
		return nil
	}
	if enabled {
		if err := os.MkdirAll(l.path(""), 0700); err != nil {
			return errors.New("无法创建日志目录，请检查写入权限")
		}
	}
	if err := writeStoreJSON(filepath.Join(l.dir, logSetting), enabled); err != nil {
		return errors.New("无法更改日志偏好，请检查写入权限")
	}
	l.saving = enabled
	l.revision++
	l.warning = ""
	if enabled {
		if l.active {
			l.markActive()
		}
		// Never persist earlier entries collected without consent.
		l.addLocked("info", "app", "已开启本机日志保存", "此后产生的记录会保存到本机")
	} else {
		if err := os.Remove(l.path(logMarker)); err != nil && !errors.Is(err, os.ErrNotExist) {
			l.warning = "无法移除旧的运行状态标记"
		}
		l.addLocked("info", "app", "已停止保存日志", "先前保存的日志仍在本机")
	}
	return nil
}

func (l *clientLog) clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
	l.revision++
	l.warning = ""
	files, err := os.ReadDir(l.path(""))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		l.warning = "无法读取日志目录，未清除本机文件"
	}
	for _, f := range files {
		name := f.Name()
		if !f.Type().IsRegular() {
			continue
		}
		// Include files written by older versions. No wildcard directory deletion.
		if name != logFilename && name != logFilename+".1" && name != "ps5-return.jsonl" && name != "ps5-return.jsonl.1" &&
			!(strings.HasPrefix(name, "external-") && strings.HasSuffix(name, ".log")) {
			continue
		}
		if err := os.Remove(l.path(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			l.warning = "部分本机日志未清除，请检查文件占用或权限"
		}
	}
	if l.warning != "" {
		return errors.New(l.warning)
	}
	return nil
}

func (l *clientLog) snapshot(since int64) *ClientLogSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	if since != 0 && l.revision == since {
		return nil
	}
	return &ClientLogSnapshot{Saving: l.saving, Warning: l.warning, Revision: l.revision, Entries: cloneDiagnosticEntries(l.entries)}
}

func (d *Desktop) ClientLogs(since int64) *ClientLogSnapshot { return d.logs.snapshot(since) }
func (d *Desktop) SetSaveLogs(enabled bool) error            { return d.logs.setSaving(enabled) }
func (d *Desktop) ClearClientLogs() error {
	if m := d.ps5transfer; m != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.returnDiagnosticID, m.returnDiagnosticText = "", ""
	}
	return d.logs.clear()
}

func (l *clientLog) export() ([]byte, error) { return l.exportFiltered(ClientLogFilter{}) }
func (l *clientLog) exportFiltered(filter ClientLogFilter) ([]byte, error) {
	entries := filterDiagnosticLogs(l.snapshot(0).Entries, filter)
	if len(entries) == 0 {
		return nil, errors.New("没有可导出的日志")
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

// Explicit user export is separate from automatic persistence. Never attach
// raw legacy log files, user settings, task history or save files.
func (d *Desktop) ExportClientLogs() (bool, error) { return d.exportDiagnosticLogs(ClientLogFilter{}) }
func (d *Desktop) exportDiagnosticLogs(filter ClientLogFilter) (bool, error) {
	data, err := d.logs.exportFiltered(filter)
	if err != nil {
		return false, err
	}
	path, err := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title: "导出诊断日志", Filename: fmt.Sprintf("xcsave-%s-%s.jsonl", betaBuild, time.Now().Format("20060102-150405")),
		Filters: []application.FileFilter{{DisplayName: "诊断日志", Pattern: "*.jsonl"}},
	}).PromptForSingleSelection()
	if err != nil {
		return false, errors.New("无法打开日志保存窗口")
	}
	if path == "" {
		return false, nil
	}
	if !strings.EqualFold(filepath.Ext(path), ".jsonl") {
		path += ".jsonl"
	}
	if err = writeExclusive(path, data); err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, errors.New("文件已存在，请换个文件名")
		}
		return false, errors.New("日志导出失败，请检查保存位置和磁盘空间")
	}
	return true, nil
}
