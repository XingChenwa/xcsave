package xcengine

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
)

var activitiesRe = regexp.MustCompile(`(?i)hoop|race|rob|gym|meditat|drone|golf|pool|arcade|stunt|membership`)

// viewStatistics renders the stats / activities sections (both share the same
// statistic rows; activities narrows them with a pattern filter).
func (ed *editor) viewStatistics(section string, query map[string]string) ([]map[string]any, []map[string]any, error) {
	d := ed.data
	stats, err := ed.statistics()
	if err != nil {
		return nil, nil, err
	}
	filtered := make([]statRow, 0, len(stats))
	for _, stat := range stats {
		if section == "activities" {
			text := toString(stat["stat"]) + " " + toString(stat["item"]) + " " + toString(stat["scope"])
			if !activitiesRe.MatchString(text) {
				continue
			}
		}
		filtered = append(filtered, stat)
	}
	rows := make([]map[string]any, 0, len(filtered))
	for _, stat := range filtered {
		statMap := map[string]any(stat)
		tzh, ten := d.statTitle(statMap)
		szh, sen := d.statSubtitle(statMap)
		table := toString(stat["table"])
		index := stat["index"]
		value := stat["value"]
		numeric := false
		switch value.(type) {
		case int64, int, float64, json.Number:
			numeric = true
		}
		fields := []map[string]any{
			d.editField("value", d.translated("数值", "Value"), value, withRange(stat["min"], stat["max"])),
		}
		action := d.action("stat", d.translated("保存", "Save"), map[string]any{
			"table": table,
			"index": index,
		}, fields, false)
		metadata := map[string]any{
			"statBody": map[string]any{"table": table, "index": index},
			"numeric":  numeric,
		}
		rows = append(rows, d.row(
			d.translated(tzh, ten),
			d.translated(szh, sen),
			rowOptions{
				actions:     []map[string]any{action},
				category:    toString(stat["scopeText"]),
				hasCategory: true,
				metadata:    metadata,
			},
		))
	}
	tools := []map[string]any{}
	if section == "stats" {
		tools = append(tools, d.action("stats_bulk", d.translated("将搜索结果中的数字统计归零", "Zero numeric statistics in results"), map[string]any{
			"value":    int64(0),
			"q":        query["q"],
			"category": query["category"],
		}, nil, true))
	}
	return rows, tools, nil
}

func (ed *editor) applyStatsBulk(v map[string]any) error {
	q := toString(v["q"])
	category := toString(v["category"])
	result, err := ed.view("stats", map[string]string{
		"q":        q,
		"category": category,
		"_unpaged": "1",
	})
	if err != nil {
		return err
	}
	rows, _ := result["rows"].([]map[string]any)
	for _, row := range rows {
		if numeric, ok := row["numeric"].(bool); !ok || !numeric {
			continue
		}
		body, ok := row["statBody"].(map[string]any)
		if !ok {
			continue
		}
		index, _ := asInt(body["index"])
		if err := ed.setStat(toString(body["table"]), int(index), int64(0)); err != nil {
			return err
		}
	}
	return nil
}

func numberField(v map[string]any, key string) (float64, error) {
	raw, has := v[key]
	if !has {
		return 0, newErr("bad_value", key)
	}
	var parsed float64
	var ok bool
	switch x := raw.(type) {
	case int64:
		parsed, ok = float64(x), true
	case int:
		parsed, ok = float64(x), true
	case float64:
		parsed, ok = x, true
	case json.Number:
		f, err := x.Float64()
		parsed, ok = f, err == nil
	case string:
		if f, err := parseFloatStrict(x); err == nil {
			parsed, ok = f, true
		}
	}
	if !ok || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
		return 0, newErr("bad_value", key)
	}
	return parsed, nil
}

func parseFloatStrict(text string) (float64, error) {
	var f float64
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &f); err != nil {
		return 0, err
	}
	return f, nil
}

// numericInput mirrors Dart's `number(v, key)`: returns the value and whether
// it was an integral number (for int-only condition fields).
func numericInput(v map[string]any, key string) (float64, bool, error) {
	raw, has := v[key]
	if !has {
		return 0, false, newErr("bad_value", key)
	}
	integral := false
	var parsed float64
	ok := false
	switch x := raw.(type) {
	case int64:
		parsed, integral, ok = float64(x), true, true
	case int:
		parsed, integral, ok = float64(x), true, true
	case float64:
		parsed = x
		integral = x == math.Trunc(x)
		ok = true
	case json.Number:
		if text := x.String(); !strings.ContainsAny(text, ".eE") {
			if n, err := x.Int64(); err == nil {
				parsed, integral, ok = float64(n), true, true
			}
		} else if f, err := x.Float64(); err == nil {
			parsed, integral, ok = f, f == math.Trunc(f), true
		}
	case string:
		trimmed := strings.TrimSpace(x)
		if trimmed != "" && !strings.ContainsAny(trimmed, ".eE") {
			if n, err := parseIntStrict(trimmed); err == nil {
				parsed, integral, ok = float64(n), true, true
			}
		} else if f, err := parseFloatStrict(trimmed); err == nil {
			parsed, integral, ok = f, f == math.Trunc(f), true
		}
	}
	if !ok || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
		return 0, false, newErr("bad_value", key)
	}
	return parsed, integral, nil
}

func parseIntStrict(text string) (int64, error) {
	var n int64
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &n); err != nil {
		return 0, err
	}
	return n, nil
}
