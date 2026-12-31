package tsushima

import (
	"fmt"
	"math"
	"strings"
	"xcsave/native-modules/editorhost"
)

var groupNames = map[string]string{"supplies": "物资库存", "ammo": "弹药库存", "gear": "武器与铠甲", "banners": "战旗", "artifacts": "蒙古文物", "records": "文献", "crickets": "鸣虫", "saddles": "马鞍", "vanity": "具名外观", "travel": "快速旅行"}

func (d *document) Categories() []map[string]any {
	out := []map[string]any{{"id": "overview", "name": "概览", "group": "故事模式"}}
	for _, g := range []string{"supplies", "ammo", "gear", "banners", "artifacts", "records", "crickets", "saddles", "vanity", "travel"} {
		for _, f := range d.fields {
			if f.Group == g {
				out = append(out, map[string]any{"id": g, "name": groupNames[g], "group": "故事模式"})
				break
			}
		}
	}
	out = append(out, map[string]any{"id": "all", "name": "全部记录", "group": "字典"}, map[string]any{"id": "trophies", "name": "游戏内补杯", "group": "指引"})
	return out
}
func command(id, label string, fields []map[string]any, values map[string]any) map[string]any {
	if fields == nil {
		fields = []map[string]any{}
	}
	if values == nil {
		values = map[string]any{}
	}
	return map[string]any{"id": id, "label": label, "mutates": true, "fields": fields, "values": values}
}
func (d *document) huntAvailable(group string) bool {
	h, ok := cat.Hunts[group]
	if !ok {
		return false
	}
	reached, pending := 0, 0
	for _, f := range d.fields {
		if f.Group != group {
			continue
		}
		if f.Value == 2 {
			reached++
		} else if f.Value == 1 {
			pending++
		}
	}
	return 0 < h.Target-reached && h.Target-reached < pending
}
func (d *document) fieldEntry(f field, category string) editorhost.Entry {
	a := []map[string]any{}
	if f.Offset >= 0 {
		if f.Group == "supplies" || f.Group == "ammo" {
			a = append(a, command("edit", "修改数量", []map[string]any{{"id": "value", "label": "数量", "type": "integer", "min": 0, "max": f.Maximum}}, map[string]any{"value": f.Value}))
		} else if f.Group == "gear" && f.Value < f.Maximum {
			a = append(a, command("upgrade", fmt.Sprintf("推进至 %d 阶", f.Maximum), nil, nil))
		} else if f.Group != "gear" && f.Value == 1 {
			a = append(a, command("collect", "登记为已完成", nil, nil))
			if d.huntAvailable(f.Group) {
				a = append(a, command("reserve", "留到游戏里拾取", nil, nil))
			}
		}
	}
	desc := fmt.Sprintf("%s · %s · 当前 %d。%s %s %s", f.Key, f.English, f.Value, f.Note, f.Condition, f.Trophy)
	return editorhost.Entry{ID: f.Key, Category: category, Title: f.Label, Description: desc, Actions: a}
}

var presetNames = map[string]string{"prepare": "准备物资与收藏阈值", "resources": "补足常用物资", "thresholds": "收藏进度差一次拾取", "katana": "准备太刀升级材料", "standoff": "准备境井铠甲材料", "dyes": "补充染料商用鲜花", "refillAmmo": "补足已取得的弹药", "allCollect": "登记本类可识别收藏"}

