package xcengine

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"
)

var playerB = []any{"$0x24d043f2", "$0xec2a7ce9", "$0x45a134ec", "$0xdee94c27"}

func (ed *editor) active() (string, error) {
	payload, err := ed.tree.Payload(0xe528fe31)
	if err != nil {
		return "", err
	}
	aRaw, err := at(payload, "$0x4e97df33")
	if err != nil {
		return "", err
	}
	a, ok := asInt(aRaw)
	if !ok {
		return "", newErr("layout_changed")
	}
	block, err := ed.tree.Block(0xec2a7ce9)
	if err != nil {
		return "", err
	}
	path := append(append([]any{}, playerB...), "$0x72f469e2")
	bRaw, err := at(block, path...)
	if err != nil {
		return "", err
	}
	b, ok := asInt(bRaw)
	if !ok || toUint32(a) != toUint32(b) {
		return "", newErr("layout_changed")
	}
	switch toUint32(a) {
	case hashName("player_lucia"):
		return "Lucia", nil
	case hashName("player_jason"):
		return "Jason", nil
	}
	return ed.data.Name(toUint32(a)), nil
}

func (ed *editor) clockFields() ([]int64, error) {
	keys := ed.data.List("world", "KEYS")
	payloadA, err := ed.tree.Payload(0x765fb4e3)
	if err != nil {
		return nil, err
	}
	payloadB, err := ed.tree.Payload(0x5399d3f4)
	if err != nil {
		return nil, err
	}
	a := make([]int64, len(keys))
	for i, rawKey := range keys {
		key := toString(rawKey)
		valueA, err := at(payloadA, key)
		if err != nil {
			return nil, err
		}
		valueB, err := at(payloadB, key)
		if err != nil {
			return nil, err
		}
		ai, okA := asInt(valueA)
		bi, okB := asInt(valueB)
		if !okA || !okB || ai != bi {
			return nil, newErr("layout_changed", "Clock copies disagree")
		}
		a[i] = ai
	}
	return a, nil
}

func (ed *editor) clock() (time.Time, error) {
	v, err := ed.clockFields()
	if err != nil {
		return time.Time{}, err
	}
	if len(v) < 6 {
		return time.Time{}, newErr("layout_changed")
	}
	date := time.Date(int(v[5]), time.Month(v[4]+1), int(v[3]), int(v[0]), int(v[1]), int(v[2]), 0, time.UTC)
	block, err := ed.tree.Block(0xec2a7ce9)
	if err == nil {
		stampPath := append(append([]any{}, playerB...), "$0x98775f68")
		if stampRaw, err := at(block, stampPath...); err == nil {
			if stamp, ok := asInt(stampRaw); ok {
				diff := date.Unix() - stamp
				if diff < 0 {
					diff = -diff
				}
				if diff > 120 {
					return time.Time{}, newErr("layout_changed", "Clock timestamp disagrees")
				}
			}
		}
	}
	return date, nil
}

func (ed *editor) optionalString(fn func() (string, error)) string {
	value, err := fn()
	if err != nil {
		return "—"
	}
	return value
}

func (ed *editor) characterLabel(owner int64) string {
	if name, ok := characterName(owner); ok {
		return name
	}
	return "Shared"
}

