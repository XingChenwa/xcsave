// Package enginebridge is an in-process binding for the existing game editors.
// Native Kotlin/Swift own the application, UI, account, network and file pickers.
// This package does not start a server, a WebView, Wails or an interpreter.
package enginebridge

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	console "xcsave.fun/mobile-console"
	native "xcsave/native-modules"
)

const maxJSON = 2 << 20

type command struct {
	Op        string          `json:"op"`
	ModuleID  string          `json:"moduleId"`
	InputPath string          `json:"inputPath"`
	DataDir   string          `json:"dataDir"`
	SessionID string          `json:"sessionId"`
	BackupID  string          `json:"backupId"`
	Method    string          `json:"method"`
	Path      string          `json:"path"`
	Body      json.RawMessage `json:"body"`
}

type response struct {
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	Data   any    `json:"data,omitempty"`
	Error  string `json:"error,omitempty"`
}

type session struct {
	mu                                                             sync.Mutex
	handler                                                        http.Handler
	id, workspaceID, workspace, dataDir, token, moduleID, backupID string
	closed                                                         bool
}

var sessions = struct {
	sync.Mutex
	items map[string]*session
}{items: make(map[string]*session)}

// SaveService delegates authenticated cloud work to the native application.
// The protocol library never receives an application or provider login token.
// Execute runs on a worker and must return the agreed bounded JSON envelope.
type SaveService interface {
	Execute(string) string
}

func SetSaveService(service SaveService) { console.SetService(service) }

// Request exchanges bounded JSON with either native platform. All failures are
// returned in the same envelope; game payloads retain the original schema.
func Request(payload string) (result string) {
	defer func() {
		if recover() != nil {
			result = encode(response{Status: 500, Error: "本机编辑引擎遇到错误，请保留原始文件并重新打开"})
		}
	}()
	if len(payload) > maxJSON || !json.Valid([]byte(payload)) {
		return encode(response{Status: 400, Error: "引擎请求无效或超过大小限制"})
	}
	var route struct {
		Op string `json:"op"`
	}
	if err := json.Unmarshal([]byte(payload), &route); err != nil {
		return encode(response{Status: 400, Error: "引擎请求无效"})
	}
	if strings.HasPrefix(route.Op, "console.") {
		return console.Request(payload)
	}
	var in command
	decoder := json.NewDecoder(strings.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return encode(response{Status: 400, Error: "引擎请求字段无效"})
	}
	if in.Op == "catalog" {
		modules := make([]json.RawMessage, 0, 2)
		for _, raw := range native.Manifests() {
			modules = append(modules, json.RawMessage(raw))
		}
		return encode(response{OK: true, Status: 200, Data: map[string]any{"modules": modules, "runtime": "compiled-native-engine", "transport": "in-process-json"}})
	}
	if in.Op == "open" {
		s, err := open(in)
		if err != nil {
			return encode(response{Status: 400, Error: err.Error()})
		}
		document, status := s.request("GET", "/xcsave/editor", nil)
		if status >= 400 {
			closeSession(s.id)
			return encode(response{Status: status, Data: document, Error: "工作副本无法载入编辑器"})
		}
		return encode(response{OK: true, Status: 200, Data: map[string]any{"sessionId": s.id, "workspaceId": s.workspaceID, "backupId": s.backupID, "document": document}})
	}
	sessions.Lock()
	s := sessions.items[in.SessionID]
	sessions.Unlock()
	if s == nil {
		return encode(response{Status: 410, Error: "编辑会话已结束，请重新打开工作副本"})
	}
	switch in.Op {
	case "close":
		closeSession(s.id)
		return encode(response{OK: true, Status: 200, Data: map[string]any{"closed": true}})
	case "export":
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return encode(response{Status: 410, Error: "编辑会话已结束"})
		}
		file, err := s.export()
		if err != nil {
			return encode(response{Status: 400, Error: err.Error()})
		}
		return encode(response{OK: true, Status: 200, Data: map[string]any{"path": file, "name": filepath.Base(file)}})
	case "document", "request":
		method, path := in.Method, in.Path
		if in.Op == "document" {
			method, path = "GET", "/xcsave/editor"
		}
		if method == "" {
			method = "GET"
		}
		if method != "GET" && method != "POST" {
			return encode(response{Status: 405, Error: "不支持此引擎请求方法"})
		}
		parsed, err := url.ParseRequestURI(path)
		if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Fragment != "" || (parsed.Path != "/xcsave/editor" && !strings.HasPrefix(parsed.Path, "/xcsave/editor/")) {
			return encode(response{Status: 400, Error: "引擎请求路径无效"})
		}
		document, status := s.request(method, path, in.Body)
		message := ""
		if status >= 400 {
			var detail struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(document, &detail)
			message = detail.Error
			if message == "" {
				message = "编辑器无法完成此操作"
			}
		}
		return encode(response{OK: status < 400, Status: status, Data: document, Error: message})
	default:
		return encode(response{Status: 400, Error: "未知引擎操作"})
	}
}

