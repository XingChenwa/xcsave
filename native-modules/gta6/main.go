package gta6

import (
	"bytes"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	xcengine "xcsave/native-modules/gta6/engine"
	"xcsave/native-modules/gta6/ps5format"
)

const maxRequestBytes = 1 << 20 // 1 MiB, per standard editor protocol

type server struct {
	mu        sync.Mutex
	assetsDir string
	rootPath  string
	workspace string
	token     string

	data    *xcengine.Data
	state   *workspaceState
	doc     *builtDoc
	frags   fragmentCache
	loaded  bool
	buildEr error
	paged   *pagedState
}

func newServer(assetsDir, rootPath, workspace, token string) *server {
	return &server{
		assetsDir: assetsDir,
		rootPath:  rootPath,
		workspace: workspace,
		token:     token,
		frags:     fragmentCache{},
	}
}

// rebuild reloads the workspace from disk and regenerates the document.
// Callers must hold s.mu.
func (s *server) rebuild() error {
	if s.data == nil {
		data, err := xcengine.LoadData(s.assetsDir)
		if err != nil {
			s.buildEr = fmt.Errorf("无法加载引擎数据：%v", err)
			s.doc = buildStatusDocument(s.buildEr.Error())
			return s.buildEr
		}
		s.data = data
	}
	ws, err := loadWorkspace(s.rootPath, s.workspace, s.assetsDir, s.data)
	if err != nil {
		s.state = nil
		s.buildEr = err
		s.doc = buildStatusDocument(err.Error())
		return err
	}
	s.state = ws
	s.buildEr = nil
	s.doc = buildDocument(ws, s.frags)
	s.loaded = true
	return nil
}

// ensureLoaded loads the workspace lazily on the first request.
func (s *server) ensureLoaded() {
	if s.loaded || s.doc != nil {
		return
	}
	s.loaded = true
	_ = s.rebuild()
}

func (s *server) authorized(r *http.Request) bool {
	if s.token == "" {
		return false
	}
	expected := "Bearer " + s.token
	got := r.Header.Get("Authorization")
	return hmac.Equal([]byte(got), []byte(expected))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(body); err != nil {
		http.Error(w, `{"error":"响应编码失败"}`, http.StatusInternalServerError)
		return
	}
	raw := bytes.TrimRight(buf.Bytes(), "\n")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(raw)))
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "模块会话无效")
		return
	}
	if r.Header.Get("X-XCSAVE-Editor-Protocol") == "2" {
		s.servePaged(w, r)
		return
	}
	s.mu.Lock()
	pagedActive := s.paged != nil
	s.mu.Unlock()
	if pagedActive {
		writeError(w, http.StatusUpgradeRequired, "本会话使用分页标准编辑器，请使用支持协议 v2 的客户端")
		return
	}
	if r.URL.Path != "/xcsave/editor" {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.handleGet(w, r)
	case http.MethodPost:
		s.handlePost(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
	}
}

