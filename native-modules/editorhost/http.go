package editorhost

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const endpoint = "/xcsave/editor"

// DraftPlanner supports compound actions such as swapping two equipment slots.
// The document owns normalization; the host still validates the whole result.
type DraftPlanner interface {
	Plan(map[string]Mutation, string, Mutation) (map[string]Mutation, error)
}

type CategoryProvider interface{ Categories() []map[string]any }
type FilterProvider interface{ Filters(string) []map[string]any }

func (h *Handler) categories() []map[string]any {
	if provider, ok := h.work.Doc.(CategoryProvider); ok {
		return provider.Categories()
	}
	return h.spec.Categories
}

type Handler struct {
	mu              sync.Mutex
	spec            Spec
	work            *Workspace
	token, revision string
	draft           map[string]Mutation
	undo, redo      []map[string]Mutation
}

func New(s Spec, c Config, token string) *Handler {
	return &Handler{spec: s, work: Open(s, c), token: token, revision: randomID(), draft: map[string]Mutation{}}
}
func (h *Handler) state(message string) map[string]any {
	return map[string]any{"revision": h.revision, "dirty": len(h.draft) > 0, "changeCount": len(h.draft), "undoCount": len(h.undo), "redoCount": len(h.redo), "message": message}
}
func (h *Handler) revise(s string) map[string]any { h.revision = randomID(); return h.state(s) }
func (h *Handler) entries() ([]Entry, error) {
	if h.work.Doc == nil {
		out := []Entry{}
		for i, s := range h.work.Errors {
			out = append(out, Entry{ID: fmt.Sprint("notice", i), Category: "diagnostics", Title: "导入提示", Description: s})
		}
		return out, nil
	}
	d := h.work.Doc
	if len(h.draft) > 0 {
		var e error
		d, e = d.Updated(h.draft)
		if e != nil {
			return nil, e
		}
	}
	out := d.Entries()
	for i, s := range h.work.Errors {
		out = append(out, Entry{ID: fmt.Sprint("notice", i), Category: "diagnostics", Title: "导入提示", Description: s})
	}
	return out, nil
}
func (h *Handler) catalog() map[string]any {
	cats := []map[string]any{}
	if h.work.Doc != nil {
		cats = append(cats, h.categories()...)
	}
	if len(h.work.Errors) > 0 {
		cats = append(cats, map[string]any{"id": "diagnostics", "name": "导入提示", "group": "存档", "slot": "工作区"})
	}
	return map[string]any{"schemaVersion": 2, "title": h.spec.Title, "description": h.spec.Description, "state": h.state(""), "categories": cats}
}

type query struct {
	CategoryID string `json:"categoryId"`
	Offset     int    `json:"offset"`
	Limit      int    `json:"limit"`
	Search     string `json:"search"`
	Q          string `json:"q"`
	Filter     string `json:"filter"`
}

