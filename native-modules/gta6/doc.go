package gta6

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	xcengine "xcsave/native-modules/gta6/engine"
)

// Legacy static v1 adapter only. The v2 paged protocol never builds or trims
// this document; it fetches rows and executes engine commands through paged.go.
const (
	maxSafeNumber = 9007199254740991.0 // 2^53 - 1
	maxDocBytes   = 1000 * 1000        // leave headroom below the 1 MiB host limit
	maxDocFields  = 4096
)

const (
	prioOverview  = 1000
	prioMoney     = 950
	prioCondition = 900
	prioCharacter = 880
	prioPosition  = 850
	prioAmmo      = 800
	prioVehicles  = 700
	prioPocket    = 600
	prioTools     = 560
	prioStorage   = 520
)

type bindingField struct {
	Key   string // engine action field key
	Type  string // "integer" | "number" | "text" | "boolean" | "select"
	Value any
	Rec   *fieldRec
}

type binding struct {
	SlotKey string
	Action  string
	Base    map[string]any
	Fields  []*bindingField
}

type fieldRec struct {
	SlotKey  string
	CatIndex int
	Def      map[string]any
	ID       string
	Value    any
	Type     string
	Binding  *binding
	BindKey  string
	Priority int
	Order    int
	ReadOnly bool
	Label    string
}

type catBuild struct {
	Def    editorCategory
	Fields []*fieldRec
}

type docBuilder struct {
	fields    []*fieldRec
	cats      []*catBuild
	catsByKey map[string]*catBuild
	bindings  []*binding
	values    map[string]any
	order     int
}

func newDocBuilder() *docBuilder {
	return &docBuilder{
		catsByKey: map[string]*catBuild{},
		values:    map[string]any{},
	}
}

func (b *docBuilder) addCategory(key, slotLabel, group, name, icon, layout string, priority int) *catBuild {
	cat := &catBuild{Def: editorCategory{
		ID:     key,
		Slot:   slotLabel,
		Group:  group,
		Name:   name,
		Icon:   icon,
		Layout: layout,
	}}
	b.cats = append(b.cats, cat)
	b.catsByKey[key] = cat
	return cat
}

func (b *docBuilder) newBinding(slotKey, action string, base map[string]any) *binding {
	bind := &binding{SlotKey: slotKey, Action: action, Base: map[string]any{}}
	for k, v := range base {
		bind.Base[k] = v
	}
	b.bindings = append(b.bindings, bind)
	return bind
}

// addField registers one standard-editor field. bind==nil means read-only.
func (b *docBuilder) addField(cat *catBuild, slot *saveSlot, slug, suffix, label, typ string, value any, extras map[string]any, bind *binding, bindKey string, priority int) *fieldRec {
	id := slot.Key + "_" + slug + "_" + suffix
	def := map[string]any{
		"id":    id,
		"label": label,
		"type":  typ,
	}
	for k, v := range extras {
		def[k] = v
	}
	rec := &fieldRec{
		SlotKey:  slot.Key,
		CatIndex: len(b.cats) - 1,
		Def:      def,
		ID:       id,
		Value:    value,
		Type:     typ,
		Binding:  bind,
		BindKey:  bindKey,
		Priority: priority,
		Order:    b.order,
		ReadOnly: bind == nil,
		Label:    label,
	}
	b.order++
	b.fields = append(b.fields, rec)
	cat.Fields = append(cat.Fields, rec)
	b.values[id] = value
	if bind != nil {
		bf := &bindingField{Key: bindKey, Type: typ, Value: value, Rec: rec}
		bind.Fields = append(bind.Fields, bf)
	}
	return rec
}

// ---------- value helpers ----------

func labelText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if zh, ok := x["zh"].(string); ok && strings.TrimSpace(zh) != "" {
			return zh
		}
		if en, ok := x["en"].(string); ok && strings.TrimSpace(en) != "" {
			return en
		}
	}
	return fmt.Sprint(v)
}