func (s *server) handleGet(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoaded()
	doc := s.doc.Doc
	raw, err := json.Marshal(doc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "文档编码失败")
		return
	}
	if len(raw) > maxRequestBytes {
		writeError(w, http.StatusInternalServerError, "文档超出 1 MiB 限制")
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func friendlyEngineError(err error) string {
	var engErr *xcengine.EngineError
	if errors.As(err, &engErr) {
		switch engErr.Code {
		case "bad_value":
			if engErr.Detail != "" {
				return "取值无效：" + engErr.Detail
			}
			return "取值无效"
		case "bad_request":
			if engErr.Detail != "" {
				return "请求无效：" + engErr.Detail
			}
			return "请求无效"
		case "layout_changed":
			return "存档数据结构与已验证版本不同，无法写入该项"
		case "no_slot":
			return "存档槽位不存在"
		case "not_open":
			return "存档未打开"
		case "io_error":
			return "读写存档失败：" + engErr.Detail
		default:
			if engErr.Detail != "" {
				return engErr.Detail
			}
			return engErr.Code
		}
	}
	return err.Error()
}

func (s *server) handlePost(w http.ResponseWriter, r *http.Request) {
	limited := http.MaxBytesReader(w, r.Body, maxRequestBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求大小无效或超过 1 MiB")
		return
	}
	if len(body) == 0 || len(body) > maxRequestBytes {
		writeError(w, http.StatusBadRequest, "请求大小无效")
		return
	}
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 格式无效")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoaded()

	if s.doc == nil || s.doc.Workspace == nil || len(s.doc.Workspace.Slots) == 0 {
		reason := "当前工作区没有可编辑的 GTA VI 存档"
		if s.doc != nil {
			if s.doc.NoSlotReason != "" {
				reason = s.doc.NoSlotReason
			}
			if ws := s.doc.Workspace; ws != nil && len(ws.Skipped) > 0 && s.doc.NoSlotReason == "" {
				reason = "未找到可编辑的 GTA VI 存档：" + strings.Join(ws.Skipped, "；")
			}
		} else if s.buildEr != nil {
			reason = s.buildEr.Error()
		}
		writeError(w, http.StatusBadRequest, reason)
		return
	}
	doc := s.doc
	ws := doc.Workspace

	// 1. Workspace identity.
	wsPost, _ := payload["workspaceId"].(string)
	if wsPost != s.workspace {
		writeError(w, http.StatusBadRequest, "工作区不匹配")
		return
	}
	valuesRaw, ok := payload["values"].(map[string]any)
	if !ok || valuesRaw == nil {
		writeError(w, http.StatusBadRequest, "字段不完整或包含未知字段")
		return
	}
	if len(valuesRaw) != len(doc.Fields) {
		writeError(w, http.StatusBadRequest, "字段不完整或包含未知字段")
		return
	}
	for id := range valuesRaw {
		if _, exists := doc.Fields[id]; !exists {
			writeError(w, http.StatusBadRequest, "字段不完整或包含未知字段")
			return
		}
	}

	// 2. Validate every field (type, range, read-only) and collect typed values.
	typed := make(map[string]any, len(doc.Fields))
	for id, rec := range doc.Fields {
		raw, exists := valuesRaw[id]
		if !exists {
			writeError(w, http.StatusBadRequest, "字段不完整或包含未知字段")
			return
		}
		val, err := validatePostedValue(rec, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("字段「%s」%s", rec.Label, err.Error()))
			return
		}
		if rec.ReadOnly {
			if !valuesEqual(val, rec.Value) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("字段「%s」为只读", rec.Label))
				return
			}
		}
		typed[id] = val
	}

	// 3. Build engine operations for changed fields only.
	changedByBinding := map[*binding]map[string]any{}
	changedCount := 0
	for _, bind := range doc.Bindings {
		for _, bf := range bind.Fields {
			if bf.Rec == nil {
				continue
			}
			rec, kept := doc.Fields[bf.Rec.ID]
			if !kept || rec != bf.Rec {
				continue
			}
			newVal := typed[rec.ID]
			if valuesEqual(newVal, rec.Value) {
				continue
			}
			if changedByBinding[bind] == nil {
				changedByBinding[bind] = map[string]any{}
			}
			changedByBinding[bind][bf.Key] = newVal
			changedCount++
		}
	}
	if changedCount == 0 {
		out := doc.Doc
		out.Message = "没有需要保存的修改"
		writeJSON(w, http.StatusOK, out)
		return
	}
	opsBySlot := map[string][]map[string]any{}
	for _, bind := range doc.Bindings {
		changes, ok := changedByBinding[bind]
		if !ok {
			continue
		}
		op := map[string]any{"action": bind.Action}
		for k, v := range bind.Base {
			op[k] = v
		}
		for _, bf := range bind.Fields {
			if v, changed := changes[bf.Key]; changed {
				op[bf.Key] = v
			} else {
				op[bf.Key] = bf.Value
			}
		}
		opsBySlot[bind.SlotKey] = append(opsBySlot[bind.SlotKey], op)
	}

	// 4. Integrity: workspace manifest, SFO and original file hashes.
	manifest, err := readWorkspaceManifest(ws.Root)
	if err != nil {
		writeError(w, http.StatusConflict, "工作区已变更，请重新打开："+err.Error())
		return
	}
	if manifest.ID != s.workspace {
		writeError(w, http.StatusConflict, "工作区已变更，请重新打开")
		return
	}
	changedSlots := make([]*saveSlot, 0)
	for _, slot := range ws.Slots {
		ops := opsBySlot[slot.Key]
		if len(ops) == 0 {
			continue
		}
		folder := filepath.Join(ws.Root, slot.Image.Prefix, slot.Image.Leaf)
		if err := checkImageSFO(ws.Root, folder); err != nil {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s：%s", slot.Image.Prefix, err.Error()))
			return
		}
		sum, err := hashFile(slot.AbsPath)
		if err != nil {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s 无法读取：%v", slot.RelPath, err))
			return
		}
		if sum != slot.SHA256 {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s 已被外部修改，请重新打开编辑器", slot.RelPath))
			return
		}
		changedSlots = append(changedSlots, slot)
	}

	// 5. Apply into the Go engines. Any failure reloads all state from disk.
	reload := func() {
		_ = s.rebuild()
	}
	for _, slot := range changedSlots {
		ops := opsBySlot[slot.Key]
		if _, err := slot.Engine.Apply(slot.EngineSlot, ops); err != nil {
			reload()
			writeError(w, http.StatusBadRequest, "保存失败："+friendlyEngineError(err))
			return
		}
	}

	// 6. Encode new file contents in each slot's original container format.
	type writePlan struct {
		slot *saveSlot
		out  []byte
	}
	plans := make([]writePlan, 0, len(changedSlots))
	for _, slot := range changedSlots {
		jsav, err := slot.Engine.SlotBytes(slot.EngineSlot)
		if err != nil {
			reload()
			writeError(w, http.StatusInternalServerError, "保存失败：无法读取修改结果")
			return
		}
		var out []byte
		switch slot.Format {
		case "ASAV":
			out, err = ps5format.EncodeStory(jsav, slot.Template, slot.Leaf)
			if err != nil {
				reload()
				writeError(w, http.StatusInternalServerError, "保存失败：ASAV 重新封装失败（"+err.Error()+"）")
				return
			}
			decoded, err := ps5format.Decode(out)
			if err != nil || !bytes.Equal(decoded, jsav) {
				reload()
				writeError(w, http.StatusInternalServerError, "保存失败：ASAV 封装回读校验失败")
				return
			}
		default:
			if _, err := xcengine.NewDocument(jsav, true); err != nil {
				reload()
				writeError(w, http.StatusInternalServerError, "保存失败：JSAV 校验失败（"+err.Error()+"）")
				return
			}
			out = jsav
		}
		plans = append(plans, writePlan{slot: slot, out: out})
	}

	// 7. Atomic write with rollback on failure.
	backups := make(map[string][]byte, len(plans))
	for _, plan := range plans {
		orig, err := os.ReadFile(plan.slot.AbsPath)
		if err != nil {
			reload()
			writeError(w, http.StatusInternalServerError, "保存失败：无法读取原文件")
			return
		}
		backups[plan.slot.AbsPath] = orig
	}
	written := make([]*saveSlot, 0, len(plans))
	for _, plan := range plans {
		if err := writeFileAtomic(plan.slot.AbsPath, plan.out); err != nil {
			for _, done := range written {
				_ = os.WriteFile(done.AbsPath, backups[done.AbsPath], 0o644)
			}
			reload()
			writeError(w, http.StatusInternalServerError, "保存失败：写入文件失败（"+err.Error()+"），已恢复原文件")
			return
		}
		written = append(written, plan.slot)
	}

	// 8. Reload from disk and return the fresh document.
	if err := s.rebuild(); err != nil {
		writeError(w, http.StatusInternalServerError, "文件已写入，但重新读取失败："+err.Error())
		return
	}
	out := s.doc.Doc
	out.Message = fmt.Sprintf("已保存 %d 项修改，写入 %d 个存档槽位", changedCount, len(written))
	writeJSON(w, http.StatusOK, out)
}

