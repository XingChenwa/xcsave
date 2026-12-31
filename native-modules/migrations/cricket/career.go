// Package cricket implements the provided fixed-width version 21 career format.
package cricket

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"xcsave/native-modules/editorhost"
)

const SaveLimit = 32 << 20
const DataLimit = 64 << 20
const careerRoot = 0xb43bec93
const playerRecord = 0x1e552292
const goalRecord = 0x39843b97
const goalText = 0xd6033728
const goalTarget = 0xfa08a9e8
const goalProgress = 0x830f4de6
const goalCopy = 0xf2668f2d

var widths = map[uint16]int{0xfde8: 1, 0xfdea: 1, 0xfdeb: 1, 0xfdec: 2, 0xfded: 2, 0xfdee: 4, 0xfdef: 4, 0xfdf0: 8, 0xfdf1: 8, 0xfdf2: 4, 0xffff: 1}

type member struct {
	Key         uint32
	Offset      uint32
	Kind, Count uint16
}
type schema struct {
	Size   int
	Fields map[uint32]member
	Order  []uint32
}
type goal struct {
	Index                                             int
	Title, Original, Group, TextPattern, TitlePattern string
	Target, Current                                   int
	Offsets                                           [2]int
	Writable                                          bool
	TextOffset, TargetOffset, TargetLimit             int
}
type scalarSpec struct {
	ID, Title, Name, Purpose, Trophy string
	Key                              uint32
	Maximum                          uint64
}

var scalarSpecs = []scalarSpec{{"battingAP", "累计击球能力点", "m_battingAbilityPointsEarned", "记录当前生涯球员已取得的击球能力点。", "Making The Bap", 0x9707aee6, 200}, {"bowlingAP", "累计投球能力点", "m_bowlingAbilityPointsEarned", "记录当前生涯球员已取得的投球能力点。", "Making The Bap", 0x852cdce7, 200}, {"fieldingAP", "累计防守能力点", "m_fieldingAbilityPointsEarned", "记录当前生涯球员已取得的防守能力点。", "", 0xf76ac9b1, 595}}

type scalar struct {
	Spec           scalarSpec
	Offset         int
	Value, Maximum uint64
}
type document struct {
	source, raw []byte
	types       map[uint16]uint32
	schemas     []schema
	body        int
	goals       []goal
	scalars     map[string]scalar
	values      map[string]uint64
}