// viewHome renders the overview rows (save version, sections, active player,
// clock and money accounts).
func (ed *editor) viewHome() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	// 当前角色头像信息（Lucia/Jason 主角，前端按 character 名映射本地头像）。
	activeName := ed.optionalString(ed.active)
	activeMeta := map[string]any{}
	if playerFaces[activeName] {
		activeMeta = map[string]any{
			"character": activeName,
		}
	}
	rows := []map[string]any{
		d.row(d.translated("存档版本", "Save version"), strconv.FormatUint(uint64(ed.tree.Document.Version), 10), rowOptions{}),
		d.row(d.translated("区块数量", "Sections"), strconv.Itoa(len(ed.tree.Document.Sections)), rowOptions{}),
		d.row(d.translated("当前角色", "Active character"), activeName, rowOptions{metadata: map[string]any{"playerModel": activeMeta}}),
		d.row(d.translated("游戏时间", "In-game date"), ed.optionalString(func() (string, error) {
			t, err := ed.clock()
			if err != nil {
				return "", err
			}
			return t.Format("2006-01-02 15:04"), nil
		}), rowOptions{}),
	}
	if ed.tree.Has(invBlock) {
		accounts, err := ed.inv.accounts()
		if err != nil {
			return nil, nil, err
		}
		for _, a := range accounts {
			title := a.Kind + " · " + ed.characterLabel(a.Owner)
			subtitle := strconv.FormatInt(a.Total(), 10) + " / " + strconv.FormatInt(a.Capacity(), 10)
			rows = append(rows, d.row(title, subtitle, rowOptions{actions: []map[string]any{
				d.jump("money", d.translated("编辑金额", "Edit money"), nil),
			}}))
		}
	}
	tools := []map[string]any{
		d.action("fill", d.translated("补满金钱与已有弹药", "Fill money and owned ammo"), nil, nil, false),
	}
	return rows, tools, nil
}

// viewSlots lists the slot files in the session.
func (ed *editor) viewSlots() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	rows := []map[string]any{}
	for _, s := range ed.session.Slots {
		state := "Original"
		if s.Modified() {
			state = "Edited"
		}
		subtitle := strconv.Itoa(s.Size()) + " bytes · " + state
		actions := []map[string]any{}
		if s.Name != ed.slot.Name {
			actions = append(actions, d.action("slot_copy", d.translated("复制到当前槽", "Copy into current slot"), map[string]any{"source": s.Name}, nil, true))
		}
		actions = append(actions, d.action("restore", d.translated("恢复原始副本", "Restore original"), map[string]any{"slot": s.Name}, nil, false))
		rows = append(rows, d.row(SafeLeaf(s.Name), subtitle, rowOptions{actions: actions}))
	}
	return rows, []map[string]any{}, nil
}

// viewResearch lists every JSAV section with its byte size and digest.
func (ed *editor) viewResearch() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	rows := []map[string]any{}
	for _, section := range ed.tree.Document.Sections {
		digest := sha256.Sum256(section.Raw)
		subtitle := strconv.Itoa(len(section.Raw)) + " bytes · " + hex.EncodeToString(digest[:])
		rows = append(rows, d.row(d.Key(saveKey(section.Identifier)), subtitle, rowOptions{
			actions: []map[string]any{
				d.jump("raw", d.translated("检查区块", "Inspect section"), map[string]any{
					"block": strconv.FormatUint(uint64(section.Identifier), 10),
					"path":  "[]",
				}),
			},
		}))
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) viewReview() ([]map[string]any, []map[string]any, error) {
	return []map[string]any{}, []map[string]any{}, nil
}

func (ed *editor) viewSFO(query map[string]string) ([]map[string]any, []map[string]any, error) {
	d := ed.data
	prefix := ""
	if idx := strings.LastIndex(ed.slot.Name, "/"); idx >= 0 {
		prefix = ed.slot.Name[:idx+1]
	}
	rows := []map[string]any{}
	for _, name := range ed.session.MemberNames {
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, "param.sfo") {
			continue
		}
		if query["all"] != "1" && !strings.HasPrefix(name, prefix) {
			continue
		}
		for _, field := range sfoFields(ed.session.Members[name]) {
			rows = append(rows, d.row(field["key"], field["value"], rowOptions{category: name, hasCategory: true}))
		}
	}
	// The note is added by the view wrapper only on layout errors; SFO's
	// "no metadata" note is a regular value, so handle it in the wrapper by
	// returning it via the editor's transient note slot.
	if len(rows) == 0 {
		ed.pendingNote = d.translated("当前文件不包含 param.sfo 元数据。", "This file contains no param.sfo metadata.")
	}
	var tools []map[string]any
	if query["all"] != "1" {
		tools = []map[string]any{
			d.jump("sfo", d.translated("查看全部 param.sfo", "View every param.sfo"), map[string]any{"all": "1"}),
		}
	}
	return rows, tools, nil
}