func encode(value response) string {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > 4<<20 {
		return `{"ok":false,"status":500,"error":"编辑响应超过大小限制"}`
	}
	return string(raw)
}

func identity() (string, error) {
	var random [20]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", errors.New("无法创建编辑会话")
	}
	return hex.EncodeToString(random[:]), nil
}

func open(in command) (*session, error) {
	if in.ModuleID != "gta6-standard-editor" && in.ModuleID != "nioh3-save-editor" {
		return nil, errors.New("此编辑引擎未编入应用")
	}
	if (in.BackupID == "" && !filepath.IsAbs(in.InputPath)) || !filepath.IsAbs(in.DataDir) {
		return nil, errors.New("需要系统文件选择器导入的本机文件")
	}
	sessions.Lock()
	defer sessions.Unlock()
	if len(sessions.items) >= 2 {
		return nil, errors.New("请先保存并关闭已有编辑会话")
	}
	id, err := identity()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(in.DataDir, 0700); err != nil {
		return nil, errors.New("模块私有目录不可用")
	}
	base, err := filepath.EvalSymlinks(in.DataDir)
	if err != nil {
		return nil, errors.New("模块私有目录不可用")
	}
	var root string
	if in.BackupID != "" {
		// A console-managed editable copy is already separate from its encrypted
		// download. Keep edits on that exact record so return preview sees them.
		root, _, err = console.ModuleWorkspace(in.BackupID)
		if err != nil {
			return nil, err
		}
	} else {
		workspace := filepath.Join(base, "workspaces", id)
		if err = os.MkdirAll(workspace, 0700); err != nil {
			return nil, errors.New("无法创建独立工作副本")
		}
		root, err = prepareWorkspace(in.InputPath, workspace)
		if err != nil {
			return nil, err
		}
	}
	file, err := os.Open(filepath.Join(root, "workspace.json"))
	if err != nil {
		return nil, errors.New("请导入包含 workspace.json、同槽 param.sfo 和游戏数据的工作区 ZIP")
	}
	var manifest struct {
		ID string `json:"id"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&manifest)
	file.Close()
	if decodeErr != nil || strings.TrimSpace(manifest.ID) == "" || len(manifest.ID) > 128 {
		return nil, errors.New("工作区清单缺少有效标识")
	}
	assets, err := native.PrepareAssets(in.ModuleID, filepath.Join(base, "resources"))
	if err != nil {
		return nil, errors.New("模块内置资源不可用，请重新安装应用")
	}
	token, err := identity()
	if err != nil {
		return nil, err
	}
	handler, err := native.NewHandler(in.ModuleID, native.Config{WorkspaceID: manifest.ID, WorkspaceDir: root, DataDir: filepath.Join(base, "state", in.ModuleID), Token: token, AssetsDir: assets, Configuration: "{}"})
	if err != nil {
		return nil, errors.New("无法初始化本机编辑引擎")
	}
	s := &session{id: id, workspaceID: manifest.ID, workspace: root, dataDir: base, handler: handler, token: token, moduleID: in.ModuleID, backupID: in.BackupID}
	sessions.items[id] = s
	return s, nil
}

func closeSession(id string) {
	sessions.Lock()
	s := sessions.items[id]
	delete(sessions.items, id)
	sessions.Unlock()
	if s != nil {
		s.mu.Lock()
		s.closed = true
		s.handler = nil
		s.mu.Unlock()
	}
}

type reply struct {
	status   int
	header   http.Header
	body     bytes.Buffer
	tooLarge bool
}

func (r *reply) Header() http.Header { return r.header }
func (r *reply) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}
func (r *reply) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = 200
	}
	if r.body.Len()+len(data) > maxJSON {
		r.tooLarge = true
		return 0, fmt.Errorf("engine response too large")
	}
	return r.body.Write(data)
}
func (s *session) request(method, path string, body []byte) (json.RawMessage, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return json.RawMessage(`{"error":"编辑会话已结束"}`), 410
	}
	if method == "POST" && s.backupID != "" {
		if _, _, err := console.ModuleWorkspace(s.backupID); err != nil {
			raw, _ := json.Marshal(map[string]string{"error": err.Error()})
			return json.RawMessage(raw), 409
		}
	}
	request, err := http.NewRequest(method, "http://native.invalid"+path, bytes.NewReader(body))
	if err != nil {
		return json.RawMessage(`{"error":"引擎请求无效"}`), 400
	}
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Content-Type", "application/json")
	if s.moduleID == "gta6-standard-editor" {
		request.Header.Set("X-XCSAVE-Editor-Protocol", "2")
	}
	out := &reply{header: make(http.Header)}
	s.handler.ServeHTTP(out, request)
	if out.tooLarge || !json.Valid(out.body.Bytes()) {
		return json.RawMessage(`{"error":"编辑响应无效或过大"}`), 500
	}
	if out.status == 0 {
		out.status = 200
	}
	return json.RawMessage(out.body.Bytes()), out.status
}
