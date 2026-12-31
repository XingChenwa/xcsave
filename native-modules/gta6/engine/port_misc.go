package xcengine

// Misc sections: completion, presets, compare, search, gamedb. Ported from
// legacy-src/lib/src/game_progress.dart and game_editor.dart. Completion
// helpers live in port_misc_progress.go.

import (
	"fmt"
	"sort"
	"strings"
)

func (ed *editor) viewCompletion(_ string, _ map[string]string) ([]map[string]any, []map[string]any, error) {
	report, err := ed.miscCompletionReport()
	if err != nil {
		return nil, nil, err
	}
	entries, err := ed.miscStatEntries()
	if err != nil {
		return nil, nil, err
	}
	var cached any
	if overall := miscStatAt(entries, "TotalProgressMade", int64(0), miscHashStory000); overall != nil {
		cached = overall["value"]
	}
	projected := ed.miscProjected(report)
	cachedText := "—"
	if cached != nil {
		cachedText = miscDartString(cached)
	}
	rows := make([]map[string]any, 0, len(report)+1)
	rows = append(rows, ed.data.row(
		ed.data.translated("保存的完成度 / 计算完成度", "Recorded / calculated completion"),
		fmt.Sprintf("%s / %s", cachedText, miscDartString(projected)),
		rowOptions{},
	))
	for _, row := range report {
		valueText := "—"
		if row.Value != nil {
			valueText = miscDartString(row.Value)
		}
		percentText := "—"
		if row.Percent != nil {
			percentText = miscDartString(*row.Percent)
		}
		subtitle := fmt.Sprintf("%s / %s · %s%%", valueText, miscDartString(row.Target), percentText)
		actions := []map[string]any{}
		if row.Editable {
			value := int64(0)
			if n, ok := asInt(row.Value); ok {
				value = n
			}
			actions = append(actions, ed.data.action(
				"completion_set",
				ed.data.translated("保存", "Save"),
				map[string]any{"key": row.Key},
				[]map[string]any{
					ed.data.editField("value", ed.data.translated("记录进度", "Recorded progress"), value, withRange(int64(0), row.Target)),
				},
				true,
			))
		}
		rows = append(rows, ed.data.row(
			row.Label,
			subtitle,
			rowOptions{actions: actions, category: row.Group, hasCategory: true},
		))
	}
	tools := []map[string]any{
		ed.data.action("checklist", ed.data.translated("完成度检查表目标值", "Apply checklist target values"), nil, nil, true),
		ed.data.action("reference", ed.data.translated("应用游戏内完成度参考值", "Apply game-recorded completion reference"), nil, nil, true),
	}
	return rows, tools, nil
}

func (ed *editor) viewPresets(_ string, _ map[string]string) ([]map[string]any, []map[string]any, error) {
	rows := []map[string]any{
		ed.data.row(
			ed.data.translated("补给预设", "Refill preset"),
			ed.data.translated("同步金钱镜像并补满已有弹药", "Synchronize money mirrors and refill owned ammo"),
			rowOptions{actions: []map[string]any{
				ed.data.action("fill", ed.data.translated("应用预设", "Apply preset"), nil, nil, false),
			}},
		),
	}
	tools := []map[string]any{
		ed.data.action("preset_save", ed.data.translated("保存当前槽为预设", "Save slot snapshot"), nil, []map[string]any{
			ed.data.editField("name", ed.data.translated("预设名称", "Preset name"), ""),
		}, false),
	}
	return rows, tools, nil
}

func (ed *editor) viewCompare(_ string, _ map[string]string) ([]map[string]any, []map[string]any, error) {
	rows := []map[string]any{}
	if ed.session == nil {
		return rows, []map[string]any{}, nil
	}
	for _, slot := range ed.session.Slots {
		if slot.Name == ed.slot.Name {
			continue
		}
		rows = append(rows, ed.data.row(
			SafeLeaf(slot.Name),
			ed.data.translated("比较相同区块中的字段变化", "Compare fields in matching sections"),
			rowOptions{actions: []map[string]any{
				ed.data.action("compare_slots", ed.data.translated("生成比较报告", "Export comparison"), map[string]any{"source": slot.Name}, nil, false),
			}},
		))
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) viewSearch(_ string, query map[string]string) ([]map[string]any, []map[string]any, error) {
	rows := []map[string]any{}
	q := strings.TrimSpace(query["q"])
	if q == "" {
		ed.pendingNote = ed.data.translated("输入名字，搜索当前槽的编辑项目。", "Type a name to search this slot.")
		return rows, []map[string]any{}, nil
	}
	for _, page := range []string{"money", "ammo", "inventory", "stats", "vehicles", "unlocks", "collections", "collectibles", "challenges"} {
		result, err := ed.view(page, map[string]string{"q": q, "_unpaged": "1"})
		if err != nil {
			continue
		}
		source, _ := result["rows"].([]map[string]any)
		for _, row := range source {
			rows = append(rows, ed.data.row(
				row["title"],
				row["subtitle"],
				rowOptions{
					actions: []map[string]any{
						ed.data.jump(page, ed.data.translated("前往编辑", "Open editor"), map[string]any{"q": miscSearchText(row["title"])}),
					},
					category:    page,
					hasCategory: true,
				},
			))
		}
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) viewGameDB(_ string, _ map[string]string) ([]map[string]any, []map[string]any, error) {
	return nil, nil, newErr("bad_request")
}

// miscSearchText mirrors Dart's _searchText: map values in insertion order
// (translated labels are zh then en), lists joined with spaces.
func miscSearchText(value any) string {
	switch x := value.(type) {
	case map[string]any:
		if zh, hasZh := x["zh"]; hasZh {
			if en, hasEn := x["en"]; hasEn {
				return miscSearchText(zh) + " " + miscSearchText(en)
			}
		}
		keys := make([]string, 0, len(x))
		for key := range x {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, miscSearchText(x[key]))
		}
		return strings.Join(parts, " ")
	case []any:
		parts := make([]string, 0, len(x))
		for _, child := range x {
			parts = append(parts, miscSearchText(child))
		}
		return strings.Join(parts, " ")
	case []map[string]any:
		parts := make([]string, 0, len(x))
		for _, child := range x {
			parts = append(parts, miscSearchText(child))
		}
		return strings.Join(parts, " ")
	default:
		return miscDartString(value)
	}
}

func (ed *editor) applyMisc(v map[string]any, action string) (bool, error) {
	switch action {
	case "completion_set":
		key := toString(v["key"])
		raw, has := v["value"]
		if !has {
			return true, newErr("bad_value")
		}
		isInt := false
		var target float64
		if n, ok := miscStrictInt(raw); ok {
			target = float64(n)
			isInt = true
		} else if f, ok := asNumber(raw); ok {
			target = f
		} else {
			return true, newErr("bad_value")
		}
		return true, ed.miscSetProgress(key, target, isInt)
	case "checklist":
		return true, ed.miscApplyChecklist()
	case "reference":
		return true, ed.miscReference()
	case "compare_slots", "preset_save", "preset_restore", "preset_delete":
		// These actions exist in the views but are not implemented by the
		// standalone Dart sidecar either; keep the same bad_request behavior.
		return true, newErr("bad_request")
	}
	return false, nil
}