func (ed *editor) viewRaw(query map[string]string) ([]map[string]any, []map[string]any, error) {
	blockText := query["block"]
	if blockText == "" {
		// all blocks: one row per top-level field for every section
		rows := []map[string]any{}
		for _, section := range ed.tree.Document.Sections {
			sub, _, err := ed.jsonRows(strconv.FormatUint(uint64(section.Identifier), 10), "[]")
			if err != nil {
				if e, ok := err.(*EngineError); ok && e.Code == "invalid_save_json" {
					rows = append(rows, ed.data.row(
						ed.data.Key(saveKey(section.Identifier)),
						strconv.Itoa(len(section.Raw))+" bytes · Binary data",
						rowOptions{},
					))
					continue
				}
				return nil, nil, err
			}
			prefix := ed.data.Key(saveKey(section.Identifier))
			for _, row := range sub {
				row["title"] = prefix + " / " + toString(row["title"])
				rows = append(rows, row)
			}
		}
		return rows, []map[string]any{}, nil
	}
	if _, err := strconv.ParseUint(blockText, 10, 32); err != nil {
		return []map[string]any{}, []map[string]any{}, nil
	}
	pathText := query["path"]
	if pathText == "" {
		pathText = "[]"
	}
	rows, _, err := ed.jsonRows(blockText, pathText)
	return rows, []map[string]any{}, err
}

func (ed *editor) jsonRows(blockText, pathText string) ([]map[string]any, []map[string]any, error) {
	d := ed.data
	id64, err := strconv.ParseUint(blockText, 10, 32)
	if err != nil {
		return nil, nil, newErr("bad_request")
	}
	id := uint32(id64)
	pathRaw, err := parseJSONValue([]byte(pathText))
	if err != nil {
		return nil, nil, newErr("bad_value")
	}
	pathList, ok := pathRaw.([]any)
	if !ok {
		return nil, nil, newErr("bad_value")
	}
	path := make([]any, len(pathList))
	for i, part := range pathList {
		switch p := part.(type) {
		case string:
			path[i] = p
		case int64:
			path[i] = int(p)
		case float64:
			path[i] = int(p)
		default:
			return nil, nil, newErr("bad_value")
		}
	}
	root, err := ed.tree.Block(id)
	if err != nil {
		return nil, nil, err
	}
	value := root
	if len(path) > 0 {
		value, err = at(root, path...)
		if err != nil {
			return nil, nil, err
		}
	}
	type childEntry struct {
		key   any
		value any
	}
	var children []childEntry
	switch x := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			children = append(children, childEntry{key: k, value: x[k]})
		}
	case []any:
		for i, v := range x {
			children = append(children, childEntry{key: i, value: v})
		}
	}
	rows := []map[string]any{}
	if len(path) > 0 {
		parentPath := encodeJSON(path[:len(path)-1])
		rows = append(rows, d.row(d.translated("返回上一层", "Parent"), "", rowOptions{
			actions: []map[string]any{
				d.jump("raw", d.translated("返回", "Back"), map[string]any{
					"block": blockText,
					"path":  string(parentPath),
				}),
			},
		}))
	}
	for _, entry := range children {
		next := append(append([]any{}, path...), entry.key)
		child := entry.value
		_, isMap := child.(map[string]any)
		_, isList := child.([]any)
		scalar := !isMap && !isList
		keyText := ""
		switch k := entry.key.(type) {
		case string:
			keyText = k
		case int:
			keyText = strconv.Itoa(k)
		}
		subtitle := ""
		if scalar {
			subtitle = jsonNumber(child)
		} else if m, ok := child.(map[string]any); ok {
			subtitle = "{" + strconv.Itoa(len(m)) + "}"
		} else if l, ok := child.([]any); ok {
			subtitle = "[" + strconv.Itoa(len(l)) + "]"
		}
		actions := []map[string]any{}
		nextText := string(encodeJSON(next))
		if !scalar {
			actions = append(actions, d.jump("raw", d.translated("展开", "Open"), map[string]any{
				"block": blockText,
				"path":  nextText,
			}))
		}
		var fieldValue any = child
		var fieldOpts []fieldOption
		if scalar {
			switch child.(type) {
			case bool:
				// default type bool
			case int64, float64:
			case string:
			default:
				fieldValue = "null"
			}
		} else {
			fieldValue = string(encodeJSON(child))
			fieldOpts = append(fieldOpts, withType("json"))
		}
		actions = append(actions, d.action("set_json", d.translated("写入", "Write"), map[string]any{
			"section": int64(id),
			"path":    next,
		}, []map[string]any{
			d.editField("value", d.translated("新值", "New value"), fieldValue, fieldOpts...),
		}, !scalar))
		rows = append(rows, d.row(keyText, subtitle, rowOptions{
			actions: actions,
			id:      blockText + ":" + nextText,
			hasID:   true,
			literal: true,
		}))
	}
	return rows, nil, nil
}

