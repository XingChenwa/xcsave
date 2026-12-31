// Package berserk implements the original CUSA07406 plain DATA.BIN dictionary.
package berserk

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"xcsave/native-modules/editorhost"
)

const Size = 0x135800
const nearCap = 2999999

//go:embed catalog.json
var catalogJSON []byte

type character struct {
	Index int
	Name  string
}
type catalogData struct {
	Characters                          []json.RawMessage
	CharacterEN                         map[string]string `json:"character_en"`
	HorseNames                          []string          `json:"horse_names"`
	HorseEN                             []string          `json:"horse_en"`
	HorseRequirements                   []string          `json:"horse_requirements"`
	Skills, AccessoryNames, AccessoryEN map[string]string
	Categories                          map[string]string
	Presets                             map[string][2]string
	Guide                               [][2]string
}

var cat = func() catalogData {
	var d catalogData
	var raw map[string]json.RawMessage
	if e := json.Unmarshal(catalogJSON, &raw); e != nil {
		panic(e)
	}
	if e := json.Unmarshal(catalogJSON, &d); e != nil {
		panic(e)
	}
	json.Unmarshal(raw["accessory_names"], &d.AccessoryNames)
	json.Unmarshal(raw["accessory_en"], &d.AccessoryEN)
	return d
}()

func characters() []character {
	out := []character{}
	for _, raw := range cat.Characters {
		var v []json.RawMessage
		json.Unmarshal(raw, &v)
		var c character
		json.Unmarshal(v[0], &c.Index)
		json.Unmarshal(v[1], &c.Name)
		out = append(out, c)
	}
	return out
}

type option struct {
	Value uint32
	Label string
}
type field struct {
	Key, Label              string
	Offset, Width           int
	Value, Minimum, Maximum uint32
	Writable                bool
	Options                 []option
}
type record struct {
	Key, Title, Category, Note, Aliases string
	Fields                              []field
}
type document struct {
	raw  []byte
	rows []record
}

