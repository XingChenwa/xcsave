// Package burst implements the provided Burst Re:Newal resource and growth format.
package burst

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"xcsave/native-modules/editorhost"
)

const Size = 0x10f6f8
const stride = 0x1f70

var roster = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 21, 25, 26, 33, 34}

type field struct {
	category, label, description string
	offset                       int
	maximum, stored              uint32
	paired                       bool
}
type document struct {
	raw    []byte
	fields map[string]field
	values map[string]uint32
}

func Parse(raw []byte) (*document, error) {
	if len(raw) != Size || !bytes.Equal(raw[:4], []byte{14, 0, 1, 0}) {
		return nil, fmt.Errorf("业务槽的文件长度或版本头与已知格式不符。")
	}
	le := binary.LittleEndian
	if le.Uint32(raw[0x14:]) != uint32(len(roster)) || !bytes.Equal(raw[0x18:0x20], bytes.Repeat([]byte{255}, 8)) {
		return nil, fmt.Errorf("业务槽的角色表头与已知格式不符。")
	}
	d := &document{raw: bytes.Clone(raw), fields: map[string]field{
		"money":  {"resources", "游戏货币", "用于游戏内商店消费。", 8, 9999999, 99999999, false},
		"elixir": {"resources", "成长秘药", "用于角色成长。", 12, 999, 999, false},
	}, values: map[string]uint32{}}
	for _, i := range roster {
		o := 0x20 + i*stride
		xp, level, zero, yin, yang := le.Uint32(raw[o:]), le.Uint32(raw[o+4:]), le.Uint32(raw[o+8:]), le.Uint32(raw[o+12:]), le.Uint32(raw[o+16:])
		if zero != 0 || xp > 99999999 || level >= 50 || yin > 40000 || yang > 40000 || !bytes.Equal(raw[o+stride-0x1c:o+stride-4], make([]byte, 24)) {
			return nil, fmt.Errorf("业务槽的角色记录与已知格式不符。")
		}
		if xp == 0 && level == 0 && yin == 0 && yang == 0 {
			continue
		}
		label := fmt.Sprintf("角色记录 %02d", i+1)
		d.fields[fmt.Sprintf("rank%02d", i+1)] = field{"growth", label + "等级", "同步经验至已知的 50 级记录值。", o + 4, 50, 50, true}
		d.fields[fmt.Sprintf("yin%02d", i+1)] = field{"mastery", label + "阴熟练度", "影响阴形态的战斗成长。", o + 12, 40000, 40000, false}
		d.fields[fmt.Sprintf("yang%02d", i+1)] = field{"mastery", label + "阳熟练度", "影响阳形态的战斗成长。", o + 16, 40000, 40000, false}
	}
	for key, f := range d.fields {
		v := le.Uint32(raw[f.offset:])
		if f.paired {
			v++
		}
		if v > f.stored {
			return nil, fmt.Errorf("资源数值超出已知存档范围。")
		}
		d.values[key] = v
	}
	return d, nil
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func (d *document) Entries() []editorhost.Entry {
	keys := make([]string, 0, len(d.fields))
	for k := range d.fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]editorhost.Entry, 0, len(keys))
	for _, k := range keys {
		f := d.fields[k]
		v := d.values[k]
		a := map[string]any{"id": "set", "label": "修改数值", "mutates": true, "fields": []map[string]any{{"id": "value", "label": f.label, "type": "integer", "min": 0, "max": f.maximum}}, "values": map[string]any{"value": v}}
		if f.paired {
			a = map[string]any{"id": "max", "label": "升至 50 级", "mutates": true, "fields": []any{}, "values": map[string]any{}}
		}
		actions := []map[string]any{a}
		if f.paired && v == 50 {
			actions = []map[string]any{}
		}
		out = append(out, editorhost.Entry{ID: k, Category: f.category, Title: f.label, Description: fmt.Sprintf("当前数值 %d。%s", v, f.description), Actions: actions})
	}
	return out
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	le := binary.LittleEndian
	for k, m := range changes {
		f, ok := d.fields[k]
		if !ok {
			return nil, fmt.Errorf("该角色或资源不可修改。")
		}
		if f.paired {
			if m.Action != "max" || len(m.Values) != 0 {
				return nil, fmt.Errorf("当前角色成长只提供升至 50 级。")
			}
			le.PutUint32(raw[f.offset-4:], 99999999)
			le.PutUint32(raw[f.offset:], 49)
			continue
		}
		v, ok := m.Values["value"].(float64)
		if m.Action != "set" || len(m.Values) != 1 || !ok || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > float64(f.maximum) || math.Trunc(v) != v {
			return nil, fmt.Errorf("请输入允许范围内的整数。")
		}
		le.PutUint32(raw[f.offset:], uint32(v))
	}
	return Parse(raw)
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "senran-kagura-burst-growth-editor", Title: "闪乱神乐 Burst Re:Newal · 资源与成长编辑器", Description: "实验版。调整货币、成长秘药及有战斗记录角色的等级和熟练度。PS4 实机读取待验证。", Directory: "savedata000", Filename: "savedata.dat", Titles: []string{"CUSA11712"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, Categories: []map[string]any{{"id": "resources", "name": "资源", "group": "游戏进度"}, {"id": "growth", "name": "角色成长", "group": "战斗成长"}, {"id": "mastery", "name": "阴阳熟练度", "group": "战斗成长"}}}
}
