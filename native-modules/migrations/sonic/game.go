// Package sonic edits existing offline Sonic/Shadow records without altering scores or times.
package sonic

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

const SonicSize = 129548
const ShadowSize = 444144
const slotStep = 0xa8a4

//go:embed catalog.json
var catalogJSON []byte

type catalogData struct {
	Sonic, Shadow                 map[string][2]string
	SonicTrophies, ShadowTrophies [][3]string
}

var cat = func() catalogData {
	var c catalogData
	if e := json.Unmarshal(catalogJSON, &c); e != nil {
		panic(e)
	}
	return c
}()
var grades = []string{"D", "C", "B", "A", "S"}
var sectionNames = map[string]string{"overview": "概览", "main": "主关评级", "challenge": "挑战评级", "boss": "战斗评级", "all": "全部记录", "inventory": "白色空间物品", "trophies": "离线奖杯步骤"}
var presetNames = map[string]string{"main": "主关已通关记录升至 S", "challenge": "挑战已通关记录升至 S", "boss": "战斗已通关记录升至 S", "all": "已通关评级全部升至 S", "near": "主关 S：留最后一幕亲自结算", "boxes": "补足三色开箱钥匙", "rings": "补至 50 枚金环"}

type item struct {
	Key, Label, Purpose  string
	Offset, Width, Limit int
}

var items = []item{{"numRings", "白色空间金环", "探索白色空间使用；已取得末日之翼时，50 枚可发动能力。", 0x80, 2, 50}, {"numTreasureChestGear.0", "黄色音乐钥匙", "用于开启白色空间黄色音乐收藏箱。", 0x8d, 1, 32}, {"numTreasureChestGear.1", "蓝色插画钥匙", "用于开启蓝色插画收藏箱。", 0x8e, 1, 54}, {"numTreasureChestGear.2", "绿色历程钥匙", "用于开启绿色夏特历程收藏箱。", 0x8f, 1, 10}}

type record struct {
	Grade int
	Score uint32
	Time  float64
}
type document struct {
	raw     []byte
	Shadow  bool
	Active  []int
	minimum [4]int
}