func (ed *editor) applyRestore(v map[string]any) error {
	targetName := toString(v["slot"])
	for _, s := range ed.session.Slots {
		if s.Name == targetName {
			s.Bytes = s.Original
			delete(ed.engine.states, s.Name)
			if s.Name == ed.slot.Name {
				tree, err := NewTree(s.Bytes, false)
				if err != nil {
					return err
				}
				ed.tree = tree
				ed.inv = NewInventory(tree, ed.data)
				ed.engine.states[s.Name] = &slotState{tree: tree, inv: ed.inv}
			}
			return nil
		}
	}
	return newErr("bad_request")
}

func (ed *editor) applySetJSON(v map[string]any) error {
	section, err := intField(v, "section", nil, nil)
	if err != nil {
		return err
	}
	pathRaw, ok := v["path"].([]any)
	if !ok {
		return newErr("bad_value", "path")
	}
	path := make([]any, len(pathRaw))
	for i, part := range pathRaw {
		switch p := part.(type) {
		case string:
			path[i] = p
		case float64:
			path[i] = int(p)
		case int64:
			path[i] = int(p)
		case int:
			path[i] = p
		default:
			return newErr("bad_value", "path")
		}
	}
	root, err := ed.tree.Block(uint32(section))
	if err != nil {
		return err
	}
	old := root
	if len(path) > 0 {
		old, err = at(root, path...)
		if err != nil {
			return err
		}
	}
	next := v["value"]
	switch old.(type) {
	case map[string]any, []any, nil:
		if text, ok := next.(string); ok {
			parsed, err := parseJSONValue([]byte(text))
			if err != nil {
				return newErr("bad_value", "Invalid JSON")
			}
			next = parsed
		}
	case bool:
		if _, isBool := next.(bool); !isBool {
			switch next {
			case "true":
				next = true
			case "false":
				next = false
			default:
				return newErr("bad_value")
			}
		}
	case int64:
		parsed, err := intField(v, "value", nil, nil)
		if err != nil {
			return newErr("bad_value")
		}
		next = parsed
	case float64:
		parsed, ok := toFloat64(next)
		if !ok {
			return newErr("bad_value")
		}
		next = parsed
	default:
		if _, ok := next.(string); !ok {
			return newErr("bad_value")
		}
	}
	if len(path) == 0 {
		return newErr("bad_request", "Choose a field inside this section")
	}
	return putAt(root, path, next)
}