func expand(source []byte) ([]byte, error) {
	if len(source) > SaveLimit || len(source) < 4 || !bytes.Equal(source[:4], []byte{0xcd, 0xab, 0xcd, 0xab}) {
		return nil, fmt.Errorf("生涯数据的外层格式不支持，请重新导出当前生涯槽。")
	}
	input := bytes.NewReader(source[4:])
	r, e := zlib.NewReader(input)
	if e != nil {
		return nil, fmt.Errorf("生涯数据压缩流损坏。")
	}
	raw, e := io.ReadAll(io.LimitReader(r, DataLimit+1))
	ce := r.Close()
	if e != nil || ce != nil || len(raw) > DataLimit || input.Len() != 0 {
		return nil, fmt.Errorf("生涯数据压缩流不完整或超出大小范围。")
	}
	return raw, nil
}
func compress(raw []byte) ([]byte, error) {
	var b bytes.Buffer
	b.Write([]byte{0xcd, 0xab, 0xcd, 0xab})
	w, e := zlib.NewWriterLevel(&b, zlib.BestSpeed)
	if e != nil {
		return nil, e
	}
	if _, e = w.Write(raw); e != nil {
		return nil, e
	}
	if e = w.Close(); e != nil {
		return nil, e
	}
	if b.Len() > SaveLimit {
		return nil, fmt.Errorf("重新压缩的生涯数据超出支持范围。")
	}
	return b.Bytes(), nil
}
func (d *document) readSchemas() error {
	raw := d.raw
	le := binary.LittleEndian
	if len(raw) < 8 || !bytes.Equal(raw[:6], []byte{0xbc, 0xed, 0x34, 0x12, 1, 0}) {
		return fmt.Errorf("生涯数据没有受支持的序列化文件头。")
	}
	count := int(le.Uint16(raw[6:]))
	cursor := 8 + count*6
	if count < 1 || count > 1024 || cursor > len(raw)-6 {
		return fmt.Errorf("生涯类型表越界。")
	}
	d.types = map[uint16]uint32{}
	seen := map[uint32]bool{}
	for i := 0; i < count; i++ {
		o := 8 + i*6
		key, index := le.Uint32(raw[o:]), le.Uint16(raw[o+4:])
		if int(index) >= count || seen[key] {
			return fmt.Errorf("生涯类型编号不完整或重复。")
		}
		if _, ok := d.types[index]; ok {
			return fmt.Errorf("生涯类型编号重复。")
		}
		seen[key] = true
		d.types[index] = key
	}
	total := 0
	for i := 0; i < count; i++ {
		if cursor > len(raw)-6 {
			return fmt.Errorf("生涯类型表意外结束。")
		}
		records, size := int(le.Uint16(raw[cursor:])), int(le.Uint32(raw[cursor+2:]))
		cursor += 6
		total += records
		if records > 4096 || total > 65536 || size > DataLimit || records*12 > len(raw)-cursor {
			return fmt.Errorf("生涯字段表越界或过大。")
		}
		s := schema{Size: size, Fields: map[uint32]member{}}
		for j := 0; j < records; j++ {
			o := cursor + j*12
			m := member{le.Uint32(raw[o:]), le.Uint32(raw[o+4:]), le.Uint16(raw[o+8:]), le.Uint16(raw[o+10:])}
			if _, ok := s.Fields[m.Key]; ok {
				return fmt.Errorf("生涯字段表含重复编号。")
			}
			s.Fields[m.Key] = m
			s.Order = append(s.Order, m.Key)
		}
		d.schemas = append(d.schemas, s)
		cursor += records * 12
	}
	if cursor+d.schemas[0].Size != len(raw) {
		return fmt.Errorf("生涯数据长度和类型表不匹配。")
	}
	for _, s := range d.schemas {
		ranges := [][2]uint64{}
		for _, m := range s.Fields {
			width, ok := widths[m.Kind]
			if m.Kind > 0 && int(m.Kind) < count {
				width = d.schemas[m.Kind].Size
				ok = true
			}
			size := uint64(width) * uint64(m.Count)
			end := uint64(m.Offset) + size
			if !ok || end > uint64(s.Size) {
				return fmt.Errorf("生涯字段类型或长度超出记录范围。")
			}
			if size > 0 {
				ranges = append(ranges, [2]uint64{uint64(m.Offset), end})
			}
		}
		sort.Slice(ranges, func(i, j int) bool {
			if ranges[i][0] != ranges[j][0] {
				return ranges[i][0] < ranges[j][0]
			}
			return ranges[i][1] < ranges[j][1]
		})
		for i := 1; i < len(ranges); i++ {
			if ranges[i-1][1] > ranges[i][0] {
				return fmt.Errorf("生涯字段有效范围重叠。")
			}
		}
	}
	d.body = cursor
	return nil
}

type hop struct {
	Key   uint32
	Index int
}