func interval(a, b int) []int {
	out := []int{}
	for i := a; i < b; i++ {
		out = append(out, i)
	}
	return out
}
func (d *document) indices(section string) []int {
	if section == "all" {
		return append(append(d.indices("main"), d.indices("challenge")...), d.indices("boss")...)
	}
	if d.Shadow {
		switch section {
		case "main":
			return interval(2, 26)
		case "challenge":
			return interval(40, 100)
		case "boss":
			return interval(26, 34)
		}
	} else {
		switch section {
		case "main":
			return interval(0, 18)
		case "challenge":
			return interval(27, 117)
		case "boss":
			return append(interval(20, 27), interval(117, 124)...)
		}
	}
	return nil
}
func (d *document) record(slot, index int) record {
	le := binary.LittleEndian
	if d.Shadow {
		number, wing := index/2, index%2
		o := 0xe0 + 0x44*number
		return record{4 - int(d.raw[o+0x2c+wing]), le.Uint32(d.raw[o+4+wing*4:]), float64(le.Uint32(d.raw[o+0x14+wing*12:])) / 100}
	}
	o := slot*slotStep + 0x284 + 0x120*index
	return record{int(le.Uint32(d.raw[o+0x14:])), le.Uint32(d.raw[o+4:]), float64(math.Float32frombits(le.Uint32(d.raw[o+8:])))}
}
func (d *document) item(i int) int {
	it := items[i]
	if it.Width == 2 {
		return int(binary.LittleEndian.Uint16(d.raw[it.Offset:]))
	}
	return int(d.raw[it.Offset])
}
func Parse(raw []byte) (*document, error) {
	le := binary.LittleEndian
	d := &document{raw: bytes.Clone(raw)}
	if len(raw) == SonicSize && bytes.Equal(raw[:16], []byte{'S', 'G', 'D', '1', 0x70, 0xa5, 0, 0, 0x80, 1, 0, 0, 0xb4, 1, 0, 0}) {
		for slot := 0; slot < 3; slot++ {
			base := slot * slotStep
			if le.Uint32(raw[base+0x20:]) != 17 {
				return nil, fmt.Errorf("Sonic 存档槽版本超出支持范围。")
			}
			stamp := raw[base+0x28 : base+0x30]
			if bytes.Equal(stamp, make([]byte, 8)) {
				continue
			}
			year, month := le.Uint16(stamp), le.Uint16(stamp[2:])
			if year < 2000 || year > 2100 || month < 1 || month > 12 || stamp[4] < 1 || stamp[4] > 31 || stamp[5] > 23 || stamp[6] > 59 || stamp[7] > 60 {
				return nil, fmt.Errorf("Sonic 存档槽时间字段无效。")
			}
			for _, i := range d.indices("all") {
				r := d.record(slot, i)
				if r.Grade < 0 || r.Grade > 4 || math.IsNaN(r.Time) || math.IsInf(r.Time, 0) || !(r.Time == -1 || r.Time >= 0) {
					return nil, fmt.Errorf("Sonic 关卡评级或通关记录结构异常。")
				}
			}
			d.Active = append(d.Active, slot)
		}
	} else if len(raw) == ShadowSize && bytes.Equal(raw[:6], []byte{'E', 'V', 'A', 'S', 0x85, 1}) && raw[7] < 4 && raw[0x18] < 3 {
		d.Shadow = true
		d.Active = []int{int(raw[0x18])}
		for number := 0; number < 50; number++ {
			o := 0xe0 + 0x44*number + 0x2c
			if raw[o] > 4 || raw[o+1] > 4 {
				return nil, fmt.Errorf("夏特战役关卡评级超出支持范围。")
			}
		}
		for i := range items {
			d.minimum[i] = d.item(i)
		}
	} else {
		return nil, fmt.Errorf("战役档长度、版本或槽号不匹配，请核对 CUSA44422 的同槽进度备份。")
	}
	if len(d.Active) == 0 {
		return nil, fmt.Errorf("Sonic 没有已建立的存档槽，请先在游戏中创建进度。")
	}
	return d, nil
}
func (d *document) Bytes() []byte       { return bytes.Clone(d.raw) }
func key(slot int, field string) string { return fmt.Sprintf("s%d-%s", slot+1, field) }
func parseKey(k string) (int, string, error) {
	parts := strings.SplitN(k, "-", 2)
	if len(parts) != 2 || len(parts[0]) != 2 || parts[0][0] != 's' || parts[0][1] < '1' || parts[0][1] > '3' {
		return 0, "", fmt.Errorf("存档槽编号无效。")
	}
	return int(parts[0][1] - '1'), parts[1], nil
}
func contains(a []int, b int) bool {
	for _, n := range a {
		if n == b {
			return true
		}
	}
	return false
}
func (d *document) Categories() []map[string]any {
	out := []map[string]any{}
	campaign := "索尼克 世代"
	sections := []string{"overview", "main", "challenge", "boss", "all", "trophies"}
	if d.Shadow {
		campaign = "夏特 世代"
		sections = append([]string{"overview", "inventory"}, sections[1:]...)
	}
	for _, s := range d.Active {
		for _, section := range sections {
			out = append(out, map[string]any{"id": key(s, section), "name": sectionNames[section], "group": campaign, "slot": fmt.Sprintf("槽 %d", s+1)})
		}
	}
	return out
}
func (d *document) pending(slot int) []int {
	groups := map[int][]int{}
	order := []int{}
	for _, i := range d.indices("main") {
		act := i
		if d.Shadow {
			act = i / 2
		}
		if _, ok := groups[act]; !ok {
			order = append(order, act)
			groups[act] = nil
		}
		if d.record(slot, i).Time > 0 {
			groups[act] = append(groups[act], i)
		}
	}
	out := []int{}
	for _, act := range order {
		a := groups[act]
		if len(a) == 0 {
			return nil
		}
		allBelow := true
		for _, i := range a {
			allBelow = allBelow && d.record(slot, i).Grade < 4
		}
		if allBelow {
			out = append(out, a[0])
		}
	}
	return out
}
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for _, slot := range d.Active {
		for _, section := range []string{"overview", "inventory", "main", "challenge", "boss", "all", "trophies"} {
			if !d.Shadow && section == "inventory" {
				continue
			}
			cid := key(slot, section)
			if section == "trophies" {
				guide := cat.SonicTrophies
				if d.Shadow {
					guide = cat.ShadowTrophies
				}
				for _, g := range guide {
					out = append(out, editorhost.Entry{ID: key(slot, "guide:"+g[0]), Category: cid, Title: g[1], Description: g[2]})
				}
				continue
			}
			if section == "overview" {
				for _, part := range []string{"main", "challenge", "boss"} {
					total, cleared, srank := len(d.indices(part)), 0, 0
					for _, i := range d.indices(part) {
						r := d.record(slot, i)
						if r.Time > 0 {
							cleared++
							if r.Grade == 4 {
								srank++
							}
						}
					}
					out = append(out, editorhost.Entry{ID: key(slot, "summary:"+part), Category: cid, Title: sectionNames[part], Description: fmt.Sprintf("已通关 %d/%d 条离线记录 · S 级 %d 条。分数、用时和未通关记录保持原值。", cleared, total, srank)})
				}
				if d.Shadow {
					out = append(out, editorhost.Entry{ID: key(slot, "sequence"), Category: cid, Title: "剧情节点", Description: []string{"新游戏", "末日之矛教学后", "最终头目前", "最终头目后"}[d.raw[7]]})
				}
				out = append(out, editorhost.Entry{ID: key(slot, "transfer"), Category: cid, Title: "传回与奖杯结算", Description: "保存后在对应 PS4 游戏版本继续。PS5 原生版首次启动可继承进度，奖杯需在游戏中按条件取得。"})
			}
			if d.Shadow && (section == "overview" || section == "inventory") {
				for i, it := range items {
					current := d.item(i)
					minimum := 0
					if i > 0 {
						minimum = d.minimum[i]
					}
					a := []map[string]any{}
					if i == 0 || minimum < it.Limit {
						a = append(a, map[string]any{"id": "quantity", "label": "设置数量", "mutates": true, "fields": []map[string]any{{"id": "value", "label": "数量", "type": "integer", "min": minimum, "max": it.Limit}}, "values": map[string]any{"value": min(current, it.Limit)}})
					}
					out = append(out, editorhost.Entry{ID: key(slot, "item:"+it.Key), Category: cid, Title: it.Label, Description: fmt.Sprintf("当前 %d · %s · %s", current, it.Purpose, it.Key), Actions: a})
				}
				out = append(out, editorhost.Entry{ID: key(slot, "rocket"), Category: cid, Title: "机械零部件 · 携带数量", Description: fmt.Sprintf("当前 %d；请在白色空间找齐并交给小欧与小秋。", d.raw[0x87])})
			}
			for _, i := range d.indices(section) {
				r := d.record(slot, i)
				if d.Shadow && r.Time <= 0 && (i%2 == 1 || d.record(slot, i+1).Time > 0) {
					continue
				}
				labels := cat.Sonic[strconv.Itoa(i)]
				if d.Shadow {
					labels = cat.Shadow[strconv.Itoa(i)]
				}
				grade := "未通关"
				a := []map[string]any{}
				if r.Time > 0 {
					grade = grades[r.Grade]
					opts := []map[string]any{}
					for _, g := range grades {
						opts = append(opts, map[string]any{"value": g, "label": g})
					}
					a = append(a, map[string]any{"id": "grade", "label": "修改评级", "mutates": true, "fields": []map[string]any{{"id": "value", "label": "离线评级", "type": "select", "options": opts}}, "values": map[string]any{"value": grade}})
				}
				status := "uncleared"
				if r.Time > 0 {
					status = "below-s"
					if r.Grade == 4 {
						status = "s"
					}
				}
				out = append(out, editorhost.Entry{ID: key(slot, fmt.Sprintf("r%d", i)), Category: cid, Title: labels[0], Description: fmt.Sprintf("评级 %s · %.3f 秒 · %d 分 · %s", grade, r.Time, r.Score, labels[1]), Actions: a, Tags: []string{status}})
			}
			presets := []string{}
			if section == "overview" {
				presets = []string{"main", "challenge", "boss", "all"}
			} else if section == "main" || section == "challenge" || section == "boss" || section == "all" {
				presets = []string{section}
			}
			if (section == "overview" || section == "main") && len(d.pending(slot)) > 1 {
				presets = append(presets, "near")
			}
			if d.Shadow && (section == "overview" || section == "inventory") {
				presets = append(presets, "boxes", "rings")
			}
			for _, p := range presets {
				out = append(out, editorhost.Entry{ID: "bulk:" + key(slot, p) + ":" + section, Category: cid, Title: presetNames[p], Description: "仅处理当前槽已有的离线进度；不改变分数和用时。", Actions: []map[string]any{{"id": p, "label": "应用预设", "mutates": true, "confirm": "执行「" + presetNames[p] + "」？可撤销。", "fields": []map[string]any{}, "values": map[string]any{}}}})
			}
		}
	}
	return out
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	for k, m := range changes {
		slot, f, e := parseKey(k)
		if e != nil || !contains(d.Active, slot) {
			return nil, fmt.Errorf("请选择当前进度档的有效存档槽。")
		}
		if len(m.Values) != 1 {
			return nil, fmt.Errorf("动作参数无效。")
		}
		if strings.HasPrefix(f, "r") {
			i, e := strconv.Atoi(f[1:])
			if e != nil || f != fmt.Sprintf("r%d", i) || !contains(d.indices("all"), i) || d.record(slot, i).Time <= 0 || m.Action != "grade" {
				return nil, fmt.Errorf("只可调整已通关的离线记录。")
			}
			v, ok := m.Values["value"].(string)
			grade := -1
			for j, g := range grades {
				if g == v {
					grade = j
				}
			}
			if !ok || grade < 0 {
				return nil, fmt.Errorf("请选择 D 至 S 的有效评级。")
			}
			if d.Shadow {
				raw[0xe0+0x44*(i/2)+0x2c+i%2] = byte(4 - grade)
			} else {
				binary.LittleEndian.PutUint32(raw[slot*slotStep+0x284+0x120*i+0x14:], uint32(grade))
			}
		} else {
			if !d.Shadow || !strings.HasPrefix(f, "item:") || m.Action != "quantity" {
				return nil, fmt.Errorf("当前战役没有该物品字段。")
			}
			index := -1
			for i, it := range items {
				if "item:"+it.Key == f {
					index = i
					break
				}
			}
			if index < 0 {
				return nil, fmt.Errorf("物品条目无效。")
			}
			it := items[index]
			low := 0
			if index > 0 {
				low = d.minimum[index]
			}
			v, ok := m.Values["value"].(float64)
			if !ok || math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < float64(low) || v > float64(it.Limit) {
				return nil, fmt.Errorf("数量超出范围，收藏品钥匙只能补充。")
			}
			if it.Width == 2 {
				binary.LittleEndian.PutUint16(raw[it.Offset:], uint16(v))
			} else {
				raw[it.Offset] = byte(v)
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
	var chosen *editorhost.Entry
	for _, entry := range c.Entries() {
		if entry.ID != row {
			continue
		}
		for _, a := range entry.Actions {
			if a["id"] == m.Action {
				copy := entry
				chosen = &copy
				break
			}
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("此记录没有对应的编辑动作。")
	}
	slot, _, e := parseKey(chosen.Category)
	if e != nil {
		return nil, e
	}
	for k := range draft {
		other, _, _ := parseKey(k)
		if other != slot {
			return nil, &editorhost.Error{Message: "请先保存或撤销另一个游戏槽的草稿。", Status: 409}
		}
	}
	updates := map[string]editorhost.Mutation{}
	if strings.HasPrefix(row, "bulk:") {
		if len(m.Values) != 0 {
			return nil, fmt.Errorf("预设无需输入参数。")
		}
		switch m.Action {
		case "boxes", "rings":
			for i, it := range items {
				if m.Action == "boxes" && i == 0 || m.Action == "rings" && i != 0 {
					continue
				}
				if c.item(i) < it.Limit {
					updates[key(slot, "item:"+it.Key)] = editorhost.Mutation{"quantity", map[string]any{"value": float64(it.Limit)}}
				}
			}
		case "near":
			pending := c.pending(slot)
			if len(pending) > 1 {
				for _, i := range pending[:len(pending)-1] {
					updates[key(slot, fmt.Sprintf("r%d", i))] = editorhost.Mutation{"grade", map[string]any{"value": "S"}}
				}
			}
		default:
			for _, i := range d.indices(m.Action) {
				if d.record(slot, i).Time > 0 {
					updates[key(slot, fmt.Sprintf("r%d", i))] = editorhost.Mutation{"grade", map[string]any{"value": "S"}}
				}
			}
		}
	} else {
		updates[row] = m
	}
	for k, v := range updates {
		single, e := d.Updated(map[string]editorhost.Mutation{k: v})
		if e != nil {
			return nil, e
		}
		if bytes.Equal(single.Bytes(), d.raw) {
			delete(draft, k)
		} else {
			draft[k] = v
		}
	}
	return draft, nil
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "sonic-generations-ps4-editor", Title: "索尼克×夏特 世代重启", Description: "编辑两个战役的已通关评级、夏特白色空间金环和收藏品钥匙。请关联单一进度镜像；实机读取待验证。", Directory: "SAVEDATA00", Filename: "gene_PS4.sav", Files: map[string]string{"SAVEDATA00": "gene_PS4.sav", "game0": "gamedata", "game1": "gamedata", "game2": "gamedata"}, Titles: []string{"CUSA44422"}, Limit: ShadowSize, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }, ValidateSlot: func(dir string, b []byte) error {
		d, e := Parse(b)
		if e != nil {
			return e
		}
		if dir == "SAVEDATA00" && !d.Shadow {
			return nil
		}
		if len(dir) == 5 && strings.HasPrefix(dir, "game") && d.Shadow && int(dir[4]-'0') == d.Active[0] {
			return nil
		}
		return fmt.Errorf("战役文件与同槽元数据中的游戏槽号不匹配。")
	}}
}

func (d *document) Filters(category string) []map[string]any {
	_, section, e := parseKey(category)
	if e != nil || len(d.indices(section)) == 0 {
		return []map[string]any{}
	}
	return []map[string]any{{"value": "below-s", "label": "已通关 · 未达 S"}, {"value": "s", "label": "S 级"}, {"value": "uncleared", "label": "未通关"}}
}
