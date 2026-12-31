// Package tsushima implements the two provided plain dis.dat story layouts.
package tsushima

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"regexp"
	"xcsave/native-modules/editorhost"
)

const Size = 555008
const magic = 0x14e

//go:embed catalog.json
var catalogJSON []byte

type item struct {
	Name, English, Use, Trophy string
	Target, Limit              uint32
}
type ammo struct {
	Name, English string
	Base, Limit   uint32
}
type hunt struct {
	Trophy, English, NextStep string
	Target                    int
}
type catalogData struct {
	Resources                map[string]item
	Ammo                     map[string]ammo
	Hunts                    map[string]hunt
	Gear, Groups             []json.RawMessage
	Vanity                   [][3]string
	GearGroups, GearIds      []uint32
	ResourceOrder, AmmoOrder []string
	Katana, SakaiArmor       map[string]uint32
	TrophySteps              [][5]string
}

var cat = func() catalogData {
	var c catalogData
	if e := json.Unmarshal(catalogJSON, &c); e != nil {
		panic(e)
	}
	var raw map[string]json.RawMessage
	json.Unmarshal(catalogJSON, &raw)
	for k, v := range c.Hunts {
		var fields map[string]json.RawMessage
		json.Unmarshal(raw["hunts"], &fields)
		var detail map[string]json.RawMessage
		json.Unmarshal(fields[k], &detail)
		json.Unmarshal(detail["next_step"], &v.NextStep)
		c.Hunts[k] = v
	}
	return c
}()

type field struct {
	Key, Group, Label, Note, English, Condition, Trophy string
	Value, Maximum                                      uint32
	Offset, Mirror                                      int
}
type document struct {
	raw     []byte
	Length  int
	Version uint32
	fields  map[string]field
	order   []string
}

var namePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{1,39}$`)

func pack8(v byte) []byte { return []byte{v} }
func pack16(v ...uint16) []byte {
	b := make([]byte, 2*len(v))
	for i, n := range v {
		binary.LittleEndian.PutUint16(b[i*2:], n)
	}
	return b
}
func pack32(v ...uint32) []byte {
	b := make([]byte, 4*len(v))
	for i, n := range v {
		binary.LittleEndian.PutUint32(b[i*4:], n)
	}
	return b
}
func concat(parts ...[]byte) []byte {
	b := []byte{}
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}
func checksum(raw []byte, length int, version uint32) uint32 {
	sum := uint32(length) + magic + version
	for _, b := range raw[16:length] {
		sum += uint32(b)
	}
	return sum
}
func (d *document) unique(signature []byte, label string) (int, error) {
	p := bytes.Index(d.raw[16:d.Length], signature)
	if p < 0 {
		return 0, fmt.Errorf("%s结构缺失。", label)
	}
	p += 16
	if bytes.Index(d.raw[p+1:d.Length], signature) >= 0 {
		return 0, fmt.Errorf("%s结构重复。", label)
	}
	return p, nil
}
func (d *document) add(f field) error {
	if _, ok := d.fields[f.Key]; ok {
		return fmt.Errorf("字段重复。")
	}
	d.fields[f.Key] = f
	d.order = append(d.order, f.Key)
	return nil
}
func Parse(raw []byte) (*document, error) {
	if len(raw) != Size {
		return nil, fmt.Errorf("dis.dat 大小与已验证的故事模式不同。")
	}
	le := binary.LittleEndian
	length, version := int(le.Uint32(raw[4:])), le.Uint32(raw[12:])
	if le.Uint32(raw) != magic || version != 10 && version != 47 || length <= 16 || length > Size {
		return nil, fmt.Errorf("dis.dat 头部或版本未获支持。")
	}
	if !bytes.Equal(raw[length:], make([]byte, Size-length)) || le.Uint32(raw[8:]) != checksum(raw, length, version) {
		return nil, fmt.Errorf("dis.dat 长度或文件校验错误。")
	}
	d := &document{raw: bytes.Clone(raw), Length: length, Version: version, fields: map[string]field{}}
	if e := d.inventory(); e != nil {
		return nil, e
	}
	if e := d.collections(); e != nil {
		return nil, e
	}
	if e := d.gear(); e != nil {
		return nil, e
	}
	if version == 10 {
		if e := d.vanity(); e != nil {
			return nil, e
		}
		if e := d.travel(); e != nil {
			return nil, e
		}
	}
	return d, nil
}
func (d *document) SupportsTitle(title string) bool {
	return d.Version == 10 && title == "CUSA11456" || d.Version == 47 && title == "PPSA02225"
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func (d *document) inventory() error {
	le := binary.LittleEndian
	offset, e := d.unique(concat(pack32(48, 11), []byte("ArrowNormal")), "背包")
	if e != nil {
		return e
	}
	offset += 4
	words := 3
	if d.Version == 47 {
		words = 5
	}
	type entry struct {
		Name   string
		Offset int
		Values []uint32
	}
	entries := []entry{}
	seen := map[string]bool{}
	for i := 0; i < 48; i++ {
		if offset > d.Length-4 {
			return fmt.Errorf("背包索引超出存档范围。")
		}
		width := uint64(le.Uint32(d.raw[offset:]))
		offset += 4
		end64 := uint64(offset) + width
		if end64+uint64(words*4) > uint64(d.Length) {
			return fmt.Errorf("背包名称或长度无效。")
		}
		end := int(end64)
		name := string(d.raw[offset:end])
		if !namePattern.MatchString(name) || seen[name] {
			return fmt.Errorf("背包记录名称无效或重复。")
		}
		seen[name] = true
		v := []uint32{}
		for j := 0; j < words; j++ {
			v = append(v, le.Uint32(d.raw[end+4*j:]))
		}
		entries = append(entries, entry{name, end + 4, v})
		offset = end + words*4
	}
	tail := []string{"Supplies", "Hide", "Flowers", "TestItem", "SurvivalCurrency", "NGPFlowers"}
	if offset >= d.Length || d.raw[offset] != 255 {
		return fmt.Errorf("背包目录边界不同。")
	}
	for i, n := range tail {
		if entries[len(entries)-6+i].Name != n {
			return fmt.Errorf("背包目录顺序不同。")
		}
	}
	for _, k := range append(append([]string{}, cat.ResourceOrder...), cat.AmmoOrder...) {
		if !seen[k] {
			return fmt.Errorf("背包缺少必需字段 %s。", k)
		}
	}
	for _, entry := range entries {
		key, v := entry.Name, entry.Values
		if it, ok := cat.Resources[key]; ok {
			active := v[0] == 1 && v[1] <= 0x7fffffff
			o := -1
			condition := "当前记录未启用"
			if active {
				o = entry.Offset
				condition = "现有记录已启用"
			}
			d.add(field{Key: key, Group: "supplies", Label: it.Name, Value: v[1], Offset: o, Mirror: -1, Maximum: max(it.Limit, v[1]), Note: it.Use, English: it.English, Condition: condition, Trophy: it.Trophy})
		} else if it, ok := cat.Ammo[key]; ok {
			reason := ""
			if d.Version != 47 {
				reason = "PS4 此版缺少弹药双计数写入依据"
			} else if v[0] != 1 && v[0] != 3 {
				reason = "当前记录未启用"
			} else if v[1] != v[2] || v[1] > it.Limit {
				reason = "主数量副本不一致或存量超出已验证范围"
			}
			maximum := max(v[1], it.Base)
			o, mirror := -1, -1
			if reason == "" && maximum > 0 {
				o = entry.Offset
				mirror = o + 4
				reason = "已解锁，修改时同步主数量副本"
			} else if reason == "" {
				reason = "暂无可用补充上限"
			}
			trophy := ""
			if key == "ArrowNormal" {
				trophy = "目击者死"
			}
			d.add(field{Key: key, Group: "ammo", Label: it.Name, Value: v[1], Offset: o, Mirror: mirror, Maximum: maximum, Note: "修改已取得道具的库存。", English: it.English, Condition: reason, Trophy: trophy})
		}
	}
	return nil
}
func (d *document) stateRecords(signatures [][]byte, stride int, label string, after []byte, optional bool) ([][2]int, error) {
	if optional && bytes.Index(d.raw[16:d.Length], signatures[0]) < 0 {
		return nil, nil
	}
	start, e := d.unique(signatures[0], label)
	if e != nil {
		return nil, e
	}
	end := start + stride*len(signatures)
	if end+len(after) > d.Length || !bytes.Equal(d.raw[end:end+len(after)], after) {
		return nil, fmt.Errorf("%s记录边界无法校验。", label)
	}
	records := [][2]int{}
	for i, s := range signatures {
		o := start + stride*i
		state := o + len(s)
		if state >= d.Length || !bytes.Equal(d.raw[o:state], s) || d.raw[state] > 2 {
			return nil, fmt.Errorf("%s记录结构与已知格式不同。", label)
		}
		records = append(records, [2]int{state, int(d.raw[state])})
	}
	return records, nil
}
func (d *document) collections() error {
	for _, raw := range cat.Groups {
		var a []json.RawMessage
		json.Unmarshal(raw, &a)
		var key, label string
		var count int
		var group4, id4, group5, id5 uint16
		json.Unmarshal(a[0], &key)
		json.Unmarshal(a[1], &label)
		json.Unmarshal(a[2], &count)
		json.Unmarshal(a[3], &group4)
		json.Unmarshal(a[4], &id4)
		json.Unmarshal(a[5], &group5)
		json.Unmarshal(a[6], &id5)
		group, first := group4, id4
		if d.Version == 47 {
			group, first = group5, id5
		}
		prefix := concat(pack8(3), pack16(group, group+1))
		signatures := [][]byte{}
		for i := 0; i < count; i++ {
			signatures = append(signatures, concat(prefix, pack16(first+uint16(i))))
		}
		records, e := d.stateRecords(signatures, 13, label, concat(pack8(2), pack16(group)), false)
		if e != nil {
			return e
		}
		for i, r := range records {
			note := "故事模式收藏状态。"
			if r[1] == 0 {
				note = "游戏保留状态，保持原值。"
			}
			o := -1
			if r[1] == 1 {
				o = r[0]
			}
			name := fmt.Sprintf("%s.%02d", key, i+1)
			d.add(field{Key: name, Group: key, Label: fmt.Sprintf("%s %02d", label, i+1), Value: uint32(r[1]), Offset: o, Mirror: -1, Maximum: 2, Note: note, Trophy: cat.Hunts[key].Trophy})
		}
	}
	group, first, final, artifact := uint16(0x1fe8), uint16(0x269), uint16(0x1de), uint16(0x277)
	if d.Version == 47 {
		group, first, final, artifact = 0x2873, 0x301, 0x2a1, 0x30f
	}
	signatures := [][]byte{}
	for i := 0; i < 14; i++ {
		signatures = append(signatures, concat(pack8(2), pack16(group, first+uint16(i))))
	}
	signatures = append(signatures, concat(pack8(2), pack16(group+2, final)))
	records, e := d.stateRecords(signatures, 11, "马鞍", concat(pack8(3), pack16(group+2, group+3, artifact)), false)
	if e != nil {
		return e
	}
	for i, r := range records {
		o := -1
		if r[1] == 1 {
			o = r[0]
		}
		key := fmt.Sprintf("saddles.%02d", i+1)
		d.add(field{Key: key, Group: "saddles", Label: fmt.Sprintf("马鞍 %02d", i+1), Value: uint32(r[1]), Offset: o, Mirror: -1, Maximum: 2, Note: "本篇马鞍外观记录，可在装备菜单核对。", English: "Saddle"})
	}
	return nil
}
func (d *document) gear() error {
	groupChange, idChange := uint32(0), uint32(0)
	if d.Version == 47 {
		groupChange, idChange = 0x7e6, 0x3b
	}
	ids := []uint32{}
	for i := uint32(0x53); i < 0x76; i++ {
		ids = append(ids, i)
	}
	ids = append(ids, cat.GearIds...)
	if len(ids) != len(cat.GearGroups) {
		return fmt.Errorf("内置装备目录长度不同。")
	}
	signatures := [][]byte{}
	for i, g := range cat.GearGroups {
		group := uint32(0x1f00) + g + groupChange
		if d.Version == 47 && i >= 53 {
			group++
		}
		signatures = append(signatures, concat(pack8(2), pack16(uint16(group), uint16(ids[i]+idChange))))
	}
	records, e := d.stateRecords(signatures, 11, "武器和铠甲升级", nil, true)
	if e != nil {
		return e
	}
	if len(records) == 0 {
		return nil
	}
	index := 0
	for _, raw := range cat.Gear {
		var a []json.RawMessage
		json.Unmarshal(raw, &a)
		var key, label, english, trophy string
		var tiers int
		json.Unmarshal(a[0], &key)
		json.Unmarshal(a[1], &label)
		json.Unmarshal(a[2], &english)
		json.Unmarshal(a[3], &tiers)
		json.Unmarshal(a[4], &trophy)
		if index == 32 {
			index += 3
		}
		if index+tiers > len(records) {
			return fmt.Errorf("装备目录超出记录范围。")
		}
		chain := records[index : index+tiers]
		index += tiers
		level := 0
		for i, r := range chain {
			if r[1] == 2 {
				level = i + 1
			}
		}
		staged := level > 0 && level < tiers
		for i := 0; i < level; i++ {
			staged = staged && chain[i][1] == 2
		}
		if staged {
			staged = chain[level][1] == 1
		}
		o := -1
		note := "缺少可连续推进的下一阶，请在游戏装备菜单核对。"
		maximum := level
		if staged {
			o = chain[level][0]
			maximum++
			note = "已有装备，前序等级齐全，可推进一阶。"
		} else if level == tiers {
			note = "记录已达目录上限。"
		}
		d.add(field{Key: "gear." + key, Group: "gear", Label: label, Value: uint32(level), Offset: o, Mirror: -1, Maximum: uint32(maximum), Note: "显示最高已记录的升级阶数，仅修改下一级记录。", English: english, Condition: note, Trophy: trophy})
	}
	return nil
}
func (d *document) vanity() error {
	signatures := [][]byte{}
	for i := range cat.Vanity {
		signatures = append(signatures, concat(pack8(2), pack16(0x1fe6, 0x1b0+uint16(i))))
	}
	records, e := d.stateRecords(signatures, 11, "具名外观", concat(pack8(2), pack16(0x1fe6, 0x1b0+uint16(len(cat.Vanity)))), true)
	if e != nil {
		return e
	}
	for i, r := range records {
		v := cat.Vanity[i]
		o := -1
		if r[1] == 1 {
			o = r[0]
		}
		d.add(field{Key: "vanity." + v[0], Group: "vanity", Label: v[1], Value: uint32(r[1]), Offset: o, Mirror: -1, Maximum: 2, Note: "本篇可收集头带或斗笠。", English: v[2], Trophy: "丰神俊朗"})
	}
	return nil
}
func (d *document) travel() error {
	signatures := [][]byte{}
	for i := 0; i < 136; i++ {
		signatures = append(signatures, concat(pack8(1), pack16(0x888+uint16(i))))
	}
	records, e := d.stateRecords(signatures, 9, "快速旅行", []byte{2, 0x89, 0x20, 0x10, 9}, true)
	if e != nil {
		return e
	}
	for i, r := range records {
		o := -1
		if r[1] == 1 {
			o = r[0]
		}
		key := fmt.Sprintf("travel.%03d", i+1)
		d.add(field{Key: key, Group: "travel", Label: fmt.Sprintf("快速旅行点 %03d", i+1), Value: uint32(r[1]), Offset: o, Mirror: -1, Maximum: 2, Note: "按存档顺序显示，只修改旅行点；据点解放需在游戏结算。", English: "Fast Travel"})
	}
	return nil
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	for key, m := range changes {
		f, ok := d.fields[key]
		if !ok || f.Offset < 0 || m.Action != "value" || len(m.Values) != 1 {
			return nil, fmt.Errorf("该记录目前无法修改。")
		}
		v, ok := m.Values["value"].(uint32)
		if !ok {
			return nil, fmt.Errorf("该记录数值无效。")
		}
		if f.Group == "supplies" || f.Group == "ammo" {
			if v > f.Maximum {
				return nil, fmt.Errorf("数量超出范围。")
			}
			binary.LittleEndian.PutUint32(raw[f.Offset:], v)
			if f.Mirror >= 0 {
				binary.LittleEndian.PutUint32(raw[f.Mirror:], v)
			}
		} else if f.Group == "gear" {
			if v != f.Maximum {
				return nil, fmt.Errorf("装备只能推进下一阶。")
			}
			raw[f.Offset] = 2
		} else {
			if v != 2 {
				return nil, fmt.Errorf("状态仅支持登记为已完成。")
			}
			raw[f.Offset] = 2
		}
	}
	binary.LittleEndian.PutUint32(raw[8:], checksum(raw, d.Length, d.Version))
	out, e := Parse(raw)
	if e != nil {
		return nil, e
	}
	for key, m := range changes {
		if out.fields[key].Value != m.Values["value"] {
			return nil, fmt.Errorf("字段回读不一致。")
		}
	}
	for key, f := range d.fields {
		o := f
		o.Value = out.fields[key].Value
		out.fields[key] = o
	}
	return out, nil
}
