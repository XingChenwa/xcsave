package gta6

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	xcengine "xcsave/native-modules/gta6/engine"
	p "xcsave/native-modules/gta6/protocol"
	"xcsave/native-modules/gta6/ps5format"
)

type editorDelta struct {
	Slot          *saveSlot
	Before, After []byte
}
type pagedConflictError string

func (e pagedConflictError) Error() string { return string(e) }

type pagedState struct {
	Revision   uint64
	Saved      map[string][32]byte
	Undo, Redo []editorDelta
}

func (s *server) loadPaged() error {
	if s.paged != nil {
		return s.buildEr
	}
	s.paged = &pagedState{Revision: 1, Saved: map[string][32]byte{}}
	if s.data == nil {
		data, err := xcengine.LoadData(s.assetsDir)
		if err != nil {
			s.buildEr = err
			return err
		}
		s.data = data
	}
	if s.state == nil {
		ws, err := loadWorkspace(s.rootPath, s.workspace, s.assetsDir, s.data)
		if err != nil {
			s.buildEr = err
			return err
		}
		s.state = ws
	}
	for _, slot := range s.state.Slots {
		raw, err := slot.Engine.SlotBytes(slot.EngineSlot)
		if err != nil {
			return err
		}
		s.paged.Saved[slot.Key] = sha256.Sum256(raw)
	}
	return nil
}
func (s *server) editorState(message string) p.EditorState {
	count := 0
	if s.state != nil {
		for _, slot := range s.state.Slots {
			raw, _ := slot.Engine.SlotBytes(slot.EngineSlot)
			if sha256.Sum256(raw) != s.paged.Saved[slot.Key] {
				count++
			}
		}
	}
	return p.EditorState{Revision: strconv.FormatUint(s.paged.Revision, 10), Dirty: count > 0, ChangeCount: count, UndoCount: len(s.paged.Undo), RedoCount: len(s.paged.Redo), Message: message}
}
func (s *server) catalog() p.FormDocument {
	st := s.editorState("")
	doc := p.FormDocument{SchemaVersion: 2, Title: "GTA VI 标准编辑器", Description: "原 Go 引擎 · 按页加载 · 操作暂存，保存后写回原存档格式", State: &st, Categories: []p.EditorCategory{}}
	if s.state != nil {
		for i, slot := range s.state.Slots {
			sections := slot.Engine.Sections()
			groups := map[string]string{}
			for _, g := range sections.Groups {
				for _, id := range g.Sections {
					groups[id] = g.Zh
				}
			}
			for _, sec := range sections.Sections {
				doc.Categories = append(doc.Categories, p.EditorCategory{ID: fmt.Sprintf("c.s%d.%s", i, sec.ID), Slot: slot.Label, Group: groups[sec.ID], Name: sec.Zh, Icon: sec.Icon})
			}
			// Detail destinations are discoverable from the catalog and action targets.
			for _, sec := range []string{"vehicle", "garagecustom", "garageparts", "outfit", "clothes", "kits"} {
				doc.Categories = append(doc.Categories, p.EditorCategory{ID: fmt.Sprintf("c.s%d.%s", i, sec), Slot: slot.Label, Group: "详情", Name: sec})
			}
		}
	}
	if len(doc.Categories) == 0 {
		doc.Categories = []p.EditorCategory{{ID: "status", Name: "工作区状态"}}
		if s.buildEr != nil {
			doc.Description = s.buildEr.Error()
		} else if s.state != nil {
			doc.Description = "没有可编辑的剧情存档。" + strings.Join(s.state.Skipped, "；")
		}
	}
	doc.Description += "\nxcsave 标准编辑器。"
	doc.Categories = append(doc.Categories, p.EditorCategory{ID: "portable-credits", Name: "作者与许可", Group: "关于"})
	return doc
}
func label(v any) string {
	if v == nil {
		return ""
	}
	if m, ok := v.(map[string]any); ok {
		if zh, ok := m["zh"]; ok {
			return fmt.Sprint(zh)
		}
		if en, ok := m["en"]; ok {
			return fmt.Sprint(en)
		}
	}
	return fmt.Sprint(v)
}
func maps(v any) []map[string]any {
	switch a := v.(type) {
	case []map[string]any:
		return a
	case []any:
		out := []map[string]any{}
		for _, x := range a {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}
func (s *server) querySlot(q p.EditorQuery) (*saveSlot, string, error) {
	parts := strings.Split(q.CategoryID, ".")
	if len(parts) != 3 || parts[0] != "c" || !strings.HasPrefix(parts[1], "s") {
		return nil, "", fmt.Errorf("分类不存在")
	}
	i, err := strconv.Atoi(parts[1][1:])
	if err != nil || s.state == nil || i < 0 || i >= len(s.state.Slots) {
		return nil, "", fmt.Errorf("存档槽不存在")
	}
	valid := false
	for _, c := range s.catalog().Categories {
		if c.ID == q.CategoryID {
			valid = true
			break
		}
	}
	if !valid {
		return nil, "", fmt.Errorf("分类不存在")
	}
	return s.state.Slots[i], parts[2], nil
}

type commandBinding struct {
	Source map[string]any
	Fields []map[string]any
	Slot   *saveSlot
}

func (s *server) command(q p.EditorQuery, slot *saveSlot, source map[string]any, index int) (p.EditorCommand, commandBinding) {
	a := p.EditorCommand{ID: fmt.Sprintf("a%d", index), Label: label(source["label"]), Fields: []p.EditorParameter{}, Values: map[string]any{}, Mutates: true}
	b := commandBinding{Source: source, Slot: slot, Fields: maps(source["fields"])}
	if goTo, ok := source["go"].(string); ok {
		target := q
		prefix := q.CategoryID[:strings.LastIndex(q.CategoryID, ".")+1]
		target.CategoryID = prefix + goTo
		target.Offset = 0
		target.Search = ""
		target.Filter = ""
		target.Params = map[string]string{}
		if body, ok := source["body"].(map[string]any); ok {
			for k, v := range body {
				if k == "q" {
					target.Search = fmt.Sprint(v)
				} else if k == "category" {
					target.Filter = fmt.Sprint(v)
				} else {
					target.Params[k] = fmt.Sprint(v)
				}
			}
		}
		a.Target = &target
		a.Mutates = false
		return a, b
	}
	action, _ := source["action"].(string)
	if action == "" {
		a.Disabled = "引擎未提供此操作"
	}
	if action == "compare_slots" || action == "preset_restore" || action == "preset_delete" {
		a.Disabled = "此操作尚未由 Go 引擎实现"
	}
	if action == "preset_save" {
		a.Mutates = false
		a.Fields = []p.EditorParameter{{FormField: p.FormField{ID: "file", Label: "预设存档文件", Type: "text", Required: true}, Picker: "save-file"}}
		a.Values = map[string]any{"file": ""}
		b.Fields = nil
		return a, b
	}
	if v, _ := source["experimental"].(bool); v {
		a.Confirm = "此操作会修改存档数据。请确认已保留备份。"
	}
	for i, f := range b.Fields {
		id := fmt.Sprintf("p%d", i)
		field := p.EditorParameter{FormField: p.FormField{ID: id, Label: label(f["label"]), Type: "text"}}
		v := f["value"]
		kind := label(f["type"])
		switch kind {
		case "bool":
			field.Type = "boolean"
		case "int":
			field.Type = "integer"
		case "number":
			field.Type = "number"
		case "json", "multiline":
			field.Control = "textarea"
			if kind == "json" {
				raw, _ := json.Marshal(v)
				v = string(raw)
			}
		}
		if kind == "int" {
			lo, hi := number(f["min"]), number(f["max"])
			if (lo != nil && *lo < -9007199254740991) || (hi != nil && *hi > 9007199254740991) {
				field.Type = "text"
				v = fmt.Sprint(v)
			} else {
				field.Min = lo
				field.Max = hi
			}
		}
		if kind == "number" {
			field.Min = number(f["min"])
			field.Max = number(f["max"])
		}
		choices := maps(f["choices"])
		if len(choices) > 0 {
			field.Type = "select"
			field.Control = ""
			field.Min = nil
			field.Max = nil
			field.Picker = "catalog"
			v = ""
			for n, c := range choices {
				if fmt.Sprint(c["value"]) == fmt.Sprint(f["value"]) {
					v = strconv.Itoa(n)
					field.Help = "当前：" + label(c["label"])
					break
				}
			}
		}
		if v == nil {
			v = ""
		}
		a.Fields = append(a.Fields, field)
		a.Values[id] = v
	}
	if action == "garage_import_file" || action == "garage_export_file" {
		picker := "file"
		if action == "garage_export_file" {
			picker = "save-file"
			a.Mutates = false
		}
		a.Fields = append(a.Fields, p.EditorParameter{FormField: p.FormField{ID: "file", Label: "车辆 JSON 文件", Type: "text", Required: true}, Picker: picker})
		a.Values["file"] = ""
	}
	return a, b
}
func number(v any) *float64 {
	if v == nil {
		return nil
	}
	f, err := strconv.ParseFloat(fmt.Sprint(v), 64)
	if err != nil {
		return nil
	}
	return &f
}
func (s *server) page(q p.EditorQuery) (p.EditorPage, map[string]commandBinding, error) {
	out := p.EditorPage{CategoryID: q.CategoryID, State: s.editorState(""), Offset: q.Offset, Limit: 40, Rows: []p.EditorRow{}, Actions: []p.EditorCommand{}}
	if q.Limit > 0 && q.Limit < 40 {
		out.Limit = q.Limit
	}
	bindings := map[string]commandBinding{}
	if err := p.ValidateEditorQuery(q); err != nil {
		return out, nil, err
	}
	if q.CategoryID == "portable-credits" {
		out.Rows = []p.EditorRow{
			{ID: "attribution", Title: "xcsave 标准编辑器", Actions: []p.EditorCommand{}},
			{ID: "modified", Title: "本机标准编辑器", Description: "通用版使用标准编辑器界面与 Go 引擎。原网页界面和在线 3D 预览请使用原桌面版本。", Actions: []p.EditorCommand{}},
			{ID: "license", Title: "GPL v3 与 NOTICE", Description: "完整授权文件与可构建源码随包交付。", Actions: []p.EditorCommand{}},
		}
		out.Total = len(out.Rows)
		if q.Offset >= out.Total {
			out.Rows = []p.EditorRow{}
		} else {
			out.Rows = out.Rows[q.Offset:min(out.Total, q.Offset+out.Limit)]
		}
		return out, bindings, nil
	}
	if q.CategoryID == "status" {
		out.Note = s.catalog().Description
		return out, bindings, nil
	}
	slot, section, err := s.querySlot(q)
	if err != nil {
		return out, nil, err
	}
	query := map[string]string{"offset": strconv.Itoa(q.Offset), "q": q.Search, "category": q.Filter}
	for k, v := range q.Params {
		query[k] = v
	}
	delete(query, "_unpaged")
	view, err := slot.Engine.View(slot.EngineSlot, section, query)
	if section == "gamedb" {
		out.Note = "原 Go 引擎尚未实现游戏数据库视图；此分类不受字段数量限制。"
		return out, bindings, nil
	}
	if err != nil {
		return out, nil, err
	}
	out.Total, _ = strconv.Atoi(fmt.Sprint(view["total"]))
	out.Note = label(view["note"])
	adapt := func(src []map[string]any, rowID string) []p.EditorCommand {
		dest := []p.EditorCommand{}
		for i, a := range src {
			c, b := s.command(q, slot, a, i)
			dest = append(dest, c)
			bindings[rowID+"/"+c.ID] = b
		}
		return dest
	}
	out.Actions = adapt(maps(view["tools"]), "")
	for i, r := range maps(view["rows"]) {
		if i >= out.Limit {
			break
		}
		id := fmt.Sprintf("r%d", q.Offset+i)
		row := p.EditorRow{ID: id, Title: label(r["title"]), Description: label(r["subtitle"]), Actions: adapt(maps(r["actions"]), id)}
		out.Rows = append(out.Rows, row)
	}
	for _, f := range maps(view["categories"]) {
		out.Filters = append(out.Filters, p.FormOption{Label: label(f["label"]), Value: fmt.Sprint(f["value"])})
	}
	if err = p.ValidateEditorPage(out, q); err != nil {
		return out, nil, err
	}
	return out, bindings, nil
}
func (s *server) cloneSlot(slot *saveSlot, raw []byte) (*xcengine.Engine, string, error) {
	e := xcengine.NewShared(s.assetsDir, s.data)
	slots, err := e.OpenBytes(slot.Leaf, raw)
	if err != nil || len(slots) == 0 {
		return nil, "", fmt.Errorf("无法解析工作副本：%v", err)
	}
	sfo, err := os.ReadFile(filepath.Join(s.state.Root, slot.Image.Prefix, slot.Image.Leaf, "sce_sys", "param.sfo"))
	if err != nil {
		return nil, "", err
	}
	e.SetSFO(sfo)
	return e, slots[0].File, nil
}
func trimHistory(in []editorDelta) []editorDelta {
	size := 0
	start := len(in)
	for i := len(in) - 1; i >= 0; i-- {
		size += len(in[i].Before) + len(in[i].After)
		if size > 8<<20 || len(in)-i > 32 {
			break
		}
		start = i
	}
	return append([]editorDelta(nil), in[start:]...)
}
func (s *server) applyCommand(b commandBinding, a p.EditorCommand, in p.EditorInvocation) error {
	if err := p.ValidateEditorArguments(a, in.Values); err != nil {
		return err
	}
	op := map[string]any{}
	if base, ok := b.Source["body"].(map[string]any); ok {
		for k, v := range base {
			op[k] = v
		}
	}
	op["action"] = b.Source["action"]
	if v, _ := b.Source["experimental"].(bool); v {
		op["experimental"] = true
	}
	for i, f := range b.Fields {
		id := label(f["key"])
		v := in.Values[fmt.Sprintf("p%d", i)]
		choices := maps(f["choices"])
		if len(choices) > 0 {
			n, err := strconv.Atoi(label(v))
			if err != nil || n < 0 || n >= len(choices) {
				return fmt.Errorf("目录选项已变化")
			}
			v = choices[n]["value"]
		} else if label(f["type"]) == "int" {
			n, err := strconv.ParseInt(label(v), 10, 64)
			if err != nil {
				return fmt.Errorf("%s 需要有效整数", id)
			}
			lo, hi := number(f["min"]), number(f["max"])
			if (lo != nil && float64(n) < *lo) || (hi != nil && float64(n) > *hi) {
				return fmt.Errorf("%s 超出范围", id)
			}
			v = n
		} else if label(f["type"]) == "json" {
			var obj any
			dec := json.NewDecoder(strings.NewReader(label(v)))
			dec.UseNumber()
			if err := dec.Decode(&obj); err != nil {
				return err
			}
			v = obj
		}
		op[id] = v
	}
	action := label(op["action"])
	if action == "preset_save" {
		raw, err := b.Slot.Engine.SlotBytes(b.Slot.EngineSlot)
		if err != nil {
			return err
		}
		if b.Slot.Format == "ASAV" {
			raw, err = ps5format.EncodeStory(raw, b.Slot.Template, b.Slot.Leaf)
			if err != nil {
				return err
			}
		}
		return writeFileAtomic(label(in.Values["file"]), raw)
	}
	if action == "garage_export_file" {
		raw, err := b.Slot.Engine.VehicleJSON(b.Slot.EngineSlot, op)
		if err != nil {
			return err
		}
		return writeFileAtomic(label(in.Values["file"]), raw)
	}
	if action == "garage_import_file" {
		f, err := os.Open(label(in.Values["file"]))
		if err != nil {
			return err
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
		if err != nil || len(raw) > 8<<20 {
			return fmt.Errorf("车辆文件超出 8 MiB")
		}
		op["action"] = "garage_import"
		op["experimental"] = true
		op["text"] = string(raw)
	}
	before, err := b.Slot.Engine.SlotBytes(b.Slot.EngineSlot)
	if err != nil {
		return err
	}
	e, key, err := s.cloneSlot(b.Slot, before)
	if err != nil {
		return err
	}
	if _, err = e.Apply(key, []map[string]any{op}); err != nil {
		return friendlyEngineErrorValue(err)
	}
	after, err := e.SlotBytes(key)
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		return nil
	}
	b.Slot.Engine = e
	b.Slot.EngineSlot = key
	s.paged.Undo = trimHistory(append(s.paged.Undo, editorDelta{Slot: b.Slot, Before: before, After: after}))
	s.paged.Redo = nil
	s.paged.Revision++
	return nil
}
func friendlyEngineErrorValue(err error) error { return fmt.Errorf("%s", friendlyEngineError(err)) }
func (s *server) savePaged() error {
	ws := s.state
	if ws == nil {
		return fmt.Errorf("没有可保存的存档")
	}
	manifest, err := readWorkspaceManifest(ws.Root)
	if err != nil || manifest.ID != s.workspace {
		return pagedConflictError("工作区已变更，请重新打开")
	}
	type plan struct {
		slot           *saveSlot
		old, out, jsav []byte
	}
	plans := []plan{}
	for _, slot := range ws.Slots {
		jsav, err := slot.Engine.SlotBytes(slot.EngineSlot)
		if err != nil {
			return err
		}
		if sha256.Sum256(jsav) == s.paged.Saved[slot.Key] {
			continue
		}
		if err = checkImageSFO(ws.Root, filepath.Join(ws.Root, slot.Image.Prefix, slot.Image.Leaf)); err != nil {
			return err
		}
		old, err := os.ReadFile(slot.AbsPath)
		if err != nil {
			return err
		}
		if sha256.Sum256(old) != slot.SHA256 {
			return pagedConflictError(fmt.Sprintf("%s 已被外部修改，未写入任何文件", slot.RelPath))
		}
		out := jsav
		if slot.Format == "ASAV" {
			out, err = ps5format.EncodeStory(jsav, slot.Template, slot.Leaf)
			if err != nil {
				return err
			}
			check, e := ps5format.Decode(out)
			if e != nil || !bytes.Equal(check, jsav) {
				return fmt.Errorf("ASAV 封装回读失败")
			}
		} else if _, err = xcengine.NewDocument(jsav, true); err != nil {
			return err
		}
		plans = append(plans, plan{slot, old, out, jsav})
	}
	for i, v := range plans {
		if err = writeFileAtomic(v.slot.AbsPath, v.out); err != nil {
			for j := i - 1; j >= 0; j-- {
				if e := writeFileAtomic(plans[j].slot.AbsPath, plans[j].old); e != nil {
					return fmt.Errorf("写入失败且恢复失败，请保留原始备份：%v；%v", err, e)
				}
			}
			return err
		}
	}
	for _, v := range plans {
		v.slot.SHA256 = sha256.Sum256(v.out)
		s.paged.Saved[v.slot.Key] = sha256.Sum256(v.jsav)
		if v.slot.Format == "ASAV" {
			v.slot.Template = append([]byte(nil), v.out...)
		}
	}
	s.paged.Revision++
	return nil
}
func (s *server) servePaged(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.loadPaged()
	path := strings.TrimPrefix(r.URL.Path, "/xcsave/editor")
	if r.URL.Path != "/xcsave/editor" && !strings.HasPrefix(r.URL.Path, "/xcsave/editor/") {
		writeError(w, 404, "接口不存在")
		return
	}
	if r.Method == "GET" && path == "" {
		writeJSON(w, 200, s.catalog())
		return
	}
	if r.Method == "GET" && path == "/page" {
		v := r.URL.Query()
		offset, _ := strconv.Atoi(v.Get("offset"))
		limit, _ := strconv.Atoi(v.Get("limit"))
		params := map[string]string{}
		_ = json.Unmarshal([]byte(v.Get("params")), &params)
		q := p.EditorQuery{CategoryID: v.Get("categoryId"), Offset: offset, Limit: limit, Search: v.Get("q"), Filter: v.Get("filter"), Params: params}
		page, _, err := s.page(q)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, page)
		return
	}
	if r.Method != "POST" {
		writeError(w, 405, "不支持的请求方法")
		return
	}
	var in p.EditorInvocation
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil || dec.Decode(new(any)) != io.EOF {
		writeError(w, 400, "请求格式无效或过大")
		return
	}
	if in.WorkspaceID != s.workspace || in.Revision != s.editorState("").Revision {
		writeError(w, 409, "工作区或编辑版本已变化，请刷新后重试")
		return
	}
	var err error
	readOnlyOperation := false
	switch path {
	case "/options", "/action":
		page, bindings, e := s.page(in.Query)
		if e != nil {
			err = e
			break
		}
		a, e := p.FindEditorCommand(page, in.RowID, in.ActionID)
		if e != nil {
			err = e
			break
		}
		b := bindings[in.RowID+"/"+in.ActionID]
		readOnlyOperation = !a.Mutates
		if path == "/action" {
			err = s.applyCommand(b, a, in)
			break
		}
		if len(in.Search) > 512 || in.Offset < 0 {
			err = fmt.Errorf("目录分页无效")
			break
		}
		out := p.EditorOptions{Offset: in.Offset, Options: []p.FormOption{}}
		found := false
		for i, f := range b.Fields {
			if fmt.Sprintf("p%d", i) != in.FieldID {
				continue
			}
			found = true
			for n, c := range maps(f["choices"]) {
				text := label(c["label"])
				if !strings.Contains(strings.ToLower(text), strings.ToLower(in.Search)) {
					continue
				}
				if out.Total >= in.Offset && len(out.Options) < 100 {
					out.Options = append(out.Options, p.FormOption{Label: text, Value: strconv.Itoa(n)})
				}
				out.Total++
			}
		}
		if !found {
			err = fmt.Errorf("选项字段不存在")
			break
		}
		writeJSON(w, 200, out)
		return
	case "/history":
		from, to := &s.paged.Undo, &s.paged.Redo
		if in.Operation == "redo" {
			from, to = to, from
		} else if in.Operation != "undo" {
			err = fmt.Errorf("历史操作无效")
			break
		}
		if len(*from) == 0 {
			err = fmt.Errorf("没有可用的历史记录")
			break
		}
		delta := (*from)[len(*from)-1]
		raw := delta.Before
		if in.Operation == "redo" {
			raw = delta.After
		}
		e, key, e2 := s.cloneSlot(delta.Slot, raw)
		if e2 != nil {
			err = e2
			break
		}
		delta.Slot.Engine = e
		delta.Slot.EngineSlot = key
		*from = (*from)[:len(*from)-1]
		*to = trimHistory(append(*to, delta))
		s.paged.Revision++
	case "/save":
		err = s.savePaged()
	default:
		writeError(w, 404, "接口不存在")
		return
	}
	if err != nil {
		status := 400
		if _, ok := err.(pagedConflictError); ok {
			status = 409
		}
		writeError(w, status, err.Error())
		return
	}
	message := "操作已应用到工作副本，保存后写入文件"
	if readOnlyOperation {
		message = "操作已完成，未修改存档内容"
	}
	if path == "/save" {
		message = "已按原存档格式保存，可以传回 PS5"
	}
	writeJSON(w, 200, s.editorState(message))
}
