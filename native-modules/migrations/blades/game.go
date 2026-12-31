// Package blades edits named values without recompressing unrelated LZ4 records.
package blades

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"sort"
	"xcsave/native-modules/editorhost"
)

const Size = 0x100020
const plainSize = 0x208000

type field struct {
	Group, Title, Detail    string
	Offsets                 []int
	Value, Minimum, Maximum int
}
type document struct {
	raw, block, plain []byte
	sources           []uint32
	blockEnd          int
	fields            map[string]field
}

func tagged(name string) []byte {
	b := make([]byte, 5)
	b[0] = 3
	binary.LittleEndian.PutUint32(b[1:], uint32(len(name)))
	return append(b, []byte(name)...)
}
func concat(parts ...[]byte) []byte {
	b := []byte{}
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}
func anchor(b, marker []byte) (int, error) {
	start := bytes.Index(b, marker)
	if start < 0 || bytes.Index(b[start+1:], marker) >= 0 {
		return 0, fmt.Errorf("已知游戏记录缺失或出现重复。")
	}
	return start + len(marker), nil
}

var ingredient = regexp.MustCompile(`^Ingredient_[0-9]{3}$`)
var materials = map[string]string{"Wood": "木材", "Iron": "铁", "Coal": "煤"}

func materialRows(plain []byte) ([]struct {
	Key, Title string
	Offset     int
}, error) {
	out := []struct {
		Key, Title string
		Offset     int
	}{}
	pos, e := anchor(plain, concat(tagged("GoodsInventory"), []byte{1, 2, 1}))
	if e != nil {
		return nil, e
	}
	ids := map[string]bool{}
	for pos < len(plain) && plain[pos] == 3 {
		if len(ids) >= 100 || pos > len(plain)-5 {
			return nil, fmt.Errorf("锻造库存表长度异常。")
		}
		length := int(binary.LittleEndian.Uint32(plain[pos+1:]))
		if length < 1 || length > 48 || length > len(plain)-pos-5 {
			return nil, fmt.Errorf("锻造库存项目名称长度异常。")
		}
		endName := pos + 5 + length
		key := string(plain[pos+5 : endName])
		for _, b := range []byte(key) {
			if b > 127 {
				return nil, fmt.Errorf("锻造库存名称不是 ASCII。")
			}
		}
		body := concat([]byte{1, 2, 1}, tagged("IsKnown"), []byte{7})
		endFlag := endName + len(body)
		payload := concat(tagged("Amount"), []byte{5})
		value := endFlag + 1 + len(payload)
		if value > len(plain)-5 || ids[key] || !bytes.Equal(plain[endName:endFlag], body) || plain[endFlag] > 1 || !bytes.Equal(plain[endFlag+1:value], payload) || plain[value+4] != 2 {
			return nil, fmt.Errorf("锻造库存项目结构异常。")
		}
		ids[key] = true
		title, known := materials[key]
		if known || ingredient.MatchString(key) {
			if !known {
				title = "锻造材料 " + key
			}
			out = append(out, struct {
				Key, Title string
				Offset     int
			}{key, title, value})
		}
		pos = value + 5
	}
	if pos >= len(plain) || plain[pos] != 2 || !ids["Wood"] || !ids["Iron"] || !ids["Coal"] {
		return nil, fmt.Errorf("锻造库存记录不完整。")
	}
	return out, nil
}
func Parse(raw []byte) (*document, error) {
	if len(raw) != Size || string(raw[:4]) != "0002" {
		return nil, fmt.Errorf("请选择本作的 0002 AutoSave 业务文件。")
	}
	length := int(binary.LittleEndian.Uint32(raw[4:]))
	if length < 8 || length > 0x100000-8 {
		return nil, fmt.Errorf("首段 LZ4 长度超出预期范围。")
	}
	d := &document{raw: bytes.Clone(raw), block: bytes.Clone(raw[8 : 8+length]), blockEnd: 8 + length, fields: map[string]field{}}
	var e error
	d.plain, d.sources, e = decode(d.block, plainSize, true)
	if e != nil {
		return nil, e
	}
	header := d.plain
	prefix := []byte{15, 0, 0, 0}
	prefix = append(prefix, []byte("Blades savegame")...)
	if !bytes.HasPrefix(header, prefix) || !bytes.Contains(header, concat([]byte{8, 0, 0, 0}, []byte("AutoSave"))) || !bytes.Contains(header, concat([]byte{14, 0, 0, 0}, []byte("Blades Of Fire"))) {
		return nil, fmt.Errorf("首段不是本作的自动存档结构。")
	}
	uses := make([]uint32, len(d.block))
	for _, s := range d.sources {
		uses[s]++
	}
	health, e := anchor(header, concat(tagged("Values"), []byte{1, 2, 1}, tagged("Health"), []byte{5}))
	if e != nil {
		return nil, e
	}
	if health > len(header)-5 || header[health+4] != 2 {
		return nil, fmt.Errorf("当前生命记录边界异常。")
	}
	d.add(uses, "health", "growth", "当前生命", "存档保存的阿兰当前生命数值。", []int{health}, 1, 9999)
	stamina, e := anchor(header, concat(tagged("GemsInventory"), []byte{1, 2, 1}, tagged("StaminaGems"), []byte{5}))
	if e != nil {
		return nil, e
	}
	gemsPrefix := concat(tagged("HealthGems"), []byte{5})
	healthGems := stamina + 4 + len(gemsPrefix)
	if healthGems > len(header)-5 || !bytes.Equal(header[stamina+4:healthGems], gemsPrefix) || header[healthGems+4] != 2 {
		return nil, fmt.Errorf("生命和耐力宝石库存结构异常。")
	}
	d.add(uses, "gems", "growth", "生命与耐力宝石", "将两类成长宝石计数同时设为同一个值。", []int{stamina, healthGems}, 0, 80)
	rows, e := materialRows(header)
	if e != nil {
		return nil, e
	}
	for _, r := range rows {
		detail := "以游戏内部材料编号显示的锻造库存数量。"
		if _, ok := materials[r.Key]; ok {
			detail = "锻造库存数量。"
		}
		d.add(uses, r.Key, "inventory", r.Title, detail, []int{r.Offset}, 0, 9999)
	}
	if len(d.fields) == 0 {
		return nil, fmt.Errorf("当前压缩布局没有可独立保存的已知字段。")
	}
	return d, nil
}
func (d *document) add(uses []uint32, key, group, title, detail string, offsets []int, low, high int) {
	value := float64(math.Float32frombits(binary.LittleEndian.Uint32(d.plain[offsets[0]:])))
	if !(value >= float64(low) && value <= float64(high)) || math.Trunc(value) != value {
		return
	}
	for _, o := range offsets {
		if float64(math.Float32frombits(binary.LittleEndian.Uint32(d.plain[o:]))) != value {
			return
		}
	}
	type link struct {
		Origin   uint32
		Position int
	}
	links := []link{}
	involved := map[uint32]uint32{}
	for _, o := range offsets {
		for i, origin := range d.sources[o : o+4] {
			links = append(links, link{origin, i})
			involved[origin]++
		}
	}
	fixed, reused := []link{}, []link{}
	for _, l := range links {
		if uses[l.Origin] > involved[l.Origin] {
			fixed = append(fixed, l)
		}
		if involved[l.Origin] > 1 {
			reused = append(reused, l)
		}
	}
	allowed := func(candidate int) bool {
		encoded := make([]byte, 4)
		binary.LittleEndian.PutUint32(encoded, math.Float32bits(float32(candidate)))
		for _, l := range fixed {
			if encoded[l.Position] != d.block[l.Origin] {
				return false
			}
		}
		shared := map[uint32]byte{}
		for _, l := range reused {
			old, ok := shared[l.Origin]
			if ok && old != encoded[l.Position] {
				return false
			}
			shared[l.Origin] = encoded[l.Position]
		}
		return true
	}
	minimum, maximum := int(value), int(value)
	if len(fixed) > 0 || len(reused) > 0 {
		for minimum > low && allowed(minimum-1) {
			minimum--
		}
		for maximum < high && allowed(maximum+1) {
			maximum++
		}
	} else {
		minimum, maximum = low, high
	}
	if minimum < maximum {
		d.fields[key] = field{group, title, detail, offsets, int(value), minimum, maximum}
	}
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func (d *document) Entries() []editorhost.Entry {
	keys := []string{}
	for k := range d.fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []editorhost.Entry{}
	for _, k := range keys {
		f := d.fields[k]
		out = append(out, editorhost.Entry{ID: k, Category: f.Group, Title: f.Title, Description: fmt.Sprintf("当前值 %d。%s", f.Value, f.Detail), Actions: []map[string]any{{"id": "set", "label": "修改数值", "mutates": true, "fields": []map[string]any{{"id": "value", "label": f.Title, "type": "integer", "min": f.Minimum, "max": f.Maximum}}, "values": map[string]any{"value": f.Value}}}})
	}
	return out
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	expected := bytes.Clone(d.plain)
	block := bytes.Clone(d.block)
	requested := map[string]int{}
	for k, m := range changes {
		f, ok := d.fields[k]
		if !ok {
			return nil, fmt.Errorf("字段不可编辑。")
		}
		v, numeric := m.Values["value"].(float64)
		if m.Action != "set" || len(m.Values) != 1 || !numeric || math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < float64(f.Minimum) || v > float64(f.Maximum) {
			return nil, fmt.Errorf("请输入当前字段显示范围内的整数。")
		}
		encoded := make([]byte, 4)
		binary.LittleEndian.PutUint32(encoded, math.Float32bits(float32(v)))
		for _, o := range f.Offsets {
			copy(expected[o:o+4], encoded)
			for i, origin := range d.sources[o : o+4] {
				if d.plain[o+i] != encoded[i] {
					block[origin] = encoded[i]
				}
			}
		}
		requested[k] = int(v)
	}
	rebuilt, _, e := decode(block, plainSize, false)
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(rebuilt, expected) {
		return nil, fmt.Errorf("当前 LZ4 布局会连带改变其他游戏记录，请重开编辑器。")
	}
	raw := bytes.Clone(d.raw)
	copy(raw[8:d.blockEnd], block)
	out, e := Parse(raw)
	if e != nil {
		return nil, e
	}
	for k, v := range requested {
		f, ok := out.fields[k]
		if !ok || f.Value != v {
			return nil, fmt.Errorf("读取暂存文件得到的字段值与请求不一致。")
		}
	}
	return out, nil
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "blades-of-fire-editor", Title: "烈焰之刃 存档编辑器（实验版）", Description: "编辑自动存档中的生命、成长宝石和锻造库存。请关联单一镜像；实机读取待验证。", Directory: "sce_sdmemory", Filename: "memory.dat", Titles: []string{"PPSA26312"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, Categories: []map[string]any{{"id": "growth", "name": "生命与成长", "group": "自动存档"}, {"id": "inventory", "name": "锻造库存", "group": "自动存档"}}}
}