func mapSlice(v any) []map[string]any {
	switch x := v.(type) {
	case []map[string]any:
		return x
	case []any:
		out := make([]map[string]any, 0, len(x))
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint32:
		return int64(x), true
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x), true
		}
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) && x == math.Trunc(x) && math.Abs(x) <= maxSafeNumber {
			return int64(x), true
		}
	case float32:
		f := float64(x)
		if f == math.Trunc(f) && math.Abs(f) <= maxSafeNumber {
			return int64(f), true
		}
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
		if f, err := x.Float64(); err == nil && f == math.Trunc(f) && math.Abs(f) <= maxSafeNumber {
			return int64(f), true
		}
	}
	return 0, false
}

func asFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint32:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f, true
		}
	}
	return 0, false
}

func toStringValue(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func viewRows(eng *xcengine.Engine, slotName, section string, query map[string]string) ([]map[string]any, error) {
	q := map[string]string{"_unpaged": "1"}
	for k, v := range query {
		q[k] = v
	}
	res, err := eng.View(slotName, section, q)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, fmt.Errorf("empty view")
	}
	return mapSlice(res["rows"]), nil
}

func findActions(row map[string]any, name string) []map[string]any {
	var out []map[string]any
	for _, a := range mapSlice(row["actions"]) {
		if act, _ := a["action"].(string); act == name {
			out = append(out, a)
		}
	}
	return out
}

func actionField(action map[string]any, key string) map[string]any {
	for _, f := range mapSlice(action["fields"]) {
		if k, _ := f["key"].(string); k == key {
			return f
		}
	}
	return nil
}

func intRange(def map[string]any, field map[string]any) {
	if lo, ok := asInt64(field["min"]); ok && lo >= -int64(maxSafeNumber) && lo <= int64(maxSafeNumber) {
		def["min"] = lo
	}
	if hi, ok := asInt64(field["max"]); ok && hi >= -int64(maxSafeNumber) && hi <= int64(maxSafeNumber) {
		def["max"] = hi
	}
}

func numberRange(def map[string]any, field map[string]any) {
	if lo, ok := asFloat64(field["min"]); ok && math.Abs(lo) <= maxSafeNumber {
		def["min"] = lo
	}
	if hi, ok := asFloat64(field["max"]); ok && math.Abs(hi) <= maxSafeNumber {
		def["max"] = hi
	}
}

func engineFieldType(field map[string]any) string {
	t, _ := field["type"].(string)
	return t
}

// typedFieldValue converts an engine field's baseline value to the standard editor type.
func typedFieldValue(typ string, raw any) (any, bool) {
	switch typ {
	case "integer":
		return asInt64(raw)
	case "number":
		return asFloat64(raw)
	case "text", "select":
		return toStringValue(raw)
	case "boolean":
		b, ok := raw.(bool)
		return b, ok
	}
	return nil, false
}

// ---------- document building ----------

// slotFragment holds the built categories/fields/bindings of one save slot.
// It is cached by the slot's file hash so a save only rebuilds changed slots.
type slotFragment struct {
	slotKey  string
	sha256   [32]byte
	cats     []*catBuild
	fields   []*fieldRec
	bindings []*binding
}

type fragmentCache map[string]*slotFragment

func fragmentCacheKey(slot *saveSlot) string {
	return slot.Key + ":" + fmt.Sprintf("%x", slot.SHA256[:])
}

func buildSlotFragment(slot *saveSlot) *slotFragment {
	b := newDocBuilder()
	buildSlotCategories(b, slot)
	return &slotFragment{
		slotKey:  slot.Key,
		sha256:   slot.SHA256,
		cats:     b.cats,
		fields:   b.fields,
		bindings: b.bindings,
	}
}