func (h *Handler) page(q query) (map[string]any, []Entry, error) {
	if q.Search == "" {
		q.Search = q.Q
	}
	if q.Offset < 0 || q.Offset > 100000000 || q.Limit < 1 || q.Limit > 100 || len(q.Search) > 2048 {
		return nil, nil, invalid("分页范围或搜索条件无效")
	}
	valid := q.CategoryID == "diagnostics"
	for _, c := range h.categories() {
		valid = valid || q.CategoryID == c["id"]
	}
	if !valid {
		return nil, nil, invalid("分类不存在，请刷新存档")
	}
	entries, e := h.entries()
	if e != nil {
		return nil, nil, e
	}
	rows := []map[string]any{}
	filters := []map[string]any{}
	if provider, ok := h.work.Doc.(FilterProvider); ok {
		filters = provider.Filters(q.CategoryID)
	}
	filterKnown := q.Filter == ""
	for _, f := range filters {
		filterKnown = filterKnown || f["value"] == q.Filter
	}
	if !filterKnown {
		return nil, nil, invalid("筛选条件无效")
	}
	found := []Entry{}
	term := strings.ToLower(strings.TrimSpace(q.Search))
	for _, r := range entries {
		if q.Filter != "" {
			match := false
			for _, tag := range r.Tags {
				match = match || tag == q.Filter
			}
			if q.Filter == "editable" {
				match = len(r.Actions) > 0
			}
			if q.Filter == "readonly" {
				match = len(r.Actions) == 0
			}
			if !match {
				continue
			}
		}
		if r.Category == q.CategoryID && strings.Contains(strings.ToLower(r.Title+" "+r.Description), term) {
			found = append(found, r)
		}
	}
	total := len(found)
	if q.Offset < len(found) {
		found = found[q.Offset:min(total, q.Offset+q.Limit)]
	} else {
		found = []Entry{}
	}
	for _, r := range found {
		actions := r.Actions
		if actions == nil {
			actions = []map[string]any{}
		}
		properties := r.Properties
		if properties == nil {
			properties = []map[string]any{}
		}
		rows = append(rows, map[string]any{"id": r.ID, "title": r.Title, "description": r.Description, "properties": properties, "actions": actions})
	}
	return map[string]any{"categoryId": q.CategoryID, "offset": q.Offset, "limit": q.Limit, "total": total, "rows": rows, "actions": []any{}, "filters": filters, "state": h.state("")}, found, nil
}

type payload struct {
	WorkspaceID string         `json:"workspaceId"`
	Revision    string         `json:"revision"`
	Query       query          `json:"query"`
	RowID       string         `json:"rowId"`
	ActionID    string         `json:"actionId"`
	Values      map[string]any `json:"values"`
	Operation   string         `json:"operation"`
}

