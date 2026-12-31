package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
)

func editorRequest(run *externalModuleRun, endpoint string, query *modulehub.EditorQuery, payload any, result any) error {
	run.initialForm = nil
	if run.ui != "editor" {
		return fmt.Errorf("此模块不是标准编辑器")
	}
	target, err := moduleFormEndpoint(run.url, "editor")
	if err != nil {
		return err
	}
	u, _ := url.Parse(target)
	u.Path += "/" + endpoint
	if query != nil {
		if err = modulehub.ValidateEditorQuery(*query); err != nil {
			return err
		}
		v := u.Query()
		v.Set("categoryId", query.CategoryID)
		v.Set("offset", strconv.Itoa(query.Offset))
		v.Set("limit", strconv.Itoa(query.Limit))
		v.Set("q", query.Search)
		v.Set("filter", query.Filter)
		p, _ := json.Marshal(query.Params)
		v.Set("params", string(p))
		u.RawQuery = v.Encode()
	}
	method := http.MethodGet
	var body io.Reader
	if payload != nil {
		method = http.MethodPost
		raw, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		if len(raw) > 1<<20 {
			return fmt.Errorf("动作参数超过 1 MiB")
		}
		body = bytes.NewReader(raw)
	}
	ctx, cancel := context.WithTimeout(run.ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+run.token)
	req.Header.Set("X-XCSAVE-Editor-Protocol", "2")
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: formTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("编辑器接口不能重定向") }}
	defer client.CloseIdleConnections()
	res, err := moduleRoundTrip(run, client, req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	limit := int64(4 << 20)
	if res.StatusCode != 200 {
		limit = 65536
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("编辑器响应超过单次 4 MiB 限制，请减小分页")
	}
	if res.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("模块返回 HTTP %d", res.StatusCode)
		}
		return fmt.Errorf("%s", e.Error)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err = dec.Decode(result); err != nil {
		return fmt.Errorf("编辑器响应无效：%w", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("编辑器只能返回一个 JSON 对象")
	}
	return ctx.Err()
}
func editorPage(run *externalModuleRun, q modulehub.EditorQuery) (p modulehub.EditorPage, err error) {
	if err = editorRequest(run, "page", &q, nil, &p); err == nil {
		err = modulehub.ValidateEditorPage(p, q)
	}
	if err == nil {
		if p.Rows == nil {
			p.Rows = []modulehub.EditorRow{}
		}
		normalize := func(actions []modulehub.EditorCommand) []modulehub.EditorCommand {
			if actions == nil {
				actions = []modulehub.EditorCommand{}
			}
			for i := range actions {
				if actions[i].Fields == nil {
					actions[i].Fields = []modulehub.EditorParameter{}
				}
				if actions[i].Values == nil {
					actions[i].Values = map[string]any{}
				}
			}
			return actions
		}
		p.Actions = normalize(p.Actions)
		for i := range p.Rows {
			p.Rows[i].Actions = normalize(p.Rows[i].Actions)
		}
	}
	return
}
func (d *Desktop) ModuleEditorPage(id, sessionID string, q modulehub.EditorQuery) (modulehub.EditorPage, error) {
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return modulehub.EditorPage{}, err
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	return editorPage(run, q)
}
func editorCommand(run *externalModuleRun, in modulehub.EditorInvocation) (modulehub.EditorCommand, error) {
	p, err := editorPage(run, in.Query)
	if err != nil {
		return modulehub.EditorCommand{}, err
	}
	if in.WorkspaceID != run.workspaceID || in.Revision != p.State.Revision {
		return modulehub.EditorCommand{}, fmt.Errorf("编辑会话已变化，请刷新后重试")
	}
	return modulehub.FindEditorCommand(p, in.RowID, in.ActionID)
}
func (d *Desktop) ModuleEditorOptions(id, sessionID string, in modulehub.EditorInvocation) (out modulehub.EditorOptions, err error) {
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	a, err := editorCommand(run, in)
	if err != nil {
		return
	}
	found := false
	for _, f := range a.Fields {
		if f.ID == in.FieldID && f.Picker == "catalog" {
			found = true
		}
	}
	if !found || len(in.Search) > 512 || in.Offset < 0 {
		return out, fmt.Errorf("目录选项请求无效")
	}
	err = editorRequest(run, "options", nil, in, &out)
	if out.Options == nil {
		out.Options = []modulehub.FormOption{}
	}
	if err == nil {
		seen := map[string]bool{}
		for _, o := range out.Options {
			if o.Label == "" || o.Value == "" || len(o.Value) > 1024 || len(o.Label) > 4096 || seen[o.Value] {
				return out, fmt.Errorf("目录选项无效或重复")
			}
			seen[o.Value] = true
		}
	}
	if err == nil && (len(out.Options) > 100 || out.Total < 0 || out.Offset != in.Offset) {
		err = fmt.Errorf("目录分页无效")
	}
	return
}
func editorPathKey(in modulehub.EditorInvocation, field string) string {
	return in.Query.CategoryID + "\x00" + in.RowID + "\x00" + in.ActionID + "\x00" + field
}
func (d *Desktop) PickModuleEditorPath(id, sessionID string, in modulehub.EditorInvocation) (string, error) {
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return "", err
	}
	run.formMu.Lock()
	a, err := editorCommand(run, in)
	var picker string
	for _, f := range a.Fields {
		if f.ID == in.FieldID {
			picker = f.Picker
		}
	}
	run.formMu.Unlock()
	if err != nil {
		return "", err
	}
	if picker != "file" && picker != "directory" && picker != "save-file" {
		return "", fmt.Errorf("此参数不支持文件选择")
	}
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("请在桌面端选择文件")
	}
	var path string
	if picker == "save-file" {
		if isMobileHost() {
			path, err = prepareMobileModuleExport(id, in.Values[in.FieldID])
		} else {
			path, err = app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{Title: a.Label}).PromptForSingleSelection()
		}
	} else {
		path, err = app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{Title: a.Label, CanChooseFiles: picker == "file", CanChooseDirectories: picker == "directory"}).PromptForSingleSelection()
	}
	if err != nil || path == "" {
		return "", err
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	if run.ctx.Err() != nil {
		return "", fmt.Errorf("编辑会话已结束")
	}
	if isMobileHost() {
		hostPath := path
		path, err = approveNativeMobileModulePath(id, picker, hostPath)
		if err != nil {
			return "", err
		}
		if picker == "save-file" {
			if run.mobileExports == nil {
				run.mobileExports = map[string]string{}
			}
			run.mobileExports[path] = hostPath
		}
	}
	if run.editorPaths == nil || len(run.editorPaths) > 128 {
		run.editorPaths = map[string]string{}
	}
	run.editorPaths[editorPathKey(in, in.FieldID)] = path
	return path, nil
}
func (d *Desktop) ModuleEditorAction(id, sessionID string, in modulehub.EditorInvocation) (out modulehub.EditorState, err error) {
	defer func() { d.logs.failure("module", "执行标准编辑器动作", err) }()
	if d.ps5transfer.uploadActive() {
		return out, fmt.Errorf("正在传回 PS5，请等待传输完成")
	}
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	a, err := editorCommand(run, in)
	if err != nil {
		return
	}
	if err = modulehub.ValidateEditorArguments(a, in.Values); err != nil {
		return
	}
	for _, f := range a.Fields {
		if f.Picker == "file" || f.Picker == "directory" || f.Picker == "save-file" {
			v, _ := in.Values[f.ID].(string)
			if v == "" && !f.Required {
				continue
			}
			if v == "" || v != run.editorPaths[editorPathKey(in, f.ID)] {
				return out, fmt.Errorf("请通过本机文件选择器选择 %s", f.Label)
			}
		}
	}
	err = editorRequest(run, "action", nil, in, &out)
	if err == nil {
		err = modulehub.ValidateEditorState(out)
	}
	if err == nil && isMobileHost() {
		for _, field := range a.Fields {
			if field.Picker != "save-file" {
				continue
			}
			guest, _ := in.Values[field.ID].(string)
			if host := run.mobileExports[guest]; host != "" {
				if _, shareErr := stageMobileExport(host, mobileExportName(host)); shareErr != nil {
					out.Message = "模块操作已完成，系统分享未打开：" + shareErr.Error()
				}
			}
		}
	}
	return
}
func (d *Desktop) ModuleEditorHistory(id, sessionID, revision, operation string) (out modulehub.EditorState, err error) {
	if operation != "undo" && operation != "redo" {
		return out, fmt.Errorf("历史操作无效")
	}
	if d.ps5transfer.uploadActive() {
		return out, fmt.Errorf("正在传回 PS5")
	}
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	err = editorRequest(run, "history", nil, modulehub.EditorInvocation{WorkspaceID: run.workspaceID, Revision: revision, Operation: operation}, &out)
	if err == nil {
		err = modulehub.ValidateEditorState(out)
	}
	return
}
func (d *Desktop) SaveModuleEditor(id, sessionID, revision string) (out modulehub.EditorState, err error) {
	defer d.logs.operation("module", "保存标准编辑器")(&err)
	if d.ps5transfer.uploadActive() {
		return out, fmt.Errorf("正在传回 PS5")
	}
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	current, err := requestModuleForm(run, nil)
	if err != nil {
		return
	}
	if current.State == nil || current.SchemaVersion != 2 || current.State.Revision != revision {
		return out, fmt.Errorf("编辑器状态已变化，请刷新后保存")
	}
	if run.workspaceID != "" && !pcRecordID.MatchString(run.workspaceID) {
		m, e := d.ps5transfer.rawWorkspaceByID(run.workspaceID)
		if e != nil {
			return out, e
		}
		if _, e = recordVersion(m, "编辑前", false, nil); e != nil {
			return out, e
		}
	}
	err = editorRequest(run, "save", nil, modulehub.EditorInvocation{WorkspaceID: run.workspaceID, Revision: revision}, &out)
	if err != nil {
		return
	}
	if err = modulehub.ValidateEditorState(out); err != nil {
		return
	}
	if out.Dirty {
		return out, fmt.Errorf("模块仍有未保存修改")
	}
	if run.workspaceID != "" && !pcRecordID.MatchString(run.workspaceID) {
		m, e := d.ps5transfer.rawWorkspaceByID(run.workspaceID)
		if e == nil {
			_, e = recordVersion(m, "编辑保存 · "+run.name, false, nil)
		}
		if e != nil {
			out.Message = "修改已保存，记录快照失败：" + e.Error()
		}
	}
	return
}
func (d *Desktop) PrepareModuleEditorReturn(id, sessionID string) (string, error) {
	run, err := d.formRun(id, sessionID)
	if err != nil {
		return "", err
	}
	if pcRecordID.MatchString(run.workspaceID) {
		return "", fmt.Errorf("请在 PC 存档中预览并写回副本")
	}
	run.formMu.Lock()
	defer run.formMu.Unlock()
	doc, err := requestModuleForm(run, nil)
	if err != nil {
		return "", err
	}
	if doc.State != nil && doc.State.Dirty {
		return "", fmt.Errorf("请先保存模块修改")
	}
	m, err := d.ps5transfer.rawWorkspaceByID(run.workspaceID)
	if err != nil {
		return "", err
	}
	if m.LocalOnly {
		return "", fmt.Errorf("请先将导入存档替换到已关联 PS5 的备份中")
	}
	return m.WorkspaceDir, nil
}