func validatePostedValue(rec *fieldRec, raw any) (any, error) {
	switch rec.Type {
	case "integer":
		n, ok := asInt64(raw)
		if !ok {
			return nil, errors.New("需要整数")
		}
		if minRaw, has := rec.Def["min"]; has {
			if lo, ok := asInt64(minRaw); ok && n < lo {
				return nil, fmt.Errorf("不能小于 %d", lo)
			}
		}
		if maxRaw, has := rec.Def["max"]; has {
			if hi, ok := asInt64(maxRaw); ok && n > hi {
				return nil, fmt.Errorf("不能大于 %d", hi)
			}
		}
		return n, nil
	case "number":
		f, ok := asFloat64(raw)
		if !ok {
			return nil, errors.New("需要数字")
		}
		if minRaw, has := rec.Def["min"]; has {
			if lo, ok := asFloat64(minRaw); ok && f < lo {
				return nil, fmt.Errorf("不能小于 %v", lo)
			}
		}
		if maxRaw, has := rec.Def["max"]; has {
			if hi, ok := asFloat64(maxRaw); ok && f > hi {
				return nil, fmt.Errorf("不能大于 %v", hi)
			}
		}
		return f, nil
	case "text":
		str, ok := raw.(string)
		if !ok {
			return nil, errors.New("需要文本")
		}
		if maxLenRaw, has := rec.Def["maxLength"]; has {
			if maxLen, ok := asInt64(maxLenRaw); ok && maxLen > 0 {
				if int64(len([]rune(str))) > maxLen {
					return nil, fmt.Errorf("长度不能超过 %d 个字符", maxLen)
				}
			}
		}
		if len(str) > 65536 {
			return nil, errors.New("文本超过 65536 字节上限")
		}
		return str, nil
	case "boolean":
		b, ok := raw.(bool)
		if !ok {
			return nil, errors.New("需要布尔值")
		}
		return b, nil
	case "select":
		str, ok := raw.(string)
		if !ok {
			return nil, errors.New("需要选项值")
		}
		allowed := false
		for _, opt := range mapSlice(rec.Def["options"]) {
			if v, _ := opt["value"].(string); v == str {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, errors.New("不是有效的选项")
		}
		return str, nil
	}
	return nil, errors.New("未知字段类型")
}

func valuesEqual(a, b any) bool {
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	return a == b
}

func checkImageSFO(root, folder string) error {
	sfoPath := filepath.Join(folder, "sce_sys", "param.sfo")
	realSFO, err := filepath.EvalSymlinks(sfoPath)
	if err != nil || !withinRoot(root, realSFO) {
		return errors.New("缺少有效的 sce_sys/param.sfo，已停止写入该镜像")
	}
	info, err := os.Stat(realSFO)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("sce_sys/param.sfo 无效，已停止写入该镜像")
	}
	return nil
}