func clone(a map[string]Mutation) map[string]Mutation {
	b := map[string]Mutation{}
	for k, v := range a {
		b[k] = v
	}
	return b
}
func (h *Handler) mutate(path string, p payload) (map[string]any, error) {
	if p.WorkspaceID != h.work.ID || p.WorkspaceID == "" || p.Revision != h.revision {
		return nil, &Error{"工作区或编辑版本已变化，请刷新后重试", 409}
	}
	if h.work.Doc == nil {
		return nil, invalid("缺少符合格式的单一游戏槽")
	}
	switch path {
	case endpoint + "/action":
		_, rows, e := h.page(p.Query)
		if e != nil {
			return nil, e
		}
		allowed := false
		for _, r := range rows {
			if r.ID == p.RowID {
				for _, a := range r.Actions {
					allowed = allowed || a["id"] == p.ActionID
				}
			}
		}
		if !allowed || p.Values == nil {
			return nil, invalid("该动作在当前页不可用，请刷新")
		}
		change := Mutation{p.ActionID, p.Values}
		next := clone(h.draft)
		if planner, ok := h.work.Doc.(DraftPlanner); ok {
			next, e = planner.Plan(next, p.RowID, change)
			if e != nil {
				return nil, e
			}
		} else {
			single, err := h.work.Doc.Updated(map[string]Mutation{p.RowID: change})
			if err != nil {
				return nil, err
			}
			if bytes.Equal(single.Bytes(), h.work.Doc.Bytes()) {
				delete(next, p.RowID)
			} else {
				next[p.RowID] = change
			}
		}
		if _, e = h.work.Doc.Updated(next); e != nil {
			return nil, e
		}
		old, _ := json.Marshal(h.draft)
		updated, _ := json.Marshal(next)
		if bytes.Equal(old, updated) {
			return h.state("当前值已满足这项操作"), nil
		}
		h.undo = append(h.undo, clone(h.draft))
		if len(h.undo) > 20 {
			h.undo = h.undo[len(h.undo)-20:]
		}
		h.redo = nil
		h.draft = next
		return h.revise("已暂存修改"), nil
	case endpoint + "/history":
		switch p.Operation {
		case "undo":
			if len(h.undo) == 0 {
				return nil, invalid("没有可用的历史修改")
			}
			h.redo = append(h.redo, clone(h.draft))
			h.draft = h.undo[len(h.undo)-1]
			h.undo = h.undo[:len(h.undo)-1]
		case "redo":
			if len(h.redo) == 0 {
				return nil, invalid("没有可用的历史修改")
			}
			h.undo = append(h.undo, clone(h.draft))
			h.draft = h.redo[len(h.redo)-1]
			h.redo = h.redo[:len(h.redo)-1]
		default:
			return nil, invalid("历史操作无效")
		}
		return h.revise("历史修改已切换"), nil
	case endpoint + "/save":
		if len(h.draft) > 0 {
			if e := h.work.Persist(h.draft); e != nil {
				return nil, e
			}
		}
		h.draft = map[string]Mutation{}
		h.undo = nil
		h.redo = nil
		return h.revise("已保存并回读核对"), nil
	}
	return nil, &Error{"编辑器接口不存在", 404}
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	reply := func(status int, data any) { w.WriteHeader(status); _ = json.NewEncoder(w).Encode(data) }
	if h.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+h.token)) != 1 {
		reply(401, map[string]any{"error": "会话认证失败"})
		return
	}
	if r.Header.Get("X-XCSAVE-Editor-Protocol") != "2" {
		reply(400, map[string]any{"error": "需要编辑器协议 v2"})
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	path := strings.TrimRight(r.URL.Path, "/")
	var result any
	var e error
	if r.Method == "GET" {
		switch path {
		case endpoint:
			result = h.catalog()
		case endpoint + "/page":
			q := r.URL.Query()
			offset, err1 := strconv.Atoi(q.Get("offset"))
			limit, err2 := strconv.Atoi(q.Get("limit"))
			if q.Get("offset") == "" {
				offset = 0
				err1 = nil
			}
			if q.Get("limit") == "" {
				limit = 40
				err2 = nil
			}
			if err1 != nil || err2 != nil {
				e = invalid("分页范围无效")
			} else {
				result, _, e = h.page(query{CategoryID: q.Get("categoryId"), Offset: offset, Limit: limit, Search: q.Get("q"), Filter: q.Get("filter")})
			}
		default:
			e = &Error{"编辑器接口不存在", 404}
		}
	} else if r.Method == "POST" {
		if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
			e = &Error{"此接口需要 JSON 请求", 415}
		} else {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			decoder := json.NewDecoder(r.Body)
			var p payload
			if err := decoder.Decode(&p); err != nil {
				e = invalid("请求参数无效")
			} else {
				var extra any
				if decoder.Decode(&extra) != io.EOF {
					e = invalid("请求参数无效")
				} else {
					result, e = h.mutate(path, p)
				}
			}
		}
	} else {
		e = &Error{"请求方法无效", 405}
	}
	if e != nil {
		status := 400
		message := e.Error()
		var known *Error
		if errors.As(e, &known) {
			status = known.Status
		} else if errors.Is(e, os.ErrPermission) || errors.Is(e, os.ErrNotExist) {
			status = 500
			message = "工作区读写失败，请检查文件是否移动或权限变更"
		}
		reply(status, map[string]any{"error": message})
		return
	}
	reply(200, result)
}
func Main(spec Spec) {
	token := os.Getenv("XCSAVE_MODULE_TOKEN")
	if token == "" {
		fmt.Fprintln(os.Stderr, "缺少客户端会话认证")
		os.Exit(1)
	}
	port, e := strconv.Atoi(os.Getenv("XCSAVE_PORT"))
	if e != nil || port < 1 || port > 65535 {
		fmt.Fprintln(os.Stderr, "无效的回环端口")
		os.Exit(1)
	}
	listener, e := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if e != nil {
		fmt.Fprintln(os.Stderr, "无法监听模块端口")
		os.Exit(1)
	}
	server := &http.Server{Handler: New(spec, Environment(), token), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); _ = server.Close() }()
	_ = server.Serve(listener)
}
