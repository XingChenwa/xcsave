package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
)

type ModuleUIPresentation struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	URL         string `json:"url,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	SessionID   string `json:"sessionId"`
}

func newModuleUISession() (string, string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(secret[:12]), hex.EncodeToString(secret[12:]), nil
}
func modulePresentation(id string, run *externalModuleRun) ModuleUIPresentation {
	return ModuleUIPresentation{ID: id, Name: run.name, Mode: run.ui, URL: run.url, WorkspaceID: run.workspaceID, SessionID: run.sessionID}
}
func emitModuleUI(presentation ModuleUIPresentation) error {
	app := application.Get()
	if app == nil {
		return fmt.Errorf("模块界面只能在 xcsave 桌面应用内打开")
	}
	app.Event.Emit("module-ui:open", presentation)
	return nil
}
func emitModuleUIClosed(id, sessionID string) {
	if app := application.Get(); app != nil {
		app.Event.Emit("module-ui:closed", map[string]string{"id": id, "sessionId": sessionID})
	}
}
func (d *Desktop) ModuleUIPresentations() []ModuleUIPresentation {
	rt := d.externalRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make([]ModuleUIPresentation, 0)
	for id, run := range rt.running {
		if run.openURL && !run.starting && !run.stopping && run.readyError == "" {
			out = append(out, modulePresentation(id, run))
		}
	}
	return out
}
func moduleFormEndpoint(base, mode string) (string, error) {
	if err := modulehub.ValidateModuleURL(base, true); err != nil {
		return "", err
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	suffix := "/xcsave/form"
	if mode == "editor" {
		suffix = "/xcsave/editor"
	}
	u.Path = strings.TrimRight(u.Path, "/") + suffix
	u.RawPath = ""
	u.Fragment = ""
	return u.String(), nil
}
func (d *Desktop) formRun(id, sessionID string) (*externalModuleRun, error) {
	rt := d.externalRuntime()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	run := rt.running[id]
	if run == nil || (run.ui != "form" && run.ui != "editor") || run.sessionID != sessionID || run.stopping || run.ctx.Err() != nil {
		return nil, fmt.Errorf("表单模块会话已结束或变化，请重新打开编辑器")
	}
	return run, nil
}
func requestModuleForm(run *externalModuleRun, values map[string]any) (modulehub.FormDocument, error) {
	// A fresh read or write supersedes the one-shot startup handoff.
	run.initialForm = nil
	var document modulehub.FormDocument
	target, err := moduleFormEndpoint(run.url, run.ui)
	if err != nil {
		return document, err
	}
	method := http.MethodGet
	var body io.Reader
	if values != nil {
		method = http.MethodPost
		raw, err := json.Marshal(map[string]any{"workspaceId": run.workspaceID, "values": values})
		if err != nil {
			return document, err
		}
		if len(raw) > 1<<20 {
			return document, fmt.Errorf("表单数据超过 1 MiB")
		}
		body = bytes.NewReader(raw)
	}
	timeout := 20 * time.Second
	if run.portable != nil && run.portable.stream {
		timeout = 95 * time.Second
	}
	ctx, cancel := context.WithTimeout(run.ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return document, err
	}
	req.Header.Set("Authorization", "Bearer "+run.token)
	req.Header.Set("Content-Type", "application/json")
	if run.ui == "editor" {
		req.Header.Set("X-XCSAVE-Editor-Protocol", "2")
	}
	client := &http.Client{Transport: formTransport(), Timeout: 20 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return fmt.Errorf("表单接口不能重定向") }}
	defer client.CloseIdleConnections()
	res, err := moduleRoundTrip(run, client, req)
	if err != nil {
		return document, err
	}
	defer res.Body.Close()
	return decodeModuleForm(ctx, res, run.ui)
}

func formTransport() *http.Transport {
	transport := &http.Transport{TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if !ip.IP.IsLoopback() {
				return nil, fmt.Errorf("表单接口只允许本机回环连接")
			}
		}
		dialer := net.Dialer{Timeout: 5 * time.Second}
		var last error
		for _, ip := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		if last == nil {
			last = fmt.Errorf("本机地址无法解析")
		}
		return nil, last
	}
	return transport
}

func decodeModuleForm(ctx context.Context, res *http.Response, mode string) (modulehub.FormDocument, error) {
	var document modulehub.FormDocument
	if res.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&failure)
		if failure.Error == "" {
			failure.Error = fmt.Sprintf("模块返回 HTTP %d", res.StatusCode)
		}
		return document, fmt.Errorf("%s", failure.Error)
	}
	limit := 1 << 20
	if mode == "editor" {
		limit = 4 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil {
		return document, err
	}
	if len(raw) > limit {
		return document, fmt.Errorf("模块界面响应超过大小限制")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err = decoder.Decode(&document); err != nil {
		return document, fmt.Errorf("模块表单响应无效：%w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return document, fmt.Errorf("模块表单响应只能包含一个 JSON 对象")
	}
	if mode == "editor" {
		err = modulehub.PrepareEditor(&document)
	} else {
		document.Categories = nil
		err = modulehub.ValidateForm(document)
	}
	if err != nil {
		return document, err
	}
	if ctx.Err() != nil {
		return document, ctx.Err()
	}
	return document, nil
}
func (d *Desktop) ModuleForm(id, sessionID string) (logResult modulehub.FormDocument, logErr error) {
	defer func() { d.logs.failure("module", "读取模块界面", logErr) }()
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return modulehub.FormDocument{}, err
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	if run.initialForm != nil {
		document := *run.initialForm
		run.initialForm = nil
		return document, nil
	}
	return requestModuleForm(run, nil)
}
func (d *Desktop) SaveModuleForm(id, sessionID string, values map[string]any) (logResult modulehub.FormDocument, logErr error) {
	defer d.logs.operation("module", "保存模块修改")(&logErr)
	if d.ps5transfer.uploadActive() {
		return logResult, fmt.Errorf("正在传回 PS5，请等待传输完成")
	}
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return modulehub.FormDocument{}, err
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	current, err := requestModuleForm(run, nil)
	if err != nil {
		return current, err
	}
	if values == nil {
		return current, fmt.Errorf("缺少表单值")
	}
	if current.SchemaVersion == 2 {
		return current, fmt.Errorf("分页编辑器请使用保存接口")
	}
	if err = modulehub.ValidateFormValues(current, values); err != nil {
		return current, err
	}
	if run.workspaceID == "" || pcRecordID.MatchString(run.workspaceID) {
		return requestModuleForm(run, values)
	}
	m, err := d.ps5transfer.rawWorkspaceByID(run.workspaceID)
	if err != nil {
		return current, err
	}
	if _, err = recordVersion(m, "编辑前", false, nil); err != nil {
		return current, err
	}
	saved, err := requestModuleForm(run, values)
	if err != nil {
		return saved, err
	}
	var changes []string
	for _, f := range current.Fields {
		if after, ok := saved.Values[f.ID]; ok && fmt.Sprint(after) != fmt.Sprint(current.Values[f.ID]) {
			changes = append(changes, fmt.Sprintf("%s [%s] · %.80v → %.80v", f.Label, f.ID, current.Values[f.ID], after))
		}
	}
	if _, err = recordVersion(m, "编辑保存 · "+run.name, false, changes); err != nil {
		saved.Message = "已保存到本机，记录快照失败：" + err.Error()
	}
	return saved, nil
}

// ExportModuleValues writes a JSON snapshot only. The native save dialog, not
// the module, chooses the destination. This never runs the module's save hook.
func (d *Desktop) ExportModuleValues(id, sessionID string, values map[string]any) (bool, error) {
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return false, err
	}
	if values == nil {
		return false, fmt.Errorf("没有可导出的编辑器字段")
	}
	raw, err := json.MarshalIndent(map[string]any{"moduleId": id, "values": values}, "", "  ")
	if err != nil {
		return false, err
	}
	if len(raw) > 2<<20 {
		return false, fmt.Errorf("导出数据过大")
	}
	if isMobileHost() {
		if run.ctx.Err() != nil {
			return false, fmt.Errorf("编辑器已停止")
		}
		dir, err := mobileExportDirectory()
		if err != nil {
			return false, err
		}
		file := filepath.Join(dir, id+"-values.json")
		if err = os.WriteFile(file, raw, 0600); err != nil {
			return false, err
		}
		return true, mobileShareFile(file)
	}
	app := application.Get()
	if app == nil {
		return false, fmt.Errorf("请在桌面端导出")
	}
	path, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title: "导出字段快照", Filename: id + "-values.json",
		Filters: []application.FileFilter{{DisplayName: "JSON 字段快照", Pattern: "*.json"}},
	}).PromptForSingleSelection()
	if err != nil || path == "" {
		return false, err
	}
	if run.ctx.Err() != nil {
		return false, fmt.Errorf("编辑器已停止")
	}
	if filepath.Ext(path) == "" {
		path += ".json"
	}
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return false, fmt.Errorf("请选择 .json 文件名")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return false, fmt.Errorf("文件已存在，请选择新文件名")
	}
	if err != nil {
		return false, err
	}
	_, err = file.Write(raw)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return false, err
	}
	return true, nil
}