func buildDocument(ws *workspaceState, cache fragmentCache) *builtDoc {
	if ws == nil || len(ws.Slots) == 0 {
		reason := "请选择包含 GTA VI 存档的备份工作区。"
		if ws != nil && ws.Root != "" && len(ws.Skipped) > 0 {
			reason = "未找到可编辑的 GTA VI 存档：" + strings.Join(ws.Skipped, "；")
		} else if ws != nil && ws.Root != "" {
			reason = "当前工作区没有可编辑的 GTA VI 故事存档。"
		}
		return buildStatusDocument(reason)
	}

	b := newDocBuilder()
	keepKeys := map[string]bool{}
	for _, slot := range ws.Slots {
		key := fragmentCacheKey(slot)
		keepKeys[key] = true
		var frag *slotFragment
		if cache != nil {
			if cached, ok := cache[key]; ok && cached != nil {
				frag = cached
			}
		}
		if frag == nil {
			frag = buildSlotFragment(slot)
			if cache != nil {
				cache[key] = frag
			}
		}
		b.cats = append(b.cats, frag.cats...)
		b.fields = append(b.fields, frag.fields...)
		b.bindings = append(b.bindings, frag.bindings...)
	}
	// Drop fragments for files that no longer exist in the workspace.
	if cache != nil && len(cache) > len(ws.Slots)*2+4 {
		for key := range cache {
			if !keepKeys[key] {
				delete(cache, key)
			}
		}
	}

	// Sort candidates by priority (highest first, document order on ties),
	// then keep the largest prefix that satisfies host limits.
	ranked := append([]*fieldRec(nil), b.fields...)
	sort.SliceStable(ranked, func(i, j int) bool {
		return ranked[i].Priority > ranked[j].Priority
	})
	total := len(ranked)
	limit := total
	if limit > maxDocFields {
		limit = maxDocFields
	}
	build := func(k int) editorDocument {
		keep := make(map[string]bool, k)
		for i := 0; i < k && i < total; i++ {
			keep[ranked[i].ID] = true
		}
		return b.finish(keep, ws)
	}
	doc := build(limit)
	if raw, err := json.Marshal(doc); err == nil && len(raw) <= maxDocBytes {
		return newBuiltDoc(doc, ranked, limit, b, ws)
	}
	// Binary search the largest field count that fits in the response budget.
	lo, hi := 1, limit
	best := 1
	bestDoc := build(1)
	for lo <= hi {
		mid := (lo + hi) / 2
		cand := build(mid)
		raw, err := json.Marshal(cand)
		if err == nil && len(raw) <= maxDocBytes {
			best = mid
			bestDoc = cand
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return newBuiltDoc(bestDoc, ranked, best, b, ws)
}

func newBuiltDoc(doc editorDocument, ranked []*fieldRec, keepCount int, b *docBuilder, ws *workspaceState) *builtDoc {
	fields := make(map[string]*fieldRec, keepCount)
	for i := 0; i < keepCount && i < len(ranked); i++ {
		fields[ranked[i].ID] = ranked[i]
	}
	return &builtDoc{
		Doc:       doc,
		Fields:    fields,
		Bindings:  b.bindings,
		Workspace: ws,
	}
}

// finish assembles categories and values from the kept fields.
func (b *docBuilder) finish(keep map[string]bool, ws *workspaceState) editorDocument {
	out := editorDocument{
		SchemaVersion: 1,
		Title:         "GTA VI 存档编辑",
		Description:   "修改后点击保存全部，会写回 PS5 工作区中的原存档文件（保留 JSAV / ASAV 原格式）。",
		Categories:    []editorCategory{},
		Values:        map[string]any{},
	}
	for _, cat := range b.cats {
		defs := make([]map[string]any, 0, len(cat.Fields))
		for _, rec := range cat.Fields {
			if !keep[rec.ID] {
				continue
			}
			defs = append(defs, rec.Def)
			out.Values[rec.ID] = rec.Value
		}
		if len(defs) == 0 {
			continue
		}
		built := cat.Def
		built.Fields = defs
		out.Categories = append(out.Categories, built)
	}
	if len(ws.Skipped) > 0 {
		out.Description += " 已跳过：" + strings.Join(ws.Skipped, "；")
	}
	return out
}

func buildSlotCategories(b *docBuilder, slot *saveSlot) {
	buildOverview(b, slot)
	buildMoney(b, slot)
	buildCharacter(b, slot)
	buildCondition(b, slot)
	buildPositionClock(b, slot)
	buildAmmo(b, slot)
	buildVehicles(b, slot)
	buildItems(b, slot, "pocket", "口袋物品", "backpack", prioPocket)
	buildItems(b, slot, "tools", "工具", "handyman", prioTools)
	buildItems(b, slot, "storage", "藏身处物品", "storage", prioStorage)
}

func buildOverview(b *docBuilder, slot *saveSlot) {
	cat := b.addCategory(slot.Key+"_overview", slot.Label, "概览", "概览", "dashboard", "rows", prioOverview)
	progress := slot.Progress
	if strings.TrimSpace(progress) == "" {
		progress = "—"
	}
	sizeText := fmt.Sprintf("%d 字节", slot.Size)
	b.addField(cat, slot, "overview", "file", "存档文件", "text", slot.RelPath, map[string]any{"readOnly": true}, nil, "", prioOverview)
	b.addField(cat, slot, "overview", "format", "存档格式", "text", slot.Format, map[string]any{"readOnly": true}, nil, "", prioOverview)
	b.addField(cat, slot, "overview", "size", "存档大小", "text", sizeText, map[string]any{"readOnly": true}, nil, "", prioOverview)
	b.addField(cat, slot, "overview", "progress", "存档进度", "text", progress, map[string]any{"readOnly": true}, nil, "", prioOverview)
}

func buildMoney(b *docBuilder, slot *saveSlot) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, "money", nil)
	if err != nil {
		return
	}
	cat := b.addCategory(slot.Key+"_money", slot.Label, "角色", "金钱", "payments", "rows", prioMoney)
	for i, row := range rows {
		label := labelText(row["title"])
		handled := false
		for _, act := range findActions(row, "money_set") {
			body := asMap(act["body"])
			if body == nil {
				continue
			}
			if _, has := body["boxes"]; has {
				continue
			}
			if _, has := body["big"]; has {
				continue
			}
			valueField := actionField(act, "value")
			if valueField == nil {
				continue
			}
			def := map[string]any{}
			intRange(def, valueField)
			val, ok := asInt64(valueField["value"])
			if !ok {
				continue
			}
			bind := b.newBinding(slot.Key, "money_set", map[string]any{
				"group": body["group"],
				"kind":  body["kind"],
			})
			suffix := fmt.Sprintf("m%d", i)
			b.addField(cat, slot, "money", suffix, label, "integer", val, def, bind, "value", prioMoney)
			handled = true
			break
		}
		if handled {
			continue
		}
		// DaCity Coin (and similar records) expose a quantity action.
		for _, act := range findActions(row, "quantity") {
			body := asMap(act["body"])
			valueField := actionField(act, "value")
			if body == nil || valueField == nil {
				continue
			}
			val, ok := asInt64(valueField["value"])
			if !ok {
				continue
			}
			def := map[string]any{}
			intRange(def, valueField)
			bind := b.newBinding(slot.Key, "quantity", map[string]any{
				"group": body["group"],
				"uid":   body["uid"],
			})
			b.addField(cat, slot, "money", fmt.Sprintf("q%d", i), label, "integer", val, def, bind, "value", prioMoney)
			break
		}
	}
}

