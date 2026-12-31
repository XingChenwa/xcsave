package xcengine

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	camelLowerDigit = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	camelUpper      = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	spaceRun        = regexp.MustCompile(`\s+`)
)

// splitEnglishWords ports game_name_zh.dart's CamelCase/snake_case splitter.
func splitEnglishWords(text string) string {
	if text == "" {
		return text
	}
	out := strings.ReplaceAll(text, "_", " ")
	out = camelLowerDigit.ReplaceAllString(out, "$1 $2")
	out = camelUpper.ReplaceAllString(out, "$1 $2")
	out = spaceRun.ReplaceAllString(out, " ")
	return strings.TrimSpace(out)
}

type statRow map[string]any

func (ed *editor) statistics() ([]statRow, error) {
	d := ed.data
	root, err := ed.tree.Payload(0x0635cbd9)
	if err != nil {
		return nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	definitions := d.Map("stats", "TYPED")
	names := d.Map("stat_names_data", "NAMES")
	labelIndex := map[string]any{}
	if labels, ok := d.Map("stat_names_data", "LABELS")["pairs"].([]any); ok {
		for _, raw := range labels {
			pair, ok := raw.([]any)
			if !ok || len(pair) < 2 {
				continue
			}
			labelIndex[string(encodeJSON(pair[0]))] = pair[1]
		}
	}
	texts := d.Map("stat_names_data", "TEXT")
	st, err := column(rootMap, "$0x50983a95")
	if err != nil {
		return nil, err
	}
	it, err := column(rootMap, "$0x592f1d24")
	if err != nil {
		return nil, err
	}
	sc, err := column(rootMap, "$0xe93457ea")
	if err != nil {
		return nil, err
	}
	name := func(array []any, index int64, prefix string) string {
		if index >= 0 && int(index) < len(array) {
			if raw, ok := asInt(array[index]); ok {
				hash := toUint32(raw)
				if value, has := names[idKey(hash)]; has {
					if s, ok := value.(string); ok {
						return s
					}
				}
			}
		}
		return prefix + " " + strconv.FormatInt(index, 10)
	}
	pretty := func(s string) string {
		if value, has := texts[s]; has {
			if text, ok := value.(string); ok && text != "" {
				return text
			}
		}
		return splitEnglishWords(s)
	}
	hashAt := func(array []any, index int64) *uint32 {
		if index >= 0 && int(index) < len(array) {
			if raw, ok := asInt(array[index]); ok {
				hash := toUint32(raw)
				return &hash
			}
		}
		return nil
	}
	var tableKeys []string
	seenTable := map[string]bool{}
	for _, raw := range d.ExtrasList("statsTableOrder") {
		key := toString(raw)
		if _, has := definitions[key]; has && !seenTable[key] {
			seenTable[key] = true
			tableKeys = append(tableKeys, key)
		}
	}
	rest := make([]string, 0)
	for key := range definitions {
		if !seenTable[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	tableKeys = append(tableKeys, rest...)
	var rows []statRow
	for _, tableKey := range tableKeys {
		rawTable, has := rootMap[tableKey]
		if !has {
			continue
		}
		table, ok := rawTable.(map[string]any)
		if !ok {
			continue
		}
		spec, ok := definitions[tableKey].([]any)
		if !ok {
			continue
		}
		ids, err := column(table, "$0x92f37a48")
		if err != nil {
			return nil, err
		}
		items, err := column(table, "$0x4d20ff5b")
		if err != nil {
			return nil, err
		}
		scopes, err := column(table, "$0x46be9d78")
		if err != nil {
			return nil, err
		}
		vals, err := column(table, "$0x450ce2f0")
		if err != nil {
			return nil, err
		}
		if len(items) != len(ids) || len(scopes) != len(ids) || len(vals) != len(ids) {
			return nil, newErr("layout_changed")
		}
		for i := range ids {
			idIndex, okID := asInt(ids[i])
			itemIndex, okItem := asInt(items[i])
			scopeIndex, okScope := asInt(scopes[i])
			if !okID || !okItem || !okScope {
				return nil, newErr("layout_changed")
			}
			stat := name(st, idIndex, "Stat")
			item := ""
			if itemIndex != 0 {
				item = name(it, itemIndex, "Item")
			}
			scope := name(sc, scopeIndex, "Scope")
			var rawLabel any
			if value, has := labelIndex[string(encodeJSON([]any{stat, item, scope}))]; has {
				rawLabel = value
			} else if value, has := labelIndex[string(encodeJSON([]any{stat, item, "Story000"}))]; has {
				rawLabel = value
			}
			var label any = rawLabel
			if label == nil {
				label = pretty(stat)
			}
			scopeText := pretty(scope)
			switch strings.ToLower(scope) {
			case "story000":
				scopeText = "Total"
			case "charlucia":
				scopeText = "Lucia"
			case "charjason":
				scopeText = "Jason"
			}
			var identity any
			if idIndex >= 0 && int(idIndex) < len(st) && itemIndex >= 0 && int(itemIndex) < len(it) &&
				scopeIndex >= 0 && int(scopeIndex) < len(sc) {
				stHash, ok1 := asInt(st[idIndex])
				scHash, ok2 := asInt(sc[scopeIndex])
				var itemHash int64
				ok3 := true
				if itemIndex != 0 {
					ih, ok := asInt(it[itemIndex])
					itemHash, ok3 = ih, ok
				}
				if ok1 && ok2 && ok3 {
					identity = []any{int64(toUint32(stHash)), int64(toUint32(itemHash)), int64(toUint32(scHash))}
				}
			}
			var kind, minV, maxV any
			if len(spec) > 0 {
				kind = spec[0]
			}
			if len(spec) > 1 {
				minV = spec[1]
			}
			if len(spec) > 2 {
				maxV = spec[2]
			}
			row := statRow{
				"table":     tableKey,
				"index":     i,
				"stat":      stat,
				"item":      item,
				"scope":     scope,
				"label":     label,
				"onScreen":  rawLabel != nil,
				"itemText":  pretty(item),
				"scopeText": scopeText,
				"kind":      kind,
				"value":     vals[i],
				"identity":  identity,
				"min":       minV,
				"max":       maxV,
			}
			if h := hashAt(st, idIndex); h != nil {
				row["statHash"] = int64(*h)
			} else {
				row["statHash"] = nil
			}
			if itemIndex != 0 {
				if h := hashAt(it, itemIndex); h != nil {
					row["itemHash"] = int64(*h)
				} else {
					row["itemHash"] = nil
				}
			} else {
				row["itemHash"] = nil
			}
			if h := hashAt(sc, scopeIndex); h != nil {
				row["scopeHash"] = int64(*h)
			} else {
				row["scopeHash"] = nil
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func stringSet(list []any) map[string]bool {
	out := map[string]bool{}
	for _, raw := range list {
		out[toString(raw)] = true
	}
	return out
}

type courseSet struct {
	order  []string
	groups map[string]map[string]statRow
}

// courses groups shooting-range statistics by "range|tier" while preserving
// the order the statistics table produced (same order as the Dart engine).
func (ed *editor) courses() (*courseSet, error) {
	ranges := stringSet(ed.data.List("shooting_range", "RANGES"))
	tiers := stringSet(ed.data.List("shooting_range", "TIERS"))
	stats, err := ed.statistics()
	if err != nil {
		return nil, err
	}
	result := &courseSet{groups: map[string]map[string]statRow{}}
	for _, row := range stats {
		rangeKey := strings.ToLower(toString(row["scope"]))
		tier := strings.ToLower(toString(row["item"]))
		if !ranges[rangeKey] || !tiers[tier] {
			continue
		}
		key := rangeKey + "|" + tier
		if result.groups[key] == nil {
			result.groups[key] = map[string]statRow{}
			result.order = append(result.order, key)
		}
		result.groups[key][strings.ToLower(toString(row["stat"]))] = row
	}
	return result, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (ed *editor) viewRanges() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	courses, err := ed.courses()
	if err != nil {
		return nil, nil, err
	}
	medals := d.Map("shooting_range", "MEDALS")
	rows := []map[string]any{}
	for _, key := range courses.order {
		group := courses.groups[key]
		medalRow, has := group["highestmedal"]
		if !has {
			continue
		}
		medalName := medals[jsonNumber(medalRow["value"])]
		if medalName == nil {
			medalName = medalRow["value"]
		}
		times := any(int64(0))
		if t, has := group["timescompleted"]; has {
			times = t["value"]
		}
		parts := strings.Split(key, "|")
		rows = append(rows, d.row(
			strings.ReplaceAll(key, "|", " · "),
			toString(medalName)+" · "+jsonNumber(times),
			rowOptions{actions: []map[string]any{
				d.action("gold", d.translated("设为金牌", "Gold medal"), map[string]any{
					"course": parts,
				}, nil, true),
			}},
		))
	}
	tools := []map[string]any{
		d.action("gold_all", d.translated("全部靶场金牌", "Gold for all shooting ranges"), nil, nil, true),
	}
	return rows, tools, nil
}

func (ed *editor) setStat(table string, index int, value any) error {
	specRaw, has := ed.data.Map("stats", "TYPED")[table]
	if !has {
		return newErr("bad_request")
	}
	spec, ok := specRaw.([]any)
	if !ok || len(spec) == 0 {
		return newErr("bad_request")
	}
	root, err := ed.tree.Payload(0x0635cbd9)
	if err != nil {
		return err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	tableRaw, has := rootMap[table]
	if !has {
		return newErr("layout_changed")
	}
	values, err := column(tableRaw, "$0x450ce2f0")
	if err != nil {
		return err
	}
	if index < 0 || index >= len(values) {
		return newErr("selection_changed")
	}
	kind := toString(spec[0])
	switch kind {
	case "yes / no":
		if _, isBool := value.(bool); !isBool {
			return newErr("bad_value")
		}
	case "decimal":
		f, ok := asNumber(value)
		if !ok {
			return newErr("bad_value")
		}
		// Dart's tree encoder writes doubles with toStringAsFixed(6) when the
		// previous token is a double; keep the in-memory value identical to
		// what the encoded slot will decode back as.
		if _, prevFloat := values[index].(float64); prevFloat {
			if rounded, err := strconv.ParseFloat(strconv.FormatFloat(f, 'f', 6, 64), 64); err == nil {
				f = rounded
			}
		}
		value = f
	default:
		n, ok := asInt(value)
		if !ok {
			return newErr("bad_value")
		}
		if len(spec) > 1 && spec[1] != nil {
			if minV, ok := asNumber(spec[1]); ok && float64(n) < minV {
				return newErr("bad_value")
			}
		}
		if len(spec) > 2 && spec[2] != nil {
			if maxV, ok := asNumber(spec[2]); ok && float64(n) > maxV {
				return newErr("bad_value")
			}
		}
		value = n
	}
	values[index] = value
	return nil
}

func (ed *editor) goldCourses(requested [][]string) error {
	d := ed.data
	found, err := ed.courses()
	if err != nil {
		return err
	}
	wanted := map[string]bool{}
	if requested == nil {
		for _, key := range found.order {
			wanted[key] = true
		}
	} else {
		for _, course := range requested {
			wanted[strings.Join(course, "|")] = true
		}
	}
	for key := range wanted {
		group, has := found.groups[key]
		if !has {
			return newErr("bad_request")
		}
		if _, ok := group["highestmedal"]; !ok {
			return newErr("bad_request")
		}
	}
	medals := map[string]int64{}
	for _, key := range found.order {
		if row, ok := found.groups[key]["highestmedal"]; ok {
			medals[key], _ = asInt(row["value"])
		}
	}
	newlyUnlocked := map[string]bool{}
	changed := false
	for _, key := range sortedKeys(wanted) {
		group := found.groups[key]
		for _, name := range []string{"highestmedal", "unlocked", "timescompleted"} {
			row, ok := group[name]
			if !ok {
				continue
			}
			previous := row["value"]
			next := previous
			if name == "highestmedal" {
				if prev, ok := asInt(previous); ok && prev < 4 {
					next = int64(4)
					medals[key] = 4
				}
			} else if name == "unlocked" {
				if prev, ok := previous.(bool); ok && !prev {
					next = true
					newlyUnlocked[key] = true
				}
			} else if name == "timescompleted" {
				if prev, ok := asInt(previous); ok && prev < 1 {
					next = int64(1)
				}
			}
			if !valuesEqual(previous, next) {
				changed = true
				index, _ := asInt(row["index"])
				if err := ed.setStat(toString(row["table"]), int(index), next); err != nil {
					return err
				}
			}
		}
	}
	if !changed {
		return nil
	}
	selects := func(key, item, scope string) bool {
		parts := strings.Split(key, "|")
		scopeOK := scope == "story000" || scope == parts[0] ||
			((scope == "griffin" || scope == "rodgers") && strings.HasPrefix(parts[0], scope))
		return scopeOK && (item == "" || item == parts[1])
	}
	ranges := stringSet(d.List("shooting_range", "RANGES"))
	tiers := stringSet(d.List("shooting_range", "TIERS"))
	stats, err := ed.statistics()
	if err != nil {
		return err
	}
	thresholds := map[string]int64{
		"shootingrangebronzemedals": 2,
		"shootingrangesilvermedals": 3,
		"shootingrangegoldmedals":   4,
		"shootingrangetotalmedals":  0,
	}
	for _, row := range stats {
		stat := strings.ToLower(toString(row["stat"]))
		item := strings.ToLower(toString(row["item"]))
		scope := strings.ToLower(toString(row["scope"]))
		if tiers[item] && ranges[scope] {
			continue
		}
		if threshold, ok := thresholds[stat]; ok {
			var count int64
			if threshold == 0 {
				for key, value := range medals {
					if selects(key, item, scope) && value > 1 {
						count += value - 1
					}
				}
			} else {
				for key, value := range medals {
					if selects(key, item, scope) && value >= threshold {
						count++
					}
				}
			}
			current, _ := asInt(row["value"])
			index, _ := asInt(row["index"])
			if err := ed.setStat(toString(row["table"]), int(index), maxInt64Of(current, count)); err != nil {
				return err
			}
		} else if stat == "shootingrangecoursesunlocked" && (scope == "story000" || scope == "griffin" || scope == "rodgers") {
			var add int64
			for key := range newlyUnlocked {
				if selects(key, item, scope) {
					add++
				}
			}
			current, _ := asInt(row["value"])
			index, _ := asInt(row["index"])
			if err := ed.setStat(toString(row["table"]), int(index), current+add); err != nil {
				return err
			}
		}
	}
	return nil
}

func (ed *editor) applyGold(action string, v map[string]any) error {
	if action == "gold_all" {
		return ed.goldCourses(nil)
	}
	raw, ok := v["course"].([]any)
	if !ok || len(raw) != 2 {
		return newErr("bad_request")
	}
	course := make([]string, 2)
	for i, part := range raw {
		s, ok := part.(string)
		if !ok {
			return newErr("bad_request")
		}
		course[i] = s
	}
	return ed.goldCourses([][]string{course})
}
