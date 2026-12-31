package astro

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"xcsave/native-modules/editorhost"
)

//go:embed catalog.json
var catalogJSON []byte

type catalogGroup struct {
	Name    string
	Records []string
}
type counter struct {
	Group     string
	Threshold int
}
type batch struct {
	ID, Label string
	Groups    []string
}
type catalogData struct {
	Groups                                  []catalogGroup
	Labels, GroupNames                      map[string]string
	Categories                              [][3]string
	CategoryGroups                          map[string][]string
	CollectionFields                        map[string]string
	Batches                                 []json.RawMessage
	Counters                                map[string]json.RawMessage
	CounterOrder, CollectionOrder           []string
	ResetStages, ResetPrefix, ResetCounters map[string]string
	Guidance                                [][3]string
}

var cat = func() catalogData {
	var c catalogData
	if e := json.Unmarshal(catalogJSON, &c); e != nil {
		panic(e)
	}
	return c
}()

func batches() []batch {
	out := []batch{}
	for _, r := range cat.Batches {
		var a []json.RawMessage
		json.Unmarshal(r, &a)
		var b batch
		json.Unmarshal(a[0], &b.ID)
		json.Unmarshal(a[1], &b.Label)
		json.Unmarshal(a[2], &b.Groups)
		out = append(out, b)
	}
	return out
}
func counters() map[string]counter {
	out := map[string]counter{}
	for k, r := range cat.Counters {
		var a []json.RawMessage
		json.Unmarshal(r, &a)
		var c counter
		json.Unmarshal(a[0], &c.Group)
		json.Unmarshal(a[1], &c.Threshold)
		out[k] = c
	}
	return out
}

type document struct{ source *tree }