func bulk(category, key, label string) editorhost.Entry {
	a := command(key, "应用预设", nil, nil)
	a["confirm"] = "执行「" + label + "」？保留原始备份，可撤销。"
	return editorhost.Entry{ID: "bulk:" + category + ":" + key, Category: category, Title: label, Description: "只处理当前故事模式已识别记录，奖杯条件仍需在游戏中结算。", Actions: []map[string]any{a}}
}
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for _, category := range d.Categories() {
		cid := category["id"].(string)
		if cid == "trophies" {
			for _, g := range []string{"records", "artifacts", "crickets"} {
				h := cat.Hunts[g]
				reached := 0
				for _, f := range d.fields {
					if f.Group == g && f.Value == 2 {
						reached++
					}
				}
				a := []map[string]any{}
				if d.huntAvailable(g) {
					a = append(a, command("near."+g, fmt.Sprintf("补至 %d", h.Target), nil, nil))
				}
				out = append(out, editorhost.Entry{ID: "hunt:" + g, Category: cid, Title: h.Trophy, Description: fmt.Sprintf("%s · 已记录 %d 件。%s", h.English, reached, h.NextStep), Actions: a})
			}
			for _, s := range cat.TrophySteps {
				a := []map[string]any{}
				if s[4] != "" {
					a = append(a, command(s[0], s[4], nil, nil))
				}
				out = append(out, editorhost.Entry{ID: "step:" + s[0], Category: cid, Title: s[1], Description: s[2] + " · " + s[3], Actions: a})
			}
			continue
		}
		for _, key := range d.order {
			f := d.fields[key]
			selected := cid == "all" || cid == f.Group || cid == "overview" && f.Group == "supplies"
			if selected {
				out = append(out, d.fieldEntry(f, cid))
			}
		}
		presets := []string{}
		switch cid {
		case "overview", "all":
			presets = []string{"prepare", "resources", "thresholds", "katana", "standoff", "dyes"}
		case "supplies":
			presets = []string{"resources", "katana", "standoff", "dyes"}
		case "ammo":
			presets = []string{"refillAmmo"}
		case "banners", "artifacts", "records", "crickets", "saddles", "vanity", "travel":
			presets = []string{"allCollect"}
		}
		for _, p := range presets {
			out = append(out, bulk(cid, p, presetNames[p]))
		}
	}
	return out
}
func (d *document) presets(id, category, row string) map[string]uint32 {
	updates := map[string]uint32{}
	targets := map[string]uint32{}
	switch id {
	case "prepare", "resources":
		for _, key := range cat.ResourceOrder {
			if key != "NGPFlowers" {
				targets[key] = cat.Resources[key].Target
			}
		}
	case "katana":
		targets = cat.Katana
	case "standoff":
		targets = cat.SakaiArmor
	case "dyes":
		targets = map[string]uint32{"Flowers": 50}
	case "refillAmmo":
		for k, f := range d.fields {
			if f.Group == "ammo" {
				targets[k] = f.Maximum
			}
		}
	}
	for k, v := range targets {
		f, ok := d.fields[k]
		if ok && f.Offset >= 0 && f.Value < v {
			updates[k] = v
		}
	}
	collectTargets := map[string]int{}
	switch {
	case id == "prepare" || id == "thresholds":
		for k, h := range cat.Hunts {
			collectTargets[k] = h.Target
		}
	case id == "allCollect":
		collectTargets[category] = len(d.fields)
	case id == "reserve":
		if f, ok := d.fields[row]; ok {
			collectTargets[f.Group] = cat.Hunts[f.Group].Target
		}
	case strings.HasPrefix(id, "near."):
		g := strings.TrimPrefix(id, "near.")
		collectTargets[g] = cat.Hunts[g].Target
	}
	for group, target := range collectTargets {
		reached := 0
		pending := []string{}
		for _, key := range d.order {
			f := d.fields[key]
			if f.Group != group {
				continue
			}
			if f.Value == 2 {
				reached++
			}
			if f.Offset >= 0 && f.Value == 1 && f.Key != row {
				pending = append(pending, f.Key)
			}
		}
		capacity := len(pending)
		if id != "allCollect" && id != "reserve" {
			capacity = max(0, capacity-1)
		}
		n := min(capacity, max(0, target-reached))
		for _, key := range pending[:n] {
			updates[key] = 2
		}
	}
	return updates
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
		return nil, fmt.Errorf("当前记录没有这项操作。")
	}
	updates := map[string]uint32{}
	switch m.Action {
	case "edit":
		v, ok := m.Values["value"].(float64)
		if !ok || len(m.Values) != 1 || math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < 0 || v > math.MaxUint32 {
			return nil, fmt.Errorf("请输入整数数量。")
		}
		updates[row] = uint32(v)
	case "collect":
		if len(m.Values) != 0 {
			return nil, fmt.Errorf("状态操作无需输入。")
		}
		updates[row] = 2
	case "upgrade":
		if len(m.Values) != 0 {
			return nil, fmt.Errorf("升级操作无需输入。")
		}
		updates[row] = d.fields[row].Maximum
	default:
		if len(m.Values) != 0 {
			return nil, fmt.Errorf("预设无需输入。")
		}
		updates = c.presets(m.Action, chosen.Category, row)
	}
	for key, v := range updates {
		if f, ok := d.fields[key]; !ok || f.Offset < 0 {
			return nil, fmt.Errorf("该记录目前无法修改。")
		}
		if v == d.fields[key].Value {
			delete(draft, key)
		} else {
			draft[key] = editorhost.Mutation{Action: "value", Values: map[string]any{"value": v}}
		}
	}
	if _, e = d.Updated(draft); e != nil {
		return nil, e
	}
	return draft, nil
}
func (d *document) Filters(category string) []map[string]any {
	if category != "all" {
		return []map[string]any{}
	}
	return []map[string]any{{"value": "editable", "label": "可编辑"}, {"value": "readonly", "label": "只读"}}
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "tsushima-save-editor", Title: "对马岛之魂 存档编辑器", Description: "编辑受支持故事模式的物资、装备、收藏和旅行点。PS4/PS5 文件版本须与同槽游戏编号一致；请关联单一镜像，实机读取待验证。", Directory: "sce_sdmemory", DirectoryPattern: "^.*$", Filename: "dis.dat", Titles: []string{"CUSA11456", "PPSA02225"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }}
}
