// Package ninjawars implements the provided PS4 spirit gem inventory/board layout.
package ninjawars

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"xcsave/native-modules/editorhost"
)

const Size = 0x100000
const usedEnd = 0x43d4
const boardSize = 400

type gem struct{ Kind, Level uint16 }
type board [25]gem
type document struct {
	raw            []byte
	stock, minimum map[gem]uint16
	boards         [10]board
	presets        [5]board
}

func empty(g gem) bool      { return g.Kind == 0xffff || g.Kind == 0xfffe }
func boardOffset(i int) int { return 0x173c + 0x1fc*i + 0x24 }
func stockOffset(g gem) int { return 0x530 + 24*int(g.Kind) + 2*(int(g.Level)-1) }
func readBoard(raw []byte, o int) (board, error) {
	var b board
	counts := map[uint16]int{}
	for i := range b {
		p := o + i*16
		g := gem{binary.LittleEndian.Uint16(raw[p:]), binary.LittleEndian.Uint16(raw[p+2:])}
		if !bytes.Equal(raw[p+4:p+16], make([]byte, 12)) || (empty(g) && g.Level != 1) || (!empty(g) && (g.Kind >= 50 || g.Level < 1 || g.Level > 10)) {
			return b, fmt.Errorf("灵珠格的类型或等级与支持的格式不符。")
		}
		b[i] = g
		if !empty(g) {
			counts[g.Kind]++
			if counts[g.Kind] > 5 {
				return b, fmt.Errorf("灵珠板存在超过五颗的同种灵珠。")
			}
		}
	}
	return b, nil
}
func Parse(raw []byte) (*document, error) {
	if len(raw) != Size {
		return nil, fmt.Errorf("手动档文件长度与支持的格式不符。")
	}
	le := binary.LittleEndian
	if le.Uint32(raw) != 0 || le.Uint32(raw[4:]) != usedEnd || le.Uint32(raw[8:]) != 10 || !bytes.Equal(raw[usedEnd:], make([]byte, Size-usedEnd)) {
		return nil, fmt.Errorf("手动档头部或尾部与支持的格式不符。")
	}
	d := &document{raw: bytes.Clone(raw), stock: map[gem]uint16{}}
	for k := 0; k < 50; k++ {
		for l := 1; l <= 12; l++ {
			g := gem{uint16(k), uint16(l)}
			v := le.Uint16(raw[stockOffset(g):])
			if (l > 10 && v != 0) || v > 99 {
				return nil, fmt.Errorf("灵珠库存计数与支持的格式不符。")
			}
			if v > 0 {
				d.stock[g] = v
			}
		}
	}
	for i := range d.boards {
		b, e := readBoard(raw, boardOffset(i))
		if e != nil {
			return nil, e
		}
		d.boards[i] = b
	}
	for i := range d.presets {
		b, e := readBoard(raw, 0xf58+boardSize*i)
		if e != nil {
			return nil, e
		}
		d.presets[i] = b
	}
	all := append(append([]board{}, d.boards[:]...), d.presets[:]...)
	for _, b := range all {
		counts := equipped(b)
		for g, v := range counts {
			if int(d.stock[g]) < v {
				return nil, fmt.Errorf("角色或预设的灵珠数量与共享库存不一致。")
			}
		}
	}
	d.minimum = d.stock
	return d, nil
}
func equipped(b board) map[gem]int {
	m := map[gem]int{}
	for _, g := range b {
		if !empty(g) {
			m[g]++
		}
	}
	return m
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func gemLabel(g gem) string {
	if empty(g) {
		return "空格"
	}
	return fmt.Sprintf("灵珠 %02d · Lv.%d", g.Kind, g.Level)
}
func position(i int) string { return fmt.Sprintf("第 %d 行第 %d 列", i/5+1, i%5+1) }
func selection(id, label, field, fieldLabel string, options []map[string]any) map[string]any {
	return map[string]any{"id": id, "label": label, "mutates": true, "fields": []map[string]any{{"id": field, "label": fieldLabel, "type": "select", "options": options}}, "values": map[string]any{field: options[0]["value"]}}
}
func (d *document) Entries() []editorhost.Entry {
	rows := []editorhost.Entry{}
	gems := []gem{}
	for g := range d.stock {
		gems = append(gems, g)
	}
	sort.Slice(gems, func(i, j int) bool {
		if gems[i].Kind != gems[j].Kind {
			return gems[i].Kind < gems[j].Kind
		}
		return gems[i].Level < gems[j].Level
	})
	for _, g := range gems {
		min := d.minimum[g]
		a := []map[string]any{}
		if min < 99 {
			a = append(a, map[string]any{"id": "stockCount", "label": "增补库存", "mutates": true, "fields": []map[string]any{{"id": "count", "label": "设定库存总量", "type": "integer", "min": min, "max": 99}}, "values": map[string]any{"count": d.stock[g]}})
		}
		rows = append(rows, editorhost.Entry{ID: fmt.Sprintf("gem%02d-%d", g.Kind, g.Level), Category: "stock", Title: gemLabel(g), Description: fmt.Sprintf("共享库存 %d 颗；可设范围 %d–99。", d.stock[g], min), Actions: a})
	}
	for i, b := range d.boards {
		on := equipped(b)
		for slot, g := range b {
			a := []map[string]any{}
			if !empty(g) {
				places := []map[string]any{}
				for target, other := range b {
					if !empty(other) && other != g {
						places = append(places, map[string]any{"value": fmt.Sprintf("slot%d", target+1), "label": position(target) + " · " + gemLabel(other)})
					}
				}
				if len(places) > 0 {
					a = append(a, selection("swap", "交换灵珠", "destination", "交换位置", places))
				}
				ranks := []map[string]any{}
				for _, other := range gems {
					if other.Kind == g.Kind && other.Level != g.Level && int(d.stock[other]) > on[other] {
						ranks = append(ranks, map[string]any{"value": fmt.Sprintf("level%d", other.Level), "label": fmt.Sprintf("Lv.%d · 可再装备 %d 颗", other.Level, int(d.stock[other])-on[other])})
					}
				}
				if len(ranks) > 0 {
					a = append(a, selection("equipLevel", "换装同种灵珠", "rank", "持有等级", ranks))
				}
			}
			rows = append(rows, editorhost.Entry{ID: fmt.Sprintf("board%02d-slot%d", i+1, slot+1), Category: fmt.Sprintf("board%02d", i+1), Title: position(slot), Description: gemLabel(g), Actions: a})
		}
	}
	return rows
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	le := binary.LittleEndian
	for key, m := range changes {
		if strings.HasPrefix(key, "gem") {
			var k, l int
			if _, e := fmt.Sscanf(key, "gem%d-%d", &k, &l); e != nil || key != fmt.Sprintf("gem%02d-%d", k, l) || k < 0 || k >= 50 || l < 1 || l > 10 {
				return nil, fmt.Errorf("库存条目无效")
			}
			g := gem{uint16(k), uint16(l)}
			v, ok := m.Values["count"].(float64)
			if m.Action != "stockCount" || len(m.Values) != 1 || !ok || math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || d.minimum[g] == 0 || v < float64(d.minimum[g]) || v > 99 {
				return nil, fmt.Errorf("请输入现存数量至 99 的整数。")
			}
			le.PutUint16(raw[stockOffset(g):], uint16(v))
		} else {
			var index int
			if _, e := fmt.Sscanf(key, "board%d", &index); e != nil || key != fmt.Sprintf("board%02d", index) || index < 1 || index > 10 || m.Action != "board" || len(m.Values) != 1 {
				return nil, fmt.Errorf("灵珠板修改无效")
			}
			b, ok := m.Values["gems"].(board)
			if !ok {
				return nil, fmt.Errorf("灵珠板修改无效")
			}
			for slot, g := range b {
				original := d.boards[index-1][slot]
				if empty(original) && g != original {
					return nil, fmt.Errorf("请选择已装备灵珠的格子。")
				}
				p := boardOffset(index-1) + slot*16
				le.PutUint16(raw[p:], g.Kind)
				le.PutUint16(raw[p+2:], g.Level)
			}
			// Actions can reorder equipped gems or choose an owned level, never create/remove kinds.
			origKinds, newKinds := map[uint16]int{}, map[uint16]int{}
			for slot, g := range b {
				origKinds[d.boards[index-1][slot].Kind]++
				newKinds[g.Kind]++
			}
			for k, n := range origKinds {
				if newKinds[k] != n {
					return nil, fmt.Errorf("只能交换已装备的灵珠或更换持有等级。")
				}
			}
		}
	}
	out, e := Parse(raw)
	if e != nil {
		return nil, e
	}
	out.minimum = d.minimum
	return out, nil
}
func (d *document) Plan(draft map[string]editorhost.Mutation, row string, m editorhost.Mutation) (map[string]editorhost.Mutation, error) {
	current, e := d.Updated(draft)
	if e != nil {
		return nil, e
	}
	c := current.(*document)
	if strings.HasPrefix(row, "gem") {
		if _, e = d.Updated(map[string]editorhost.Mutation{row: m}); e != nil {
			return nil, e
		}
		v := uint16(m.Values["count"].(float64))
		var k, l int
		fmt.Sscanf(row, "gem%d-%d", &k, &l)
		if v == d.stock[gem{uint16(k), uint16(l)}] {
			delete(draft, row)
		} else {
			draft[row] = m
		}
		return draft, nil
	}
	var chosen *editorhost.Entry
	for _, entry := range c.Entries() {
		if entry.ID == row {
			copy := entry
			chosen = &copy
			break
		}
	}
	if chosen == nil || len(m.Values) != 1 {
		return nil, fmt.Errorf("动作参数无效")
	}
	allowed := false
	for _, a := range chosen.Actions {
		if a["id"] != m.Action {
			continue
		}
		fields := a["fields"].([]map[string]any)
		field := fields[0]["id"].(string)
		v, ok := m.Values[field].(string)
		if !ok {
			continue
		}
		for _, option := range fields[0]["options"].([]map[string]any) {
			allowed = allowed || option["value"] == v
		}
	}
	if !allowed {
		return nil, fmt.Errorf("请选择页面所示的有效选项。")
	}
	var index, slot int
	if _, e = fmt.Sscanf(row, "board%d-slot%d", &index, &slot); e != nil || index < 1 || index > 10 || slot < 1 || slot > 25 {
		return nil, fmt.Errorf("灵珠格无效")
	}
	b := c.boards[index-1]
	switch m.Action {
	case "swap":
		s := m.Values["destination"].(string)
		target, _ := strconv.Atoi(strings.TrimPrefix(s, "slot"))
		b[slot-1], b[target-1] = b[target-1], b[slot-1]
	case "equipLevel":
		s := m.Values["rank"].(string)
		level, _ := strconv.Atoi(strings.TrimPrefix(s, "level"))
		b[slot-1].Level = uint16(level)
	default:
		return nil, fmt.Errorf("动作无效")
	}
	key := fmt.Sprintf("board%02d", index)
	if b == d.boards[index-1] {
		delete(draft, key)
	} else {
		draft[key] = editorhost.Mutation{Action: "board", Values: map[string]any{"gems": b}}
	}
	return draft, nil
}
func Spec() editorhost.Spec {
	cats := []map[string]any{{"id": "stock", "name": "灵珠库存", "group": "共享物资"}}
	for i := 1; i <= 10; i++ {
		cats = append(cats, map[string]any{"id": fmt.Sprintf("board%02d", i), "name": fmt.Sprintf("角色记录 %02d", i), "group": "角色灵珠板"})
	}
	return editorhost.Spec{ID: "ninja-wars-spirit-gems", Title: "忍者大战 海王星 × 闪乱神乐 · 灵珠编辑器", Description: "调整角色灵珠板的装备和已持有灵珠的共享库存。实机读取待验证。", Directory: "Savedata01", Filename: "file 01", Titles: []string{"CUSA29604"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, Categories: cats}
}