func buildCharacter(b *docBuilder, slot *saveSlot) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, "player", nil)
	if err != nil {
		return
	}
	for i, row := range rows {
		for _, act := range findActions(row, "active") {
			field := actionField(act, "name")
			if field == nil {
				continue
			}
			value, _ := toStringValue(field["value"])
			if value == "" {
				continue
			}
			options := make([]map[string]any, 0, 4)
			for _, choice := range mapSlice(field["choices"]) {
				v, ok := toStringValue(choice["value"])
				if !ok {
					continue
				}
				options = append(options, map[string]any{"label": labelText(choice["label"]), "value": v})
			}
			if len(options) == 0 {
				options = append(options,
					map[string]any{"label": "Lucia", "value": "Lucia"},
					map[string]any{"label": "Jason", "value": "Jason"},
				)
			}
			cat := b.addCategory(slot.Key+"_character", slot.Label, "角色", "当前角色", "person", "rows", prioCharacter)
			bind := b.newBinding(slot.Key, "active", map[string]any{})
			b.addField(cat, slot, "character", fmt.Sprintf("a%d", i), "当前角色", "select", value, map[string]any{
				"options": options,
				"help":    "切换当前操控角色",
			}, bind, "name", prioCharacter)
			return
		}
	}
}

func buildCondition(b *docBuilder, slot *saveSlot) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, "condition", nil)
	if err != nil {
		return
	}
	cat := b.addCategory(slot.Key+"_condition", slot.Label, "角色", "角色状态", "favorite", "rows", prioCondition)
	for i, row := range rows {
		title := labelText(row["title"])
		for _, act := range findActions(row, "condition") {
			body := asMap(act["body"])
			field := actionField(act, "value")
			if body == nil || field == nil {
				continue
			}
			kind := "number"
			if engineFieldType(field) == "int" {
				kind = "integer"
			}
			var val any
			var ok bool
			def := map[string]any{}
			if kind == "integer" {
				val, ok = asInt64(field["value"])
				intRange(def, field)
			} else {
				val, ok = asFloat64(field["value"])
				numberRange(def, field)
			}
			if !ok {
				continue
			}
			who := labelText(body["name"])
			label := title
			if who != "" {
				label = who + " · " + title
			}
			bind := b.newBinding(slot.Key, "condition", map[string]any{
				"name": body["name"],
				"key":  body["key"],
			})
			b.addField(cat, slot, "condition", fmt.Sprintf("c%d", i), label, kind, val, def, bind, "value", prioCondition)
			break
		}
	}
}