func read(b []byte, o, width int) uint32 {
	switch width {
	case 1:
		return uint32(b[o])
	case 2:
		return uint32(binary.LittleEndian.Uint16(b[o:]))
	default:
		return binary.LittleEndian.Uint32(b[o:])
	}
}
func makeField(b []byte, key, label string, o, width int, low, high uint32, writable bool, options []option) field {
	v := read(b, o, width)
	return field{key, label, o, width, v, low, max(high, v), writable, options}
}
func choiceName(options []option, v uint32) string {
	for _, o := range options {
		if o.Value == v {
			return o.Label
		}
	}
	return strconv.FormatUint(uint64(v), 10)
}
func distinct(v []uint32) bool {
	seen := map[uint32]bool{}
	for _, n := range v {
		if n == 255 {
			continue
		}
		if seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}
func Parse(b []byte) (*document, error) {
	if len(b) != Size || !bytes.Equal(b[:8], []byte{0, 0, 0, 0, 2, 0, 0, 0}) || read(b, 0x18, 4) != 0x70 {
		return nil, fmt.Errorf("DATA.BIN 格式未识别，请导入 CUSA07406 的展开镜像")
	}
	if read(b, 0x3774, 4) > 99999999 {
		return nil, fmt.Errorf("金币范围不符合此布局，请重新导入原档")
	}
	for _, n := range b[0x3690:0x36a2] {
		if n > 99 {
			return nil, fmt.Errorf("素材范围不符合此布局，请重新导入原档")
		}
	}
	d := &document{raw: bytes.Clone(b)}
	d.rows = append(d.rows, record{Key: "gold", Title: "金币", Category: "supplies", Fields: []field{makeField(b, "value", "金币", 0x3774, 4, 0, 99999999, true, nil)}})
	for i := 0; i < 18; i++ {
		d.rows = append(d.rows, record{Key: fmt.Sprintf("material%02d", i+1), Title: fmt.Sprintf("强化素材 %02d", i+1), Category: "supplies", Note: "材料类型使用原档排列编号。", Fields: []field{makeField(b, "quantity", "数量", 0x3690+i, 1, 0, 99, true, nil)}})
	}
	for _, c := range characters() {
		base := 0x90 + c.Index*0x180
		xp := read(b, base+0x60, 4)
		level := b[base+0x6f]
		if int(b[base+2]) != c.Index || xp > 3000000 || level > 98 {
			return nil, fmt.Errorf("角色表和存档布局不匹配，请重新导入原档")
		}
		fields := []field{makeField(b, "xp", "经验", base+0x60, 4, xp, nearCap, xp < nearCap && level < 98, nil)}
		for _, s := range []struct {
			key, label string
			offset     int
			max        uint32
		}{{"vitality", "体力", 0x64, 8000}, {"attack", "攻击", 0x66, 999}, {"defense", "防御", 0x68, 999}, {"technique", "技量", 0x6a, 999}} {
			fields = append(fields, makeField(b, s.key, s.label, base+s.offset, 2, 1, s.max, level == 98, nil))
		}
		d.rows = append(d.rows, record{Key: fmt.Sprintf("character%d", c.Index), Title: c.Name, Category: "characters", Fields: fields, Note: fmt.Sprintf("原档等级 Lv.%d。经验提高后请在游戏内结算升级。满级角色可细调基础属性。", level+1), Aliases: cat.CharacterEN[strconv.Itoa(c.Index)]})
	}
	for base, index := 0x1d10, 1; base < 0x3610; base, index = base+0x20, index+1 {
		owned := b[base+9]
		id := read(b, base, 2)
		if owned > 1 {
			return nil, fmt.Errorf("饰品表结构与此布局不匹配，请重新导入原档")
		}
		if owned == 0 {
			if id != 0xffff {
				return nil, fmt.Errorf("饰品空位记录不符合此布局，请重新导入原档")
			}
			continue
		}
		if id > 108 || b[base+24] == 255 {
			return nil, fmt.Errorf("饰品种类或索引不符合此布局，请重新导入原档")
		}
		name := cat.AccessoryNames[strconv.Itoa(int(id))]
		if name == "" {
			name = fmt.Sprintf("饰品类型 %02X", id)
		}
		fields := []field{makeField(b, "item", "类型编号", base, 2, 0, 108, false, nil), makeField(b, "upgrade", "强化阶段", base+8, 1, 0, 9, false, nil)}
		for _, s := range []struct {
			k, l string
			o    int
		}{{"attack", "攻击", 2}, {"technique", "技量", 4}, {"defense", "防御", 6}} {
			fields = append(fields, makeField(b, s.k, s.l, base+s.o, 2, 0, 100, true, nil))
		}
		for slot := 0; slot < 4; slot++ {
			id := b[base+16+slot]
			if id == 0xc9 {
				continue
			}
			label, known := cat.Skills[strconv.Itoa(int(id))]
			if !known {
				label = fmt.Sprintf("技能 %02X", id)
			}
			level := b[base+20+slot]
			fields = append(fields, makeField(b, fmt.Sprintf("skill%d", slot+1), label+"等级", base+20+slot, 1, 1, 99, known && level >= 1 && level <= 99, nil))
		}
		d.rows = append(d.rows, record{Key: fmt.Sprintf("accessory%03d", index), Title: fmt.Sprintf("%s · 位置 %03d", name, index), Category: "accessories", Fields: fields, Note: "调整已经拥有的饰品。进化、技能种类以及图鉴登记请在游戏内完成。", Aliases: cat.AccessoryEN[strconv.Itoa(int(id))]})
	}
	for base, i := 0x1090, 0; base < 0x12d0; base, i = base+0x20, i+1 {
		v := [3]uint32{read(b, base+10, 2), read(b, base+12, 2), read(b, base+14, 2)}
		if max(v[0], v[1], v[2]) > 1000 {
			return nil, fmt.Errorf("军马属性超出此布局，请重新导入原档")
		}
		owned := b[base] == 9 && min(v[0], v[1], v[2]) > 0
		fields := []field{}
		for j, s := range []struct{ k, l string }{{"charge", "冲锋"}, {"speed", "速度"}, {"stamina", "耐久"}} {
			fields = append(fields, makeField(b, s.k, s.l, base+10+j*2, 2, 1, 1000, owned, nil))
		}
		status := "此槽尚无已取得的完整军马属性。"
		if owned {
			status = "当前已取得。"
		}
		d.rows = append(d.rows, record{Key: fmt.Sprintf("horse%02d", i+1), Title: cat.HorseNames[i], Category: "horses", Fields: fields, Note: status + " 入手路线为" + cat.HorseRequirements[i] + "。", Aliases: cat.HorseEN[i]})
	}
	horses := []option{}
	gear := map[uint32]record{}
	general := []option{{255, "空槽"}}
	for _, r := range d.rows {
		if r.Category == "horses" && r.Fields[0].Writable {
			n, _ := strconv.Atoi(r.Key[5:])
			horses = append(horses, option{uint32(n - 1), r.Title})
		}
		if r.Category == "accessories" {
			n, _ := strconv.Atoi(r.Key[9:])
			gear[uint32(n-1)] = r
			if r.Fields[0].Value < 85 && cat.AccessoryNames[strconv.Itoa(int(r.Fields[0].Value))] != "" {
				general = append(general, option{uint32(n - 1), r.Title})
			}
		}
	}
	for _, c := range characters() {
		base := 0x90 + c.Index*0x180
		current := []uint32{uint32(b[base+13]), uint32(b[base+14]), uint32(b[base+15])}
		options := append([]option{}, general...)
		for _, n := range current {
			r, ok := gear[n]
			if !ok {
				continue
			}
			exists := false
			for _, o := range options {
				exists = exists || o.Value == n
			}
			if !exists {
				options = append(options, option{n, r.Title})
			}
		}
		valid := distinct(current)
		for _, n := range current {
			known := false
			for _, o := range options {
				known = known || o.Value == n
			}
			valid = valid && known
		}
		ownedHorse := false
		for _, o := range horses {
			ownedHorse = ownedHorse || o.Value == uint32(b[base+12])
		}
		fields := []field{makeField(b, "horse", "选用军马", base+12, 1, 0, 255, ownedHorse, horses)}
		for i := 0; i < 3; i++ {
			fields = append(fields, makeField(b, fmt.Sprintf("accessory%d", i+1), fmt.Sprintf("饰品槽 %d", i+1), base+13+i, 1, 0, 255, valid, options))
		}
		d.rows = append(d.rows, record{Key: fmt.Sprintf("loadout%d", c.Index), Title: c.Name + "的装备", Category: "loadouts", Fields: fields, Note: "从本档已取得的军马和饰品选择。专属饰品只保留当前角色原有选择；同一件饰品不可在本角色重复装配。", Aliases: cat.CharacterEN[strconv.Itoa(c.Index)]})
	}
	return d, nil
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func validate(f field, v uint32) error {
	if !f.Writable || v < f.Minimum || v > f.Maximum {
		return fmt.Errorf("%s需为 %d 至 %d 的可编辑整数", f.Label, f.Minimum, f.Maximum)
	}
	if len(f.Options) > 0 {
		known := false
		for _, o := range f.Options {
			known = known || o.Value == v
		}
		if !known {
			return fmt.Errorf("%s请选择此角色可用的已取得装备", f.Label)
		}
	}
	return nil
}
func put(b []byte, f field, v uint32) {
	switch f.Width {
	case 1:
		b[f.Offset] = byte(v)
	case 2:
		binary.LittleEndian.PutUint16(b[f.Offset:], uint16(v))
	case 4:
		binary.LittleEndian.PutUint32(b[f.Offset:], v)
	}
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	planned := map[int]uint32{}
	if len(changes) > 0 {
		m, ok := changes["plan"]
		if !ok || len(changes) != 1 || m.Action != "fields" || len(m.Values) != 1 {
			return nil, fmt.Errorf("待保存字段无效")
		}
		p, ok := m.Values["offsets"].(map[int]uint32)
		if !ok {
			return nil, fmt.Errorf("待保存字段无效")
		}
		planned = p
	}
	known := map[int]bool{}
	for _, r := range d.rows {
		for _, f := range r.Fields {
			v, ok := planned[f.Offset]
			if !ok {
				continue
			}
			known[f.Offset] = true
			if v != f.Value {
				if e := validate(f, v); e != nil {
					return nil, e
				}
				put(raw, f, v)
			}
		}
		if r.Category == "loadouts" {
			slots := []uint32{}
			changed := false
			for _, f := range r.Fields[1:] {
				v := f.Value
				if p, ok := planned[f.Offset]; ok {
					v = p
					changed = changed || v != f.Value
				}
				slots = append(slots, v)
			}
			if changed && !distinct(slots) {
				return nil, fmt.Errorf("同一角色不可重复装备同一件饰品")
			}
		}
	}
	if len(known) != len(planned) {
		return nil, fmt.Errorf("待保存字段和原存档不一致，请重新打开")
	}
	out, e := Parse(raw)
	if e != nil {
		return nil, e
	}
	out.rows = make([]record, len(d.rows))
	for i, r := range d.rows {
		out.rows[i] = r
		out.rows[i].Fields = append([]field{}, r.Fields...)
		for j, f := range r.Fields {
			out.rows[i].Fields[j].Value = read(raw, f.Offset, f.Width)
		}
	}
	return out, nil
}
func input(f field) map[string]any {
	m := map[string]any{"id": f.Key, "label": f.Label, "type": "integer", "min": f.Minimum, "max": f.Maximum}
	if len(f.Options) > 0 {
		m["type"] = "select"
		opts := []map[string]any{}
		for _, o := range f.Options {
			opts = append(opts, map[string]any{"value": strconv.FormatUint(uint64(o.Value), 10), "label": o.Label})
		}
		m["options"] = opts
	}
	return m
}
func rowEntry(r record, id, category, title string, fields []field) editorhost.Entry {
	inputs := []map[string]any{}
	values := map[string]any{}
	properties := []map[string]any{}
	near := false
	for _, f := range fields {
		properties = append(properties, map[string]any{"label": f.Label, "value": choiceName(f.Options, f.Value)})
		if f.Writable {
			inputs = append(inputs, input(f))
			if len(f.Options) > 0 {
				values[f.Key] = strconv.FormatUint(uint64(f.Value), 10)
			} else {
				values[f.Key] = f.Value
			}
		}
		near = near || f.Key == "xp" && f.Writable && f.Value < nearCap
	}
	actions := []map[string]any{}
	if len(inputs) > 0 {
		actions = append(actions, map[string]any{"id": "edit", "label": "修改", "mutates": true, "fields": inputs, "values": values})
	}
	if near {
		actions = append(actions, map[string]any{"id": "nearLevel", "label": "准备此角色升至 99 级", "mutates": true, "confirm": "将此角色经验提高到 2,999,999；保存后在游戏中结算升级。", "fields": []any{}, "values": map[string]any{}})
	}
	return editorhost.Entry{ID: id, Category: category, Title: title, Description: r.Key + " · " + r.Aliases + " · " + r.Note, Properties: properties, Actions: actions}
}
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for _, r := range d.rows {
		out = append(out, rowEntry(r, r.Key, r.Category, r.Title, r.Fields))
		for _, f := range r.Fields {
			out = append(out, rowEntry(r, r.Key+"."+f.Key, "all", r.Title+" · "+f.Label, []field{f}))
		}
		if r.Key == "gold" {
			out = append(out, rowEntry(r, "overview.gold", "overview", r.Title, r.Fields))
		}
	}
	for _, category := range []string{"overview", "characters", "supplies", "accessories", "horses", "all"} {
		for _, key := range []string{"prepare", "supplies", "experience", "characters", "accessories", "accessory-stats", "horses"} {
			label, ok := cat.Presets[key]
			if !ok {
				continue
			}
			out = append(out, editorhost.Entry{ID: "preset." + category + "." + key, Category: category, Title: label[0], Description: label[1], Actions: []map[string]any{{"id": key, "label": "应用预设", "mutates": true, "confirm": label[1], "fields": []any{}, "values": map[string]any{}}}})
		}
	}
	for i, g := range cat.Guide {
		out = append(out, editorhost.Entry{ID: fmt.Sprintf("guide%d", i+1), Category: "guide", Title: g[0], Description: g[1]})
	}
	return out
}
func asInteger(v any, selection bool) (uint32, error) {
	if selection {
		if s, ok := v.(string); ok {
			n, e := strconv.ParseUint(s, 10, 32)
			return uint32(n), e
		}
	}
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > math.MaxUint32 {
		return 0, fmt.Errorf("请输入有效整数")
	}
	return uint32(n), nil
}
func (d *document) Plan(draft map[string]editorhost.Mutation, row string, m editorhost.Mutation) (map[string]editorhost.Mutation, error) {
	planned := map[int]uint32{}
	if p, ok := draft["plan"]; ok {
		for o, v := range p.Values["offsets"].(map[int]uint32) {
			planned[o] = v
		}
	}
	set := func(f field, v uint32) error {
		if e := validate(f, v); e != nil {
			return e
		}
		if v == f.Value {
			delete(planned, f.Offset)
		} else {
			planned[f.Offset] = v
		}
		return nil
	}
	if strings.HasPrefix(row, "preset.") {
		parts := strings.Split(row, ".")
		if len(parts) != 3 || parts[2] != m.Action || len(m.Values) != 0 {
			return nil, fmt.Errorf("预设参数无效")
		}
		if _, ok := cat.Presets[m.Action]; !ok {
			return nil, fmt.Errorf("预设无效")
		}
		for _, r := range d.rows {
			for _, f := range r.Fields {
				chosen := r.Category
				target := f.Maximum
				if f.Key == "xp" {
					chosen = "experience"
					target = nearCap
				}
				if r.Category == "accessories" && !strings.HasPrefix(f.Key, "skill") {
					chosen = "accessory-stats"
				}
				if r.Category != "loadouts" && f.Writable && (m.Action == "prepare" || m.Action == chosen) {
					current := f.Value
					if v, ok := planned[f.Offset]; ok {
						current = v
					}
					if e := set(f, max(current, target)); e != nil {
						return nil, e
					}
				}
			}
		}
	} else {
		key := strings.TrimPrefix(row, "overview.")
		parts := strings.Split(key, ".")
		var r *record
		for i := range d.rows {
			if d.rows[i].Key == parts[0] {
				r = &d.rows[i]
				break
			}
		}
		if r == nil || len(parts) > 2 {
			return nil, fmt.Errorf("字段不存在")
		}
		selected := []field{}
		for _, f := range r.Fields {
			if len(parts) == 1 || f.Key == parts[1] {
				selected = append(selected, f)
			}
		}
		if m.Action == "nearLevel" {
			if len(m.Values) != 0 {
				return nil, fmt.Errorf("成长预设无需输入")
			}
			found := false
			for _, f := range selected {
				if f.Key == "xp" && f.Writable {
					if e := set(f, nearCap); e != nil {
						return nil, e
					}
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("当前角色不可使用成长预设")
			}
		} else if m.Action == "edit" {
			n := 0
			for _, f := range selected {
				if !f.Writable {
					continue
				}
				n++
				v, e := asInteger(m.Values[f.Key], len(f.Options) > 0)
				if e != nil {
					return nil, e
				}
				if e = set(f, v); e != nil {
					return nil, e
				}
			}
			if n != len(m.Values) {
				return nil, fmt.Errorf("请完整提交当前动作字段")
			}
		} else {
			return nil, fmt.Errorf("操作无效")
		}
	}
	if len(planned) == 0 {
		return map[string]editorhost.Mutation{}, nil
	}
	return map[string]editorhost.Mutation{"plan": {Action: "fields", Values: map[string]any{"offsets": planned}}}, nil
}
func Spec() editorhost.Spec {
	categories := []map[string]any{}
	for _, key := range []string{"overview", "characters", "supplies", "accessories", "horses", "loadouts", "all", "guide"} {
		categories = append(categories, map[string]any{"id": key, "name": cat.Categories[key], "group": "剑风传奇无双"})
	}
	return editorhost.Spec{ID: "berserk-save-editor", Title: "剑风传奇无双", Description: "CUSA07406 原生字典版。编辑角色培养、金币、素材、装备属性和已有配装。请关联单一玩家镜像；实机读取待验证。", Directory: "SAVE0000", DirectoryPattern: "^SAVE[0-9]{4}$", Filename: "DATA.BIN", Titles: []string{"CUSA07406"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, Categories: categories}
}