func resolveAssetsDir() (string, error) {
	var candidates []string
	if dir := strings.TrimSpace(os.Getenv("XCSAVE_MODULE_DIR")); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "assets"), dir)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "assets"),
			filepath.Join(exeDir, "..", "assets"),
			filepath.Join(exeDir, "..", "..", "assets"),
			filepath.Join(exeDir, "..", "..", "..", "assets"),
		)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "assets"),
			filepath.Join(cwd, "..", "assets"),
		)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(filepath.Join(candidate, "game_data.json.gz")); err == nil && !info.IsDir() {
			abs, err := filepath.Abs(candidate)
			if err == nil {
				return abs, nil
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("找不到引擎资产 assets/game_data.json.gz")
}

func Main() {
	portFlag := flag.String("port", "", "listen port (defaults to XCSAVE_PORT)")
	flag.Parse()

	port := strings.TrimSpace(*portFlag)
	if port == "" {
		port = strings.TrimSpace(os.Getenv("XCSAVE_PORT"))
	}
	if port == "" {
		log.Fatal("缺少监听端口（XCSAVE_PORT 或 --port）")
	}
	token := os.Getenv("XCSAVE_MODULE_TOKEN")
	if token == "" {
		log.Fatal("缺少 XCSAVE_MODULE_TOKEN")
	}
	assetsDir, err := resolveAssetsDir()
	if err != nil {
		log.Fatal(err)
	}
	srv := newServer(assetsDir, strings.TrimSpace(os.Getenv("XCSAVE_WORKSPACE_PATH")), strings.TrimSpace(os.Getenv("XCSAVE_WORKSPACE_ID")), token)
	httpServer := &http.Server{
		Addr:              "127.0.0.1:" + port,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
	}
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