func buildPositionClock(b *docBuilder, slot *saveSlot) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, "world", nil)
	if err != nil {
		return
	}
	var cat *catBuild
	ensureCat := func() *catBuild {
		if cat == nil {
			cat = b.addCategory(slot.Key+"_position", slot.Label, "世界", "位置与时间", "location_on", "rows", prioPosition)
		}
		return cat
	}
	for _, row := range rows {
		for _, act := range findActions(row, "position") {
			fx, fy, fz := actionField(act, "x"), actionField(act, "y"), actionField(act, "z")
			if fx == nil || fy == nil || fz == nil {
				continue
			}
			vx, okx := asFloat64(fx["value"])
			vy, oky := asFloat64(fy["value"])
			vz, okz := asFloat64(fz["value"])
			if !okx || !oky || !okz {
				continue
			}
			bind := b.newBinding(slot.Key, "position", map[string]any{})
			c := ensureCat()
			b.addField(c, slot, "position", "x", "X 坐标", "number", vx, nil, bind, "x", prioPosition)
			b.addField(c, slot, "position", "y", "Y 坐标", "number", vy, nil, bind, "y", prioPosition)
			b.addField(c, slot, "position", "z", "Z 坐标", "number", vz, nil, bind, "z", prioPosition)
		}
		for _, act := range findActions(row, "clock") {
			field := actionField(act, "text")
			if field == nil {
				continue
			}
			value, ok := toStringValue(field["value"])
			if !ok {
				continue
			}
			bind := b.newBinding(slot.Key, "clock", map[string]any{})
			c := ensureCat()
			b.addField(c, slot, "position", "clock", "游戏时间", "text", value, map[string]any{
				"help":      "格式：YYYY-MM-DD HH:MM",
				"maxLength": 32,
			}, bind, "text", prioPosition)
		}
	}
}

