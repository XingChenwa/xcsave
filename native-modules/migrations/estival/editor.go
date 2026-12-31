package estival

import (
	"fmt"
	"xcsave/native-modules/editorhost"
)

type document struct{ game *GameData }

func (d document) Bytes() []byte { return d.game.Bytes() }
func (d document) Entries() []editorhost.Entry {
	out := []editorhost.Entry{}
	for i, r := range d.game.records {
		actions := []map[string]any{}
		if r != (Record{99999999, 49}) {
			actions = append(actions, map[string]any{"id": "max", "label": "升至 50 级", "mutates": true, "fields": []any{}, "values": map[string]any{}})
		}
		if r != (Record{}) {
			actions = append(actions, map[string]any{"id": "reset", "label": "重置至 1 级", "confirm": "将这条角色记录重置为 1 级和 0 经验？", "mutates": true, "fields": []any{}, "values": map[string]any{}})
		}
		out = append(out, editorhost.Entry{ID: fmt.Sprintf("rank%02d", i+1), Category: "growth", Title: fmt.Sprintf("角色记录 %02d", i+1), Description: fmt.Sprintf("当前等级 %d，经验 %d。", r.Level+1, r.XP), Actions: actions})
	}
	return out
}
func (d document) Updated(changes map[string]editorhost.Mutation) (editorhost.Document, error) {
	actions := map[string]string{}
	for key, a := range changes {
		if len(a.Values) != 0 {
			return nil, fmt.Errorf("该成长操作无需输入数值")
		}
		actions[key] = a.Action
	}
	g, e := d.game.Updated(actions)
	if e != nil {
		return nil, e
	}
	return document{g}, nil
}
func Spec() editorhost.Spec {
	return editorhost.Spec{ID: "senran-kagura-estival-growth-editor", Title: "闪乱神乐 Estival Versus · 角色成长编辑器", Description: "实验版。同步调整离线角色记录的等级和经验。PS4 实机读取待验证。", Directory: "savedata000", Filename: "savedata.dat", Titles: []string{"CUSA03235", "CUSA03464"}, Limit: Size, Parse: func(b []byte) (editorhost.Document, error) {
		g, e := Parse(b)
		if e != nil {
			return nil, e
		}
		return document{g}, nil
	}, Categories: []map[string]any{{"id": "growth", "name": "角色成长", "group": "战斗成长", "slot": "savedata000"}}}
}
