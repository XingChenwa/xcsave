// Package mordor implements the original plain PS4 GOTY SAVE v1/WEAP v5 format.
package mordor

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"xcsave/native-modules/editorhost"
)

const Size = 1024 * 1024

var tags = []string{"AUDS", "DISP", "GODC", "CO00", "MMST", "PERF", "PICB", "PDOC", "MGVC", "GMRC", "GSET", "CRSC"}

type slot struct {
	offsets [3]int
	values  [3]uint32
}
type document struct {
	raw   []byte
	end   int
	slots [2]slot
}

func segment(raw []byte, start, limit int, tag string) (uint32, int, int, error) {
	if start < 0 || limit > len(raw) || start > limit-20 {
		return 0, 0, 0, fmt.Errorf("存档数据段未保存完整。")
	}
	le := binary.LittleEndian
	size, reserved, payloadSize := uint64(le.Uint32(raw[start+8:])), le.Uint32(raw[start+12:]), uint64(le.Uint32(raw[start+16:]))
	end := uint64(start) + 16 + size
	if string(raw[start:start+4]) != tag || reserved != 0 || size != payloadSize+4 || end > uint64(limit) {
		return 0, 0, 0, fmt.Errorf("存档数据段的标识或长度与支持的版本不符。")
	}
	return le.Uint32(raw[start+4:]), start + 20, int(end), nil
}
func sum(raw []byte) uint32 {
	var n uint32
	for _, b := range raw {
		n += uint32(b)
	}
	return n
}
func Parse(raw []byte) (*document, error) {
	if len(raw) != Size {
		return nil, fmt.Errorf("游戏数据大小与支持的版本不符。")
	}
	le := binary.LittleEndian
	end64 := uint64(12) + uint64(le.Uint32(raw[20:]))
	if le.Uint32(raw) != Size-8 || string(raw[8:12]) != "SAVE" || le.Uint32(raw[12:]) != 1 || le.Uint32(raw[24:]) != uint32(len(tags)) || end64 < 28 || end64 > Size {
		return nil, fmt.Errorf("需要本作 PS4 年度版普通 SAVE 数据。")
	}
	end := int(end64)
	checksum := sum(raw[24:end])
	if le.Uint32(raw[4:]) != checksum || le.Uint32(raw[16:]) != checksum {
		return nil, fmt.Errorf("存档帧的字节累加值不符。")
	}
	d := &document{raw: bytes.Clone(raw), end: end}
	start := 28
	for _, tag := range tags {
		_, _, next, e := segment(raw, start, end, tag)
		if e != nil {
			return nil, e
		}
		start = next
	}
	if start > end-4 || le.Uint32(raw[start:]) != 2 {
		return nil, fmt.Errorf("内部存档槽布局暂不支持。")
	}
	start += 4
	for i := range d.slots {
		if start > end-12 {
			return nil, fmt.Errorf("缺少内部存档槽。")
		}
		payload := start + 12
		slotEnd64 := uint64(payload) + uint64(le.Uint32(raw[start+4:]))
		if le.Uint32(raw[start:]) != 2 || le.Uint32(raw[start+8:]) != 0 || slotEnd64 <= uint64(payload) || slotEnd64 > uint64(end) {
			return nil, fmt.Errorf("存档槽描述有误。")
		}
		limit := int(slotEnd64)
		v, _, prefixEnd, e := segment(raw, payload, limit, "SAVE")
		if e != nil {
			return nil, e
		}
		if v != 22 || prefixEnd > limit-4 {
			return nil, fmt.Errorf("内部存档版本暂不支持。")
		}
		tailSize := uint64(le.Uint32(raw[prefixEnd:]))
		if uint64(prefixEnd+4)+tailSize != uint64(limit) {
			return nil, fmt.Errorf("内部存档槽的长度不符。")
		}
		v, _, position, e := segment(raw, prefixEnd+4, limit, "IVGD")
		if e != nil {
			return nil, e
		}
		if v != 1 {
			return nil, fmt.Errorf("内部物品布局暂不支持。")
		}
		v, p, weaponEnd, e := segment(raw, position, limit, "WEAP")
		if e != nil {
			return nil, e
		}
		if v != 5 || weaponEnd-p != 20 {
			return nil, fmt.Errorf("武器符文槽版本暂不支持。")
		}
		if _, _, _, e = segment(raw, weaponEnd, limit, "ENT2"); e != nil {
			return nil, e
		}
		for j := 0; j < 4; j++ {
			o := p + j*5
			value := le.Uint32(raw[o+1:])
			if raw[o] != 4 || (j == 3 && value != 1) || (j < 3 && (value < 1 || value > 5)) {
				return nil, fmt.Errorf("武器符文槽数值不在支持范围。")
			}
			if j < 3 {
				d.slots[i].offsets[j] = o + 1
				d.slots[i].values[j] = value
			}
		}
		start = limit
	}
	return d, nil
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func maximum(v [3]uint32) uint32  { return max(v[0], v[1], v[2]) }
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for i, s := range d.slots {
		low := maximum(s.values)
		a := []map[string]any{}
		if s.values != ([3]uint32{5, 5, 5}) {
			a = append(a, map[string]any{"id": "set", "label": "同步提升符文槽", "mutates": true, "fields": []map[string]any{{"id": "value", "label": "每件武器的符文槽数", "type": "integer", "min": low, "max": 5}}, "values": map[string]any{"value": low}}, map[string]any{"id": "maxRunes", "label": "补满为 5 槽", "mutates": true, "fields": []any{}, "values": map[string]any{}, "confirm": "将当前游戏槽长剑、弓和匕首的符文槽数同步升至 5？"})
		}
		out = append(out, editorhost.Entry{ID: fmt.Sprintf("slot%d", i+1), Category: fmt.Sprintf("slot%d", i+1), Title: "长剑、弓、匕首的符文槽", Description: fmt.Sprintf("三件武器当前槽数 %d / %d / %d。只写当前镜像；请关联要使用的单一主存档镜像。", s.values[0], s.values[1], s.values[2]), Actions: a})
	}
	return out
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	for key, m := range changes {
		index := -1
		switch key {
		case "slot1":
			index = 0
		case "slot2":
			index = 1
		default:
			return nil, fmt.Errorf("请选择有效的游戏槽。")
		}
		value := uint32(5)
		if m.Action == "set" {
			v, ok := m.Values["value"].(float64)
			if !ok || len(m.Values) != 1 || math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < float64(maximum(d.slots[index].values)) || v > 5 {
				return nil, fmt.Errorf("请输入当前槽数最高值至 5 之间的整数。")
			}
			value = uint32(v)
		} else if m.Action != "maxRunes" || len(m.Values) != 0 {
			return nil, fmt.Errorf("符文槽操作无效。")
		}
		for _, o := range d.slots[index].offsets {
			binary.LittleEndian.PutUint32(raw[o:], value)
		}
	}
	checksum := sum(raw[24:d.end])
	binary.LittleEndian.PutUint32(raw[4:], checksum)
	binary.LittleEndian.PutUint32(raw[16:], checksum)
	return Parse(raw)
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "shadow-of-mordor-goty-editor", Title: "中土世界：暗影魔多 年度版存档编辑器", Description: "同步提升选定游戏槽中三件武器的符文槽数。请选择单一镜像；只写当前工作副本。实机读取待验证。", Directory: "GameData", Filename: "SYSTEM.DAT", Files: map[string]string{"GameData": "SYSTEM.DAT", "sce_sdmemory": "memory.dat"}, Titles: []string{"CUSA02152"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, Categories: []map[string]any{{"id": "slot1", "name": "游戏槽 1", "group": "武器符文"}, {"id": "slot2", "name": "游戏槽 2", "group": "武器符文"}}}
}