func Parse(raw []byte) (*document, error) {
	d, e := parseTree(raw)
	if e != nil {
		return nil, e
	}
	return &document{d}, nil
}
func (d *document) Bytes() []byte { return bytes.Clone(d.source.Raw) }
func label(key string) string {
	if v := cat.Labels[key]; v != "" {
		return v
	}
	return key
}
func groupName(key string) string {
	if v := cat.GroupNames[key]; v != "" {
		return v
	}
	return key
}
func id(path string) string {
	h := sha256.Sum256([]byte(path))
	return "r" + hex.EncodeToString(h[:12])
}
func collection(path string) bool {
	p := strings.Split(path, "/")
	return len(p) == 4 && cat.CollectionFields[p[1]] == p[3] && (p[1] != "TrophyItem" || !strings.HasSuffix(p[2], "End"))
}
func writable(path string) bool {
	p := strings.Split(path, "/")
	if len(p) < 2 || p[0] == "Common" {
		return false
	}
	if len(p) == 3 && p[1] == "Common" && p[2] == "NumCoin" {
		return true
	}
	if collection(path) {
		return true
	}
	if len(p) == 3 && p[1] == "UdsWorkaround" {
		_, ok := cat.Counters[p[2]]
		return ok
	}
	return false
}
func control(path, value, field string) (map[string]any, any) {
	p := strings.Split(path, "/")
	base := map[string]any{"id": field, "label": label(last(path))}
	if p[0] != "Common" && len(p) == 3 && p[1] == "Common" && p[2] == "NumCoin" && integer.MatchString(value) {
		v, e := strconv.ParseInt(value, 10, 64)
		if e == nil {
			base["type"] = "integer"
			base["min"] = 0
			base["max"] = max(int64(99999), min(v, int64(2147483647)))
			return base, v
		}
	}
	if p[0] != "Common" && collection(path) && (value == "true" || value == "false") {
		base["type"] = "boolean"
		return base, value == "true"
	}
	return nil, nil
}
func action(key, title string, fields []map[string]any, values map[string]any) map[string]any {
	if fields == nil {
		fields = []map[string]any{}
	}
	if values == nil {
		values = map[string]any{}
	}
	return map[string]any{"id": key, "label": title, "mutates": true, "fields": fields, "values": values}
}
func show(value string) string {
	switch value {
	case "true":
		return "是"
	case "false":
		return "否"
	case "":
		return "空"
	}
	return value
}
func scalar(path, value, category string) editorhost.Entry {
	f, v := control(path, value, "value")
	a := []map[string]any{}
	desc := path + " · 当前值 " + show(value)
	if f != nil {
		a = append(a, action("edit", "修改", []map[string]any{f}, map[string]any{"value": v}))
	} else {
		desc += " · 只读：游戏记录。"
	}
	return editorhost.Entry{ID: id(path), Category: category, Title: label(last(path)), Description: desc, Actions: a}
}
func (d *document) Categories() []map[string]any {
	out := []map[string]any{}
	for _, s := range d.source.Sections {
		for _, c := range cat.Categories {
			if s.Root == "Common" && c[0] != "all" {
				continue
			}
			slot := s.Root
			if s.Root != "Common" {
				slot = "游戏槽 " + strings.TrimPrefix(s.Root, "User")
			}
			out = append(out, map[string]any{"id": s.Root + "." + c[0], "name": c[1], "group": c[2], "slot": slot})
		}
	}
	return out
}
func has(a []string, b string) bool {
	for _, v := range a {
		if v == b {
			return true
		}
	}
	return false
}
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	values := d.source.Values
	for _, s := range d.source.Sections {
		root := s.Root
		for _, category := range cat.Categories {
			suffix := category[0]
			if root == "Common" && suffix != "all" {
				continue
			}
			cid := root + "." + suffix
			if suffix == "all" {
				for _, p := range d.source.Order {
					if strings.SplitN(p, "/", 2)[0] == root {
						out = append(out, scalar(p, values[p], cid))
					}
				}
				continue
			}
			if suffix == "guide" {
				for i, g := range cat.Guidance {
					out = append(out, editorhost.Entry{ID: fmt.Sprintf("%s-guide%d", root, i), Category: cid, Title: g[1], Description: g[2]})
				}
				continue
			}
			if suffix == "overview" {
				p := root + "/Common/NumCoin"
				out = append(out, scalar(p, values[p], cid))
				counts := map[string]int{}
				for p, v := range values {
					parts := strings.Split(p, "/")
					if parts[0] != root || len(parts) != 4 || v != "true" {
						continue
					}
					if parts[1] == "Bot" && parts[3] == "IsRescued" || parts[1] == "Blueprint" && parts[3] == "IsGot" || parts[1] == "Level" && parts[3] == "IsCleared" || parts[1] == "ShipPiece" && parts[3] == "IsFixed" || parts[1] == "TrophyItem" && parts[3] == "IsGot" {
						counts[parts[1]]++
					}
				}
				out = append(out, editorhost.Entry{ID: root + "-summary", Category: cid, Title: "收集与剧情进度", Description: fmt.Sprintf("救援 %d 台 · 拼图 %d/120 · 奖杯道具 %d/15 · 已通过 %d 关 · 已修好飞船部件 %d/5。现场动作与升级由游戏结算。", counts["Bot"], counts["Blueprint"], counts["TrophyItem"], counts["Level"], counts["ShipPiece"])})
			} else {
				groups := cat.CategoryGroups[suffix]
				recordFields := map[string][]string{}
				order := []string{}
				for _, p := range d.source.Order {
					parts := strings.Split(p, "/")
					if len(parts) < 3 || parts[0] != root || !has(groups, parts[1]) {
						continue
					}
					if len(parts) == 4 {
						key := strings.Join(parts[:3], "/")
						if _, ok := recordFields[key]; !ok {
							order = append(order, key)
						}
						recordFields[key] = append(recordFields[key], p)
					} else if len(parts) == 3 {
						out = append(out, scalar(p, values[p], cid))
					}
				}
				for _, key := range order {
					paths := recordFields[key]
					parts := strings.Split(key, "/")
					fields := []map[string]any{}
					initial := map[string]any{}
					props := []map[string]any{}
					summary := []string{}
					for i, p := range paths {
						f, v := control(p, values[p], fmt.Sprintf("v%d", i))
						props = append(props, map[string]any{"label": label(last(p)), "value": show(values[p])})
						summary = append(summary, label(last(p))+" "+show(values[p]))
						if f != nil {
							fields = append(fields, f)
							initial[fmt.Sprintf("v%d", i)] = v
						}
					}
					a := []map[string]any{}
					if len(fields) > 0 {
						a = append(a, action("editRecord", "修改记录", fields, initial))
					}
					out = append(out, editorhost.Entry{ID: id(key), Category: cid, Title: groupName(parts[1]) + " · " + label(parts[2]), Description: key + " · " + strings.Join(summary, "；"), Properties: props, Actions: a})
				}
			}
			if suffix == "overview" {
				for _, a := range []struct{ ID, Label string }{{"collectBundle", "补齐收集品与金币"}, {"coins", "金币补至 99,999"}} {
					out = append(out, bulkRow(root, cid, a.ID, a.Label))
				}
				for _, b := range batches() {
					out = append(out, bulkRow(root, cid, b.ID, b.Label))
				}
			}
			if suffix != "overview" {
				for _, b := range batches() {
					if suffix == "collection" && b.ID == "collect" || suffix == "gear" && b.ID == "gear" || suffix == "trophy" && b.ID == "trophyItems" {
						out = append(out, bulkRow(root, cid, b.ID, b.Label))
					}
				}
			}
			if groups := cat.CategoryGroups[suffix]; len(groups) > 0 {
				for _, g := range cat.Groups {
					primary := cat.CollectionFields[g.Name]
					if !has(groups, g.Name) || primary == "" {
						continue
					}
					for _, record := range g.Records {
						path := root + "/" + g.Name + "/" + record + "/" + primary
						if !collection(path) {
							continue
						}
						if _, ok := values[path]; !ok {
							a := action("add", "补入该记录", nil, nil)
							a["confirm"] = "补入此已知编号及其收集状态；可撤销。"
							out = append(out, editorhost.Entry{ID: "add:" + path, Category: cid, Title: groupName(g.Name) + " · " + label(record), Description: path + " · 尚未登记的目录记录。", Actions: []map[string]any{a}})
						}
					}
				}
			}
			if suffix == "trophy" {
				for _, key := range []string{"ravens", "relics", "butterfly"} {
					offered := false
					for p, v := range values {
						parts := strings.Split(p, "/")
						if len(parts) == 4 && parts[0] == root && parts[1] == "TrophyItem" && strings.HasPrefix(parts[2], cat.ResetPrefix[key]) && v == "true" {
							offered = true
							break
						}
					}
					if offered {
						out = append(out, bulkRow(root, cid, key, cat.ResetStages[key]))
					}
				}
			}
		}
	}
	return out
}
func bulkRow(root, cid, key, title string) editorhost.Entry {
	a := action(key, "应用预设", nil, nil)
	a["confirm"] = "对当前游戏槽执行「" + title + "」。保留备份，可撤销。"
	return editorhost.Entry{ID: "bulk:" + root + ":" + key + ":" + cid, Category: cid, Title: title, Description: "只修改当前游戏槽已知的金币、收集状态及对应计数。", Actions: []map[string]any{a}}
}
func validateChange(path, value string) bool {
	if !writable(path) {
		return false
	}
	p := strings.Split(path, "/")
	if collection(path) {
		return value == "true" || value == "false"
	}
	if !integer.MatchString(value) {
		return false
	}
	v, e := strconv.ParseInt(value, 10, 64)
	return e == nil && v >= 0 && (p[1] == "UdsWorkaround" || v <= math.MaxInt64)
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	if len(changes) == 0 {
		return Parse(d.source.Raw)
	}
	m, ok := changes["plan"]
	if !ok || len(changes) != 1 || m.Action != "fields" || len(m.Values) != 1 {
		return nil, fmt.Errorf("进度修改无效。")
	}
	edits, ok := m.Values["changes"].([]edit)
	if !ok {
		return nil, fmt.Errorf("进度修改无效。")
	}
	seen := map[string]bool{}
	for _, c := range edits {
		if seen[c.Path] || !validateChange(c.Path, c.Value) {
			return nil, fmt.Errorf("该动作超出金币或收集品的写入范围。")
		}
		seen[c.Path] = true
	}
	raw, e := d.source.encode(edits)
	if e != nil {
		return nil, e
	}
	return Parse(raw)
}
func (d *document) complete(root string, groups []string, values map[string]string) ([]edit, error) {
	out := []edit{}
	for _, name := range groups {
		var g catalogGroup
		for _, known := range cat.Groups {
			if known.Name == name {
				g = known
				break
			}
		}
		for _, record := range g.Records {
			path := root + "/" + g.Name + "/" + record + "/" + cat.CollectionFields[g.Name]
			if !collection(path) {
				continue
			}
			if v, ok := values[path]; ok && v != "true" && v != "false" {
				return nil, fmt.Errorf("目标记录的当前数据类型不同。")
			}
			out = append(out, edit{path, "true"})
		}
	}
	for _, key := range cat.CounterOrder {
		c := counters()[key]
		if !has(groups, c.Group) {
			continue
		}
		p := root + "/UdsWorkaround/" + key
		v := values[p]
		if v == "" {
			v = "0"
		}
		if strings.HasPrefix(v, "-") || !integer.MatchString(v) {
			continue
		}
		n, e := strconv.ParseInt(v, 10, 64)
		if e != nil {
			continue
		}
		out = append(out, edit{p, strconv.FormatInt(max(n, int64(c.Threshold)), 10)})
	}
	return out, nil
}
func (d *document) bulk(key, root string, values map[string]string) ([]edit, error) {
	coin := root + "/Common/NumCoin"
	if key == "coins" || key == "collectBundle" {
		n, e := strconv.ParseInt(values[coin], 10, 64)
		if e != nil {
			return nil, fmt.Errorf("金币值超出可编辑范围。")
		}
		out := []edit{{coin, strconv.FormatInt(max(n, 99999), 10)}}
		if key == "coins" {
			return out, nil
		}
		more, e := d.complete(root, cat.CollectionOrder, values)
		return append(out, more...), e
	}
	for _, b := range batches() {
		if b.ID == key {
			return d.complete(root, b.Groups, values)
		}
	}
	prefix := cat.ResetPrefix[key]
	if prefix != "" {
		out := []edit{}
		for _, g := range cat.Groups {
			if g.Name != "TrophyItem" {
				continue
			}
			for _, record := range g.Records {
				p := root + "/TrophyItem/" + record + "/IsGot"
				if _, ok := values[p]; ok && strings.HasPrefix(record, prefix) {
					out = append(out, edit{p, "false"})
				}
			}
		}
		if c := cat.ResetCounters[key]; c != "" {
			p := root + "/UdsWorkaround/" + c
			if _, ok := values[p]; ok {
				out = append(out, edit{p, "0"})
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("动作无效。")
}
func typed(f map[string]any, v any) (string, error) {
	switch f["type"] {
	case "boolean":
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b), nil
		}
	case "integer":
		if n, ok := v.(float64); ok && !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n && n >= 0 && n <= float64(f["max"].(int64)) {
			return strconv.FormatInt(int64(n), 10), nil
		}
	}
	return "", fmt.Errorf("字段类型或取值不正确，请使用页面列出的范围。")
}
func (d *document) Plan(draft map[string]editorhost.Mutation, row string, m editorhost.Mutation) (map[string]editorhost.Mutation, error) {
	current, e := d.Updated(draft)
	if e != nil {
		return nil, e
	}
	c := current.(*document)
	var chosen *editorhost.Entry
	var chosenAction map[string]any
	for _, r := range c.Entries() {
		if r.ID != row {
			continue
		}
		for _, a := range r.Actions {
			if a["id"] == m.Action {
				copy := r
				chosen = &copy
				chosenAction = a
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
	fields := chosenAction["fields"].([]map[string]any)
	if len(m.Values) != len(fields) {
		return nil, fmt.Errorf("提交参数与动作不匹配。")
	}
	root := strings.SplitN(chosen.Category, ".", 2)[0]
	updates := []edit{}
	switch m.Action {
	case "edit", "editRecord":
		bindings := map[string]string{}
		for _, p := range c.source.Order {
			if m.Action == "edit" && id(p) == row {
				bindings["value"] = p
			}
			if m.Action == "editRecord" && id(parent(p)) == row {
				key := fmt.Sprintf("v%d", len(bindings))
				bindings[key] = p
			}
		}
		for _, f := range fields {
			key := f["id"].(string)
			v, e := typed(f, m.Values[key])
			if e != nil {
				return nil, e
			}
			path := bindings[key]
			if path == "" {
				return nil, fmt.Errorf("记录字段映射已变化。")
			}
			updates = append(updates, edit{path, v})
		}
	case "add":
		path := strings.TrimPrefix(row, "add:")
		if path == row {
			return nil, fmt.Errorf("目录记录无效。")
		}
		updates = []edit{{path, "true"}}
	default:
		updates, e = c.bulk(m.Action, root, c.source.Values)
		if e != nil {
			return nil, e
		}
	}
	previous := []edit{}
	if p, ok := draft["plan"]; ok {
		previous = append(previous, p.Values["changes"].([]edit)...)
	}
	indices := map[string]int{}
	for i, c := range previous {
		indices[c.Path] = i
	}
	for _, u := range updates {
		if strings.SplitN(u.Path, "/", 2)[0] != root || !validateChange(u.Path, u.Value) {
			return nil, fmt.Errorf("该动作超出当前游戏槽的写入范围。")
		}
		if i, ok := indices[u.Path]; ok {
			previous[i] = u
		} else {
			indices[u.Path] = len(previous)
			previous = append(previous, u)
		}
	}
	next := []edit{}
	for _, u := range previous {
		if v, ok := d.source.Values[u.Path]; !ok || v != u.Value {
			next = append(next, u)
		}
	}
	if len(next) == 0 {
		return map[string]editorhost.Mutation{}, nil
	}
	return map[string]editorhost.Mutation{"plan": {Action: "fields", Values: map[string]any{"changes": next}}}, nil
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "astro-bot-editor", Title: "宇宙机器人 存档编辑器", Description: "编辑金币与已知收集记录，保留其他进度。目录补录已改为可搜索分页条目。请关联单一镜像；实机读取待验证。", Directory: "sce_sdmemory", DirectoryPattern: "^.*$", Filename: "memory.dat", Titles: []string{"PPSA21564", "PPSA21567"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }}
}