func (d *document) resolve(path ...hop) (int, member, error) {
	o, kind := d.body, uint16(0)
	var m member
	for _, p := range path {
		if int(kind) >= len(d.schemas) {
			return 0, m, fmt.Errorf("生涯记录路径类型不符。")
		}
		var ok bool
		m, ok = d.schemas[kind].Fields[p.Key]
		if !ok || p.Index < 0 || p.Index >= int(m.Count) {
			return 0, m, fmt.Errorf("生涯记录必需字段缺失。")
		}
		kind = m.Kind
		width := widths[kind]
		if int(kind) < len(d.schemas) {
			width = d.schemas[kind].Size
		}
		o += int(m.Offset) + p.Index*width
	}
	return o, m, nil
}
func (d *document) readGoals() error {
	le := binary.LittleEndian
	base := []hop{{careerRoot, 0}, {playerRecord, 0}}
	_, entries, e := d.resolve(append(base, hop{goalRecord, 0})...)
	if e != nil {
		return e
	}
	if int(entries.Kind) >= len(d.schemas) || d.types[entries.Kind] != 0x3070705d || entries.Count < 1 || entries.Count > 32 {
		return fmt.Errorf("此版本的生涯目标结构暂不支持。")
	}
	s := d.schemas[entries.Kind]
	required := map[uint32][2]uint16{goalText: {0xfdeb, 128}, goalTarget: {0xfded, 1}, goalProgress: {0xfded, 1}, goalCopy: {0xfded, 1}, 0x258c4bd2: {0xfde8, 1}, 0x9d2bb37e: {0xfde8, 1}, 0x768bda56: {0xfdeb, 128}}
	for k, shape := range required {
		m, ok := s.Fields[k]
		if !ok || m.Kind != shape[0] || m.Count != shape[1] {
			return fmt.Errorf("目标字段类型和长度与已验证结构不一致。")
		}
	}
	countOff, count, e := d.resolve(append(base, hop{0x14e95da8, 0})...)
	if e != nil {
		return e
	}
	if count.Kind != 0xfded || le.Uint16(d.raw[countOff:]) != entries.Count {
		return fmt.Errorf("生涯目标数量与结构不一致。")
	}
	patterns := []struct {
		Text, Title, Group string
		Limit              int
	}{{"Score %d runs", "取得 %d 分", "batting", 350}, {"Hit %d fours", "击出 %d 次四分球", "batting", 20}, {"Hit %d sixes", "击出 %d 次六分球", "batting", 10}, {"Bowl %d dot balls", "投出 %d 个零得分球", "bowling", 300}, {"Bowl %d maiden overs", "完成 %d 个零失分回合", "bowling", 40}}
	for i := 0; i < int(entries.Count); i++ {
		start, _, e := d.resolve(append(base, hop{goalRecord, i})...)
		if e != nil {
			return e
		}
		offset := func(k uint32) int { return start + int(s.Fields[k].Offset) }
		text := func(k uint32) string {
			b := d.raw[offset(k) : offset(k)+128]
			if end := bytes.IndexByte(b, 0); end >= 0 {
				b = b[:end]
			}
			return strings.ToValidUTF8(string(b), "\ufffd")
		}
		title, icon := text(goalText), text(0x768bda56)
		target, current := int(le.Uint16(d.raw[offset(goalTarget):])), int(le.Uint16(d.raw[offset(goalProgress):]))
		g := goal{Index: i, Title: title, Original: title, Group: "其他", Target: target, Current: current, Offsets: [2]int{offset(goalProgress), offset(goalCopy)}, Writable: current < target && current == int(le.Uint16(d.raw[offset(goalCopy):])) && d.raw[offset(0x258c4bd2)] == 0 && d.raw[offset(0x9d2bb37e)] == 0, TextOffset: offset(goalText), TargetOffset: offset(goalTarget)}
		for _, p := range patterns {
			if fmt.Sprintf(p.Text, target) == title && strings.HasPrefix(icon, "ui/textures/objectives/obj_"+p.Group) {
				g.Title = fmt.Sprintf(p.Title, target)
				g.Group = p.Group
				g.TextPattern = p.Text
				g.TitlePattern = p.Title
				expected := make([]byte, 128)
				copy(expected, []byte(title))
				if bytes.Equal(expected, d.raw[g.TextOffset:g.TextOffset+128]) {
					g.TargetLimit = max(p.Limit, target)
				}
				break
			}
		}
		g.Writable = g.Writable && g.Group != "其他"
		d.goals = append(d.goals, g)
	}
	return nil
}
func Parse(source []byte) (*document, error) {
	raw, e := expand(source)
	if e != nil {
		return nil, e
	}
	d := &document{source: bytes.Clone(source), raw: raw, scalars: map[string]scalar{}, values: map[string]uint64{}}
	if e = d.readSchemas(); e != nil {
		return nil, e
	}
	version, ok := d.schemas[0].Fields[0x4671ae97]
	if !ok || version.Kind != 0xffff || version.Count != 2 || binary.LittleEndian.Uint16(raw[d.body+int(version.Offset):]) != 21 {
		return nil, fmt.Errorf("此生涯内部版本暂不支持，请选择版本 21 的生涯槽。")
	}
	if e = d.readGoals(); e != nil {
		return nil, e
	}
	for _, spec := range scalarSpecs {
		start, r, e := d.resolve(hop{careerRoot, 0}, hop{playerRecord, 0})
		if e != nil {
			return nil, e
		}
		if d.types[r.Kind] != 0x6c99ab07 || r.Count != 1 {
			return nil, fmt.Errorf("生涯成长记录类型不一致。")
		}
		m, ok := d.schemas[r.Kind].Fields[spec.Key]
		if !ok || m.Kind != 0xfdef || m.Count != 1 {
			return nil, fmt.Errorf("生涯成长字段类型不一致。")
		}
		offset := start + int(m.Offset)
		v := uint64(binary.LittleEndian.Uint32(raw[offset:]))
		d.scalars[spec.ID] = scalar{spec, offset, v, max(spec.Maximum, v)}
		d.values[spec.ID] = v
	}
	for _, g := range d.goals {
		d.values[fmt.Sprintf("goal%d", g.Index)] = uint64(g.Current)
		d.values[fmt.Sprintf("target%d", g.Index)] = uint64(g.Target)
	}
	return d, nil
}
func (d *document) Bytes() []byte { return bytes.Clone(d.source) }
func (d *document) validate(edits map[string]uint64) error {
	for k := range edits {
		if _, ok := d.values[k]; !ok {
			return fmt.Errorf("字段不存在。")
		}
	}
	for _, g := range d.goals {
		progress, p := edits[fmt.Sprintf("goal%d", g.Index)]
		target, t := edits[fmt.Sprintf("target%d", g.Index)]
		if !p && !t {
			continue
		}
		if !p {
			progress = uint64(g.Current)
		}
		if !t {
			target = uint64(g.Target)
		}
		if !g.Writable || progress >= target {
			return fmt.Errorf("请输入介于零和目标差一步之间的进度。")
		}
		if t && (target < 2 || target > uint64(g.TargetLimit)) {
			return fmt.Errorf("目标门槛超出可编辑范围。")
		}
	}
	for k, f := range d.scalars {
		if v, ok := edits[k]; ok && v > f.Maximum {
			return fmt.Errorf("数值超出此字段的可编辑范围。")
		}
	}
	return nil
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	if len(changes) == 0 {
		return Parse(d.source)
	}
	m, ok := changes["plan"]
	if !ok || len(changes) != 1 || m.Action != "fields" || len(m.Values) != 1 {
		return nil, fmt.Errorf("待保存字段无效。")
	}
	edits, ok := m.Values["values"].(map[string]uint64)
	if !ok {
		return nil, fmt.Errorf("待保存字段无效。")
	}
	if e := d.validate(edits); e != nil {
		return nil, e
	}
	raw := bytes.Clone(d.raw)
	le := binary.LittleEndian
	for _, g := range d.goals {
		if v, ok := edits[fmt.Sprintf("goal%d", g.Index)]; ok {
			for _, o := range g.Offsets {
				le.PutUint16(raw[o:], uint16(v))
			}
		}
		if v, ok := edits[fmt.Sprintf("target%d", g.Index)]; ok {
			le.PutUint16(raw[g.TargetOffset:], uint16(v))
			clear(raw[g.TextOffset : g.TextOffset+128])
			copy(raw[g.TextOffset:], []byte(fmt.Sprintf(g.TextPattern, v)))
		}
	}
	for k, f := range d.scalars {
		if v, ok := edits[k]; ok {
			le.PutUint32(raw[f.Offset:], uint32(v))
		}
	}
	source, e := compress(raw)
	if e != nil {
		return nil, e
	}
	out, e := Parse(source)
	if e != nil {
		return nil, e
	}
	for k, v := range edits {
		if out.values[k] != v {
			return nil, fmt.Errorf("暂存文件字段回读不一致。")
		}
	}
	for i, g := range d.goals {
		out.goals[i].Writable = g.Writable
		out.goals[i].TargetLimit = g.TargetLimit
	}
	for k, f := range d.scalars {
		o := out.scalars[k]
		o.Maximum = f.Maximum
		out.scalars[k] = o
	}
	return out, nil
}
func action(id, label string, low, high uint64, value uint64) map[string]any {
	return map[string]any{"id": id, "label": label, "mutates": true, "fields": []map[string]any{{"id": "value", "label": label, "type": "integer", "min": low, "max": high}}, "values": map[string]any{"value": value}}
}
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for _, category := range []string{"dictionary", "growth", "goals"} {
		if category != "goals" {
			for _, spec := range scalarSpecs {
				f := d.scalars[spec.ID]
				out = append(out, editorhost.Entry{ID: spec.ID, Category: category, Title: spec.Title, Description: fmt.Sprintf("当前 %d · %s · %s %08x · %s", f.Value, spec.Purpose, spec.Name, spec.Key, spec.Trophy), Actions: []map[string]any{action("editScalar", "修改累计值", 0, f.Maximum, f.Value)}})
			}
		}
		if category != "growth" {
			for _, g := range d.goals {
				a := []map[string]any{}
				if g.Writable {
					a = append(a, action("edit", "修改进度", 0, uint64(g.Target-1), uint64(g.Current)))
					if g.TargetLimit > g.Current && g.TargetLimit >= 2 {
						a = append(a, action("editTarget", "修改目标门槛", uint64(max(2, g.Current+1)), uint64(g.TargetLimit), uint64(g.Target)))
					}
				}
				out = append(out, editorhost.Entry{ID: fmt.Sprintf("r%d", g.Index), Category: category, Title: g.Title, Description: fmt.Sprintf("进度 %d / %d · %s · m_progress 830f4de6 / f2668f2d · m_target fa08a9e8", g.Current, g.Target, g.Original), Actions: a})
			}
		}
		presets := []string{}
		if category != "goals" {
			presets = []string{"nearBattingAP", "nearBowlingAP"}
		}
		if category != "growth" {
			for _, group := range []string{"all", "batting", "bowling"} {
				for _, g := range d.goals {
					if g.Writable && (group == "all" || g.Group == group) {
						presets = append(presets, group)
						break
					}
				}
			}
		}
		for _, key := range presets {
			label := "目标差一步：" + key
			if strings.HasPrefix(key, "near") {
				label = "累计能力点准备至 199：" + key
			}
			out = append(out, editorhost.Entry{ID: "bulk:" + category + ":" + key, Category: category, Title: label, Description: "保存后在生涯中完成对应动作，并完成比赛结算。", Actions: []map[string]any{{"id": key, "label": "应用预设", "mutates": true, "confirm": "执行此预设？保留已有更高进度，可撤销。", "fields": []map[string]any{}, "values": map[string]any{}}}})
		}
	}
	for i, s := range d.schemas {
		if d.types[uint16(i)] == 0x88e07636 {
			continue
		}
		for j, k := range s.Order {
			m := s.Fields[k]
			if k == 0xb3de33a8 || d.types[m.Kind] == 0x88e07636 {
				continue
			}
			shape := fmt.Sprintf("子记录 %08x", d.types[m.Kind])
			if w, ok := widths[m.Kind]; ok {
				shape = fmt.Sprintf("类型 %04x · %d 字节元素", m.Kind, w)
			}
			out = append(out, editorhost.Entry{ID: fmt.Sprintf("type%d.field%d", i, j), Category: "fields", Title: fmt.Sprintf("记录 %08x / 字段 %08x", d.types[uint16(i)], k), Description: fmt.Sprintf("%s · %d 个 · 只读结构浏览", shape, m.Count)})
		}
	}
	for _, g := range [][3]string{{"making", "Making The Bap", "同一生涯球员取得 200 击球或 200 投球能力点。准备到 199 后在生涯实际获取同类能力点并完成比赛。"}, {"average", "Average Performance", "生涯完成至少 6 场 Test，击球平均分高于 50。"}, {"signed", "Signed Up", "在生涯菜单接受一份合约。"}, {"competition", "Not Beleaguered!", "各官方赛事先进入实战画面，再完成该场比赛。"}} {
		out = append(out, editorhost.Entry{ID: "guide:" + g[0], Category: "trophies", Title: g[1], Description: g[2]})
	}
	return out
}
func (d *document) Plan(draft map[string]editorhost.Mutation, row string, m editorhost.Mutation) (map[string]editorhost.Mutation, error) {
	current, e := d.Updated(draft)
	if e != nil {
		return nil, e
	}
	c := current.(*document)
	chosen := false
	for _, r := range c.Entries() {
		if r.ID == row {
			for _, a := range r.Actions {
				chosen = chosen || a["id"] == m.Action
			}
		}
	}
	if !chosen {
		return nil, fmt.Errorf("动作不属于当前记录。")
	}
	planned := map[string]uint64{}
	if p, ok := draft["plan"]; ok {
		for k, v := range p.Values["values"].(map[string]uint64) {
			planned[k] = v
		}
	}
	set := func(k string, v uint64) {
		if v == d.values[k] {
			delete(planned, k)
		} else {
			planned[k] = v
		}
	}
	if strings.HasPrefix(row, "bulk:") {
		if len(m.Values) != 0 {
			return nil, fmt.Errorf("预设无需输入参数。")
		}
		if m.Action == "nearBattingAP" || m.Action == "nearBowlingAP" {
			k := "battingAP"
			if m.Action == "nearBowlingAP" {
				k = "bowlingAP"
			}
			set(k, max(c.values[k], 199))
		} else {
			for _, g := range c.goals {
				if g.Writable && (m.Action == "all" || g.Group == m.Action) {
					set(fmt.Sprintf("goal%d", g.Index), uint64(max(g.Current, g.Target-1)))
				}
			}
		}
	} else {
		v, ok := m.Values["value"].(float64)
		if !ok || len(m.Values) != 1 || math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < 0 || v > math.MaxUint32 {
			return nil, fmt.Errorf("请输入可编辑范围内的整数。")
		}
		key := row
		if m.Action == "edit" || m.Action == "editTarget" {
			i, e := strconv.Atoi(strings.TrimPrefix(row, "r"))
			if e != nil || row != fmt.Sprintf("r%d", i) || i < 0 || i >= len(d.goals) {
				return nil, fmt.Errorf("目标编号无效。")
			}
			key = fmt.Sprintf("goal%d", i)
			if m.Action == "editTarget" {
				key = fmt.Sprintf("target%d", i)
			}
		}
		set(key, uint64(v))
	}
	if e = d.validate(planned); e != nil {
		return nil, e
	}
	if len(planned) == 0 {
		return map[string]editorhost.Mutation{}, nil
	}
	return map[string]editorhost.Mutation{"plan": {Action: "fields", Values: map[string]any{"values": planned}}}, nil
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "cricket-24-career-editor", Title: "Cricket 24 离线生涯字典", Description: "编辑当前离线生涯累计能力点和活动目标。请关联单一 Career 槽；完成后的奖励需在游戏中结算，实机读取待验证。", Directory: "Career001", DirectoryPattern: "^Career[0-9]{3}$", RequireDirectoryLeaf: true, Filename: "CareerData.SAV", Titles: []string{"CUSA43293"}, Limit: SaveLimit, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, Categories: []map[string]any{{"id": "dictionary", "name": "生涯字典", "group": "概览"}, {"id": "growth", "name": "累计能力点", "group": "成长"}, {"id": "goals", "name": "生涯目标", "group": "进度"}, {"id": "fields", "name": "字段结构", "group": "结构"}, {"id": "trophies", "name": "奖杯路线", "group": "攻略"}}}
}

func (d *document) Filters(category string) []map[string]any {
	if category != "dictionary" && category != "growth" && category != "goals" {
		return []map[string]any{}
	}
	return []map[string]any{{"value": "editable", "label": "可编辑"}, {"value": "readonly", "label": "只读"}}
}