func buildAmmo(b *docBuilder, slot *saveSlot) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, "ammo", nil)
	if err != nil {
		return
	}
	var cat *catBuild
	for i, row := range rows {
		title := labelText(row["title"])
		owner := labelText(row["category"])
		for _, act := range findActions(row, "combat_ammo_set") {
			body := asMap(act["body"])
			field := actionField(act, "value")
			if body == nil || field == nil {
				continue
			}
			if _, hasVal := body["value"]; hasVal {
				continue
			}
			val, ok := asInt64(field["value"])
			if !ok {
				continue
			}
			if _, hasGroup := body["group"]; !hasGroup {
				continue
			}
			if _, hasItem := body["item"]; !hasItem {
				continue
			}
			def := map[string]any{}
			intRange(def, field)
			bind := b.newBinding(slot.Key, "combat_ammo_set", map[string]any{
				"group": body["group"],
				"item":  body["item"],
			})
			if cat == nil {
				cat = b.addCategory(slot.Key+"_ammo", slot.Label, "战斗", "弹药", "bolt", "rows", prioAmmo)
			}
			label := title
			if owner != "" && owner != "<nil>" {
				label = owner + " · " + title
			}
			b.addField(cat, slot, "ammo", fmt.Sprintf("a%d", i), label, "integer", val, def, bind, "value", prioAmmo)
			break
		}
	}
}

func buildVehicles(b *docBuilder, slot *saveSlot) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, "vehicles", nil)
	if err != nil {
		return
	}
	var cat *catBuild
	for i, row := range rows {
		id, _ := row["id"].(string)
		if !strings.HasPrefix(id, "garage:") {
			continue
		}
		parts := strings.Split(id, ":")
		if len(parts) != 3 {
			continue
		}
		group, err1 := strconv.ParseInt(parts[1], 10, 64)
		uid, err2 := strconv.ParseInt(parts[2], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		// garage_plate only succeeds for vehicles parked in a garage space;
		// vehicles in personal storage show the action in the view but reject
		// the write ("请先把车辆移入车库车位"), so skip them here.
		if subtitle := labelText(row["subtitle"]); !strings.Contains(subtitle, "车位") {
			continue
		}
		sub, err := viewRows(slot.Engine, slot.EngineSlot, "vehicle", map[string]string{
			"group": strconv.FormatInt(group, 10),
			"uid":   strconv.FormatInt(uid, 10),
		})
		if err != nil {
			continue
		}
		for _, srow := range sub {
			for _, act := range findActions(srow, "garage_plate") {
				field := actionField(act, "text")
				if field == nil {
					continue
				}
				value, ok := toStringValue(field["value"])
				if !ok {
					continue
				}
				bind := b.newBinding(slot.Key, "garage_plate", map[string]any{
					"group": group,
					"uid":   uid,
				})
				if cat == nil {
					cat = b.addCategory(slot.Key+"_vehicles", slot.Label, "载具", "车辆车牌", "directions_car", "rows", prioVehicles)
				}
				label := labelText(row["title"]) + " · 车牌"
				b.addField(cat, slot, "vehicles", fmt.Sprintf("v%d", i), label, "text", value, map[string]any{
					"maxLength": 16,
					"help":      "车牌（如 XCS AVE），可留空",
				}, bind, "text", prioVehicles)
			}
		}
	}
}

var (
	placeCountRe = regexp.MustCompile(`^(.+?)[：:]\s*(\d+)$`)
	safehouseRe  = regexp.MustCompile(`(?i)^safehouse\s+(\d+)$`)
)

type itemPlace struct {
	Label string
	Group int64
	Count int64
}

