package sackboy

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"xcsave/native-modules/editorhost"
)

//go:embed targets.json
var targetsJSON []byte

type targetData struct {
	Numeric map[string]json.RawMessage
	Events  map[string][2]string
}

var targets = func() targetData {
	var d targetData
	if e := json.Unmarshal(targetsJSON, &d); e != nil {
		panic(e)
	}
	return d
}()

type field struct {
	Group               string
	Path                []string
	Kind, Title, Detail string
	Minimum, Maximum    int64
	Entry               gvasEntry
}
type document struct {
	raw    []byte
	fields map[string]field
	order  []string
}

func Parse(raw []byte) (*document, error) {
	s, e := parseGVAS(raw)
	if e != nil {
		return nil, e
	}
	version, ok := s.Entries["Data\x00Version"]
	if !ok || s.Role != "game" || version.Kind != "i" || version.Value != int64(1) {
		return nil, fmt.Errorf("请选择本作存档版本 1 的 General 游戏进度文件。")
	}
	d := &document{raw: bytes.Clone(raw), fields: map[string]field{}}
	add := func(key string, f field) error {
		entry, ok := s.Entries[pathKey(f.Path)]
		if !ok {
			return nil
		}
		if entry.Kind != f.Kind || entry.End-entry.Start != width(f.Kind) {
			return fmt.Errorf("%s的字段类型与已知格式不一致。", f.Title)
		}
		if _, ok := d.fields[key]; ok {
			return fmt.Errorf("出现重复的可编辑字段。")
		}
		f.Entry = entry
		d.fields[key] = f
		d.order = append(d.order, key)
		return nil
	}
	for _, f := range []field{
		{Group: "wallet", Path: []string{"Data", "CollectabellSaveData", "CollectabellsStored"}, Kind: "i", Title: "当前铃铛", Detail: "服装商店可用铃铛余额。", Maximum: 9999999},
		{Group: "wallet", Path: []string{"Data", "CollectabellSaveData", "TotalCollectabellsCollected"}, Kind: "i", Title: "累计铃铛", Detail: "存档中的累计收集数量。", Maximum: 9999999},
		{Group: "progress", Path: []string{"Data", "PersistentPlayerData", "HostReplicatedData", "bIsCostumeShopLocked"}, Kind: "bool", Title: "锁定服装店", Detail: "开启表示服装店处于锁定状态。", Maximum: 1},
		{Group: "progress", Path: []string{"Data", "PersistentPlayerData", "HostReplicatedData", "bIsKnittedKnightTrialLocked"}, Kind: "bool", Title: "锁定编织骑士试炼", Detail: "开启表示试炼处于锁定状态。", Maximum: 1},
	} {
		if e := add(f.Path[len(f.Path)-1], f); e != nil {
			return nil, e
		}
	}
	found := map[string]bool{}
	for _, key := range s.Order {
		record := s.Entries[key]
		p := record.Path
		if len(p) != 5 || pathKey(p[:3]) != "Data\x00AchievementLoadSaveData\x00AchievementActionCountMap" || p[4] != "Key" {
			continue
		}
		name, ok := record.Value.(string)
		if record.Kind != "name" || !ok || found[name] {
			return nil, fmt.Errorf("存档动作统计包含无效或重复键。")
		}
		found[name] = true
		valuePath := child(p[:4], "Value")
		if raw, ok := targets.Numeric[name]; ok {
			var t []json.RawMessage
			json.Unmarshal(raw, &t)
			var title, award, unit string
			var goal int64
			json.Unmarshal(t[0], &title)
			json.Unmarshal(t[1], &award)
			json.Unmarshal(t[2], &goal)
			json.Unmarshal(t[3], &unit)
			if e := add(name, field{Group: "counters", Path: valuePath, Kind: "i", Title: title, Detail: fmt.Sprintf("%s 的离线动作计数，目标 %d %s。", award, goal, unit), Maximum: goal}); e != nil {
				return nil, e
			}
		} else if t, ok := targets.Events[name]; ok && t[1] != "" {
			if e := add(name, field{Group: "events", Path: valuePath, Kind: "i", Title: t[0], Detail: t[1] + " 对应的离线事件计数。", Maximum: 1}); e != nil {
				return nil, e
			}
		}
	}
	if _, ok := d.fields["CollectabellsStored"]; !ok {
		return nil, fmt.Errorf("General 缺少必需的铃铛字段。")
	}
	if _, ok := d.fields["TotalCollectabellsCollected"]; !ok {
		return nil, fmt.Errorf("General 缺少必需的累计铃铛字段。")
	}
	return d, nil
}
func (d *document) Bytes() []byte { return bytes.Clone(d.raw) }
func (d *document) Categories() []map[string]any {
	out := []map[string]any{}
	for _, c := range [][2]string{{"wallet", "商店货币"}, {"progress", "进度与游玩统计"}, {"counters", "奖杯动作累计"}, {"events", "奖杯事件记录"}} {
		for _, f := range d.fields {
			if f.Group == c[0] {
				out = append(out, map[string]any{"id": c[0], "name": c[1], "group": "游戏进度", "slot": "General"})
				break
			}
		}
	}
	return out
}
func (d *document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for _, key := range d.order {
		f := d.fields[key]
		control := map[string]any{"id": "value", "label": f.Title, "type": "integer", "min": f.Minimum, "max": f.Maximum}
		var initial any
		shown, scope := "", ""
		if f.Kind == "bool" {
			control["type"] = "boolean"
			delete(control, "min")
			delete(control, "max")
			v := f.Entry.Value.(bool)
			initial = v
			shown = "关闭"
			if v {
				shown = "开启"
			}
			scope = "开启 / 关闭"
		} else {
			v := f.Entry.Value.(int64)
			initial = min(f.Maximum, max(f.Minimum, v))
			shown = fmt.Sprint(v)
			scope = fmt.Sprintf("%d–%d", f.Minimum, f.Maximum)
		}
		out = append(out, editorhost.Entry{ID: key, Category: f.Group, Title: f.Title, Description: f.Detail, Properties: []map[string]any{{"label": "当前值", "value": shown}, {"label": "可用范围", "value": scope}}, Actions: []map[string]any{{"id": "set", "label": "修改", "mutates": true, "fields": []map[string]any{control}, "values": map[string]any{"value": initial}}}})
	}
	return out
}
func (d *document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	raw := bytes.Clone(d.raw)
	keys := []string{}
	for k := range changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		m := changes[key]
		f, ok := d.fields[key]
		if !ok || m.Action != "set" || len(m.Values) != 1 {
			return nil, fmt.Errorf("该字段或编辑动作无效。")
		}
		v := m.Values["value"]
		if f.Kind == "bool" {
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("请使用布尔开关。")
			}
			raw[f.Entry.Start] = 0
			if b {
				raw[f.Entry.Start] = 1
			}
		} else {
			n, ok := v.(float64)
			if !ok || math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < float64(f.Minimum) || n > float64(f.Maximum) {
				return nil, fmt.Errorf("请输入当前字段显示范围内的整数。")
			}
			binary.LittleEndian.PutUint32(raw[f.Entry.Start:f.Entry.End], uint32(int32(n)))
		}
	}
	out, e := Parse(raw)
	if e != nil {
		return nil, e
	}
	for key, m := range changes {
		f := out.fields[key]
		if f.Kind == "bool" {
			if f.Entry.Value != m.Values["value"] {
				return nil, fmt.Errorf("暂存字段回读失败。")
			}
		} else if float64(f.Entry.Value.(int64)) != m.Values["value"] {
			return nil, fmt.Errorf("暂存字段回读失败。")
		}
	}
	return out, nil
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "sackboy-big-adventure-editor", Title: "麻布仔大冒险 存档编辑器（实验版）", Description: "编辑商店铃铛、已知进度开关和离线动作计数。请关联单一 General 镜像；实机读取待验证。", Directory: "SaveGame", Filename: "General", Titles: []string{"PPSA01288"}, Limit: MaxFile, Parse: func(b []byte) (editorhost.Document, error) { return Parse(b) }}
}