// parseItemPlaces parses the zh subtitle produced by the items view, e.g.
// "药品与烟草 · Lucia：0, Jason：0" or "食物 · Safehouse 0：1".
func parseItemPlaces(subtitle string) []itemPlace {
	text := subtitle
	if idx := strings.LastIndex(text, " · "); idx >= 0 {
		text = text[idx+len(" · "):]
	}
	var out []itemPlace
	for _, part := range strings.Split(text, ", ") {
		m := placeCountRe.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			continue
		}
		label := strings.TrimSpace(m[1])
		count, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			continue
		}
		var group int64
		switch label {
		case "Lucia":
			group = 0
		case "Jason":
			group = 1
		default:
			if sm := safehouseRe.FindStringSubmatch(label); sm != nil {
				g, err := strconv.ParseInt(sm[1], 10, 64)
				if err != nil {
					continue
				}
				group = g
			} else {
				continue
			}
		}
		out = append(out, itemPlace{Label: label, Group: group, Count: count})
	}
	return out
}

func buildItems(b *docBuilder, slot *saveSlot, section, catName, icon string, priority int) {
	rows, err := viewRows(slot.Engine, slot.EngineSlot, section, nil)
	if err != nil {
		return
	}
	var cat *catBuild
	for i, row := range rows {
		title := labelText(row["title"])
		subtitle := labelText(row["subtitle"])
		places := parseItemPlaces(subtitle)
		if len(places) == 0 {
			continue
		}
		// Read cap/kind/item from the row's item_give_to action.
		var act map[string]any
		for _, cand := range findActions(row, "item_give_to") {
			if actionField(cand, "value") != nil {
				act = cand
				break
			}
		}
		if act == nil {
			continue
		}
		body := asMap(act["body"])
		valueField := actionField(act, "value")
		if body == nil || valueField == nil {
			continue
		}
		capV, hasCap := asInt64(valueField["max"])
		kind, _ := body["kind"].(string)
		itemID, ok := asInt64(body["item"])
		if !ok || kind == "" {
			continue
		}
		for _, place := range places {
			if place.Count <= 0 {
				continue
			}
			maxV := capV
			if !hasCap || maxV < 1 {
				maxV = 999
			}
			if maxV < place.Count {
				maxV = place.Count
			}
			if maxV > int64(maxSafeNumber) {
				maxV = int64(maxSafeNumber)
			}
			bind := b.newBinding(slot.Key, "item_give_to", map[string]any{
				"kind":  kind,
				"item":  itemID,
				"group": place.Group,
			})
			if cat == nil {
				cat = b.addCategory(slot.Key+"_"+section, slot.Label, "物品", catName, icon, "rows", priority)
			}
			label := title + " · " + place.Label
			if place.Label != "Lucia" && place.Label != "Jason" {
				// keep safehouse labels as-is
				label = title + " · " + place.Label
			}
			b.addField(cat, slot, section, fmt.Sprintf("i%d_%d", i, place.Group), label, "integer", place.Count, map[string]any{
				"min":  int64(1),
				"max":  maxV,
				"help": "1 至上限（该操作无法设为 0）",
			}, bind, "value", priority)
		}
	}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

// buildStatusDocument returns a read-only document that explains why no
// editable save is available (missing workspace, unsupported files, ...).
func buildStatusDocument(reason string) *builtDoc {
	const id = "gta6status_info"
	doc := editorDocument{
		SchemaVersion: 1,
		Title:         "GTA VI 存档编辑",
		Description:   "无法读取存档时，界面会显示具体原因。",
		Categories: []editorCategory{{
			ID:     "gta6status",
			Slot:   "工作区",
			Group:  "状态",
			Name:   "无法编辑",
			Icon:   "info",
			Layout: "rows",
			Fields: []map[string]any{
				{"id": id, "label": "状态", "type": "text", "readOnly": true},
			},
		}},
		Values: map[string]any{id: reason},
	}
	return &builtDoc{Doc: doc, Fields: map[string]*fieldRec{}, NoSlotReason: reason}
}
