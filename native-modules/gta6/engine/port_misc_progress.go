package xcengine

import (
	"math"
	"strconv"
	"strings"
)

// Completion progress helpers ported from legacy-src/lib/src/game_progress.dart
// (GameEditor._completionReport / _completionRows / _setProgress / _projected /
// _challengeFlags / _reference / _applyChecklist) plus the vehicle compendium
// discovery they call into.

const miscHashStory000 = "Story000"

// miscCompletionRow is one _CHECKLIST entry resolved against the save stats.
type miscCompletionRow struct {
	Key          string
	Group        string
	Label        string
	Target       int64
	Weight       int64
	ProgressItem any
	Counter      []any
	Unit         string
	Scope        string
	Value        any      // int64, float64 or nil
	Percent      *float64 // cached TotalProgressMade percent, nil when missing
	Editable     bool
	Progress     map[string]any
}

type miscChallengeFlag struct {
	ID   uint32
	Done bool
}

func miscFloat32(v float64) float64 { return float64(float32(v)) }

// miscStrictInt reports whether v is a Dart int (never a double, even an
// integral one).
func miscStrictInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x), true
		}
	}
	return 0, false
}

func miscIsIntValue(v any) bool {
	_, ok := miscStrictInt(v)
	return ok
}

// miscDartString mirrors Dart's `'$value'` for the scalar types the save model
// uses.
func miscDartString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return formatDartDouble(x)
	default:
		return toString(v)
	}
}

func miscSameRuntimeType(a, b any) bool {
	if _, ok := a.(float64); ok {
		_, ok2 := b.(float64)
		return ok2
	}
	if _, ok := b.(float64); ok {
		return false
	}
	if miscIsIntValue(a) && miscIsIntValue(b) {
		return true
	}
	if _, ok := a.(bool); ok {
		_, ok2 := b.(bool)
		return ok2
	}
	if _, ok := a.(string); ok {
		_, ok2 := b.(string)
		return ok2
	}
	if a == nil {
		return b == nil
	}
	return false
}

// miscStatEntries ports _statEntries: statistic rows keyed by
// "statHash|itemHash|scopeHash", dropping ambiguous keys.
func (ed *editor) miscStatEntries() (map[string]map[string]any, error) {
	stats, err := ed.statistics()
	if err != nil {
		return nil, err
	}
	entries := make(map[string]map[string]any, len(stats))
	ambiguous := map[string]bool{}
	for _, row := range stats {
		identity, ok := row["identity"].([]any)
		if !ok {
			continue
		}
		parts := make([]string, 0, len(identity))
		for _, value := range identity {
			parts = append(parts, miscDartString(value))
		}
		key := strings.Join(parts, "|")
		if _, has := entries[key]; has {
			ambiguous[key] = true
		}
		entries[key] = map[string]any(row)
	}
	for key := range ambiguous {
		delete(entries, key)
	}
	return entries, nil
}

// miscStatHash ports _statHash: ints are identity hashes, empty/missing values
// are 0, everything else is hashed by name.
func miscStatHash(value any) string {
	switch x := value.(type) {
	case nil:
		return "0"
	case string:
		if x == "" {
			return "0"
		}
		return strconv.FormatUint(uint64(hashName(x)), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	default:
		return strconv.FormatUint(uint64(hashName(miscDartString(value))), 10)
	}
}

func miscStatAt(entries map[string]map[string]any, stat, item, scope any) map[string]any {
	key := miscStatHash(stat) + "|" + miscStatHash(item) + "|" + miscStatHash(scope)
	return entries[key]
}

func (ed *editor) miscSetStat(row map[string]any, value any) error {
	index, _ := asInt(row["index"])
	return ed.setStat(toString(row["table"]), int(index), value)
}

// miscChallengeFlags ports _challengeFlags but keeps the insertion order of the
// save's groups/entries (needed when picking the next challenge to complete).
// It returns nil when the block is absent, like the Dart helper.
func (ed *editor) miscChallengeFlags() ([]miscChallengeFlag, error) {
	if !ed.tree.Has(challengeBlock) {
		return nil, nil
	}
	root, err := ed.tree.Payload(challengeBlock)
	if err != nil {
		return nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	groups, ok := rootMap[challengeGroups].([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	known := ed.data.Map("challenge_data", "CHALLENGES")
	var flags []miscChallengeFlag
	seen := map[uint32]bool{}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		entries, ok := group[challengeEntries].([]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			id, err := refID(entry[challengeIDCol])
			if err != nil {
				return nil, err
			}
			if _, ok := known[idKey(id)]; !ok {
				continue
			}
			if seen[id] {
				return nil, nil
			}
			seen[id] = true
			done, _ := entry[challengeDoneCol].(bool)
			flags = append(flags, miscChallengeFlag{ID: id, Done: done})
		}
	}
	return flags, nil
}

// miscCompletionReport ports _completionReport.
func (ed *editor) miscCompletionReport() ([]miscCompletionRow, error) {
	entries, err := ed.miscStatEntries()
	if err != nil {
		return nil, err
	}
	d := ed.data
	report := []miscCompletionRow{}
	for _, raw := range d.List("completion", "_CHECKLIST") {
		req, ok := raw.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		key := toString(req["key"])
		target, ok := miscStrictInt(req["target"])
		if !ok {
			return nil, newErr("layout_changed")
		}
		weight, ok := miscStrictInt(req["weight"])
		if !ok {
			return nil, newErr("layout_changed")
		}
		row := miscCompletionRow{
			Key:          key,
			Group:        toString(req["group"]),
			Label:        toString(req["label"]),
			Target:       target,
			Weight:       weight,
			Unit:         toString(req["unit"]),
			Scope:        toString(req["scope"]),
			ProgressItem: req["progress_item"],
		}
		if counterRaw, has := req["counter"]; has && counterRaw != nil {
			counter, ok := counterRaw.([]any)
			if !ok || len(counter) < 2 {
				return nil, newErr("layout_changed")
			}
			row.Counter = counter
		}
		progress := miscStatAt(entries, "TotalProgressMade", row.ProgressItem, miscHashStory000)
		var validPercent *float64
		if progress != nil {
			if f, ok := progress["value"].(float64); ok && !math.IsInf(f, 0) && !math.IsNaN(f) && f >= 0 {
				capped := math.Min(f, 100.0)
				validPercent = &capped
			}
		}
		var value any
		if row.Counter != nil {
			countRow := miscStatAt(entries, row.Counter[0], row.Counter[1], row.Scope)
			if countRow != nil {
				if n, ok := miscStrictInt(countRow["value"]); ok && n >= 0 {
					value = n
				}
			}
		}
		if row.Unit == "percent" {
			if validPercent != nil {
				value = *validPercent
			} else {
				value = nil
			}
		} else if value == nil && validPercent != nil {
			scaled := *validPercent * float64(target) / 100.0
			rounded := math.Round(scaled)
			if math.Abs(scaled-rounded) < 0.0001 {
				value = int64(rounded)
			}
		}
		editable := key != "story" && key != "challenges" && validPercent != nil
		if key == "challenges" && ed.tree.Has(challengeBlock) && miscIsIntValue(value) && validPercent != nil {
			flags, err := ed.miscChallengeFlags()
			if err != nil {
				return nil, err
			}
			editable = false
			if flags != nil {
				valueInt, _ := miscStrictInt(value)
				var done int64
				for _, flag := range flags {
					if flag.Done {
						done++
					}
				}
				expected := math.Min(float64(valueInt)/70.0*100.0, 100.0)
				editable = done == valueInt && math.Abs(*validPercent-expected) < 0.0001 &&
					valueInt < 70 && len(flags) >= 70
			}
		}
		row.Value = value
		row.Percent = validPercent
		row.Editable = editable
		row.Progress = progress
		report = append(report, row)
	}
	return report, nil
}

// miscProjected ports _projected: float32 accumulation of weight * percent in
// screen order.
func (ed *editor) miscProjected(report []miscCompletionRow) float64 {
	acc := 0.0
	for _, row := range report {
		var pct float64
		switch {
		case row.Percent != nil:
			pct = *row.Percent
		case row.Value == nil:
			pct = 0.0
		default:
			value, _ := asNumber(row.Value)
			pct = miscFloat32(math.Min(1.0, value/float64(row.Target)) * 100.0)
		}
		term := miscFloat32(miscFloat32(float64(row.Weight)/100.0) * miscFloat32(pct))
		acc = miscFloat32(acc + term)
	}
	return acc
}

func miscRoundFixed6(value float64) float64 {
	parsed, err := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 6, 64), 64)
	if err != nil {
		return value
	}
	return parsed
}

// miscSetProgress ports _setProgress.
func (ed *editor) miscSetProgress(key string, target float64, targetIsInt bool) error {
	report, err := ed.miscCompletionReport()
	if err != nil {
		return err
	}
	var row *miscCompletionRow
	for i := range report {
		if report[i].Key == key {
			row = &report[i]
			break
		}
	}
	if row == nil || !row.Editable || target < 0 || target > float64(row.Target) ||
		(row.Unit != "percent" && !targetIsInt) {
		return newErr("bad_value")
	}
	if key == "challenges" {
		current, ok := miscStrictInt(row.Value)
		if !ok {
			return newErr("bad_value")
		}
		if target < float64(current) {
			return newErr("bad_value")
		}
		flags, err := ed.miscChallengeFlags()
		if err != nil {
			return err
		}
		if flags == nil {
			return newErr("layout_changed")
		}
		needed := int64(target) - current
		ids := map[uint32]bool{}
		for _, flag := range flags {
			if int64(len(ids)) >= needed {
				break
			}
			if !flag.Done {
				ids[flag.ID] = true
			}
		}
		if int64(len(ids)) != needed {
			return newErr("layout_changed")
		}
		return ed.applyChallenges(ids)
	}
	if key == "vehicles" {
		has, err := ed.miscHasCompendiumCounters()
		if err != nil {
			return err
		}
		if has {
			targetInt := int(target)
			return ed.miscDiscoverVehicles(nil, &targetInt)
		}
	}
	if key == "range_gold" {
		courses, err := ed.courses()
		if err != nil {
			return err
		}
		if len(courses.order) == 42 {
			var current int64
			var remaining [][]string
			for _, courseKey := range courses.order {
				medal := int64(0)
				if medalRow, ok := courses.groups[courseKey]["highestmedal"]; ok {
					medal, _ = asInt(medalRow["value"])
				}
				if medal >= 4 {
					current++
				} else {
					remaining = append(remaining, strings.Split(courseKey, "|"))
				}
			}
			if target > float64(current) {
				take := int(target) - int(current)
				if take > len(remaining) {
					take = len(remaining)
				}
				if take > 0 {
					if err := ed.goldCourses(remaining[:take]); err != nil {
						return err
					}
				}
			}
		}
	}
	entries, err := ed.miscStatEntries()
	if err != nil {
		return err
	}
	progress := miscStatAt(entries, "TotalProgressMade", row.ProgressItem, miscHashStory000)
	if progress == nil {
		return newErr("layout_changed")
	}
	var percent float64
	if key == "tasks" {
		inner := miscFloat32(miscFloat32(target/100.0) * miscFloat32(0.99))
		percent = math.Min(100.0, miscFloat32(inner*100.0))
	} else {
		capped := math.Min(target, float64(row.Target))
		percent = miscFloat32(miscFloat32(capped/float64(row.Target)) * 100.0)
	}
	if err := ed.miscSetStat(progress, percent); err != nil {
		return err
	}
	if row.Counter != nil {
		if counterRow := miscStatAt(entries, row.Counter[0], row.Counter[1], row.Scope); counterRow != nil {
			if v, ok := miscStrictInt(counterRow["value"]); ok && v >= 0 {
				if err := ed.miscSetStat(counterRow, int64(target)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// miscApplyChecklist ports _applyChecklist.
func (ed *editor) miscApplyChecklist() error {
	report, err := ed.miscCompletionReport()
	if err != nil {
		return err
	}
	for _, row := range report {
		if !row.Editable {
			continue
		}
		if err := ed.miscSetProgress(row.Key, float64(row.Target), true); err != nil {
			return err
		}
	}
	report2, err := ed.miscCompletionReport()
	if err != nil {
		return err
	}
	total := ed.miscProjected(report2)
	entries, err := ed.miscStatEntries()
	if err != nil {
		return err
	}
	overall := miscStatAt(entries, "TotalProgressMade", int64(0), miscHashStory000)
	if overall != nil {
		if _, ok := overall["value"].(float64); ok {
			return ed.miscSetStat(overall, total)
		}
	}
	return nil
}

// miscReference ports _reference.
func (ed *editor) miscReference() error {
	courses, err := ed.courses()
	if err != nil {
		return err
	}
	if len(courses.order) == 42 {
		if err := ed.goldCourses(nil); err != nil {
			return err
		}
	}
	entries, err := ed.miscStatEntries()
	if err != nil {
		return err
	}
	values, _ := ed.data.Map("completion_preset_data", "VALUES")["pairs"].([]any)
	for _, rawPair := range values {
		pair, ok := rawPair.([]any)
		if !ok || len(pair) < 2 {
			continue
		}
		keyParts, ok := pair[0].([]any)
		if !ok {
			continue
		}
		parts := make([]string, 0, len(keyParts))
		for _, part := range keyParts {
			parts = append(parts, miscDartString(part))
		}
		row := entries[strings.Join(parts, "|")]
		value := pair[1]
		if row == nil || !miscSameRuntimeType(value, row["value"]) {
			continue
		}
		if err := ed.miscSetStat(row, value); err != nil {
			return err
		}
	}
	report, err := ed.miscCompletionReport()
	if err != nil {
		return err
	}
	total := ed.miscProjected(report)
	entries2, err := ed.miscStatEntries()
	if err != nil {
		return err
	}
	overall := miscStatAt(entries2, "TotalProgressMade", int64(0), miscHashStory000)
	if overall != nil {
		if _, ok := overall["value"].(float64); ok {
			return ed.miscSetStat(overall, miscRoundFixed6(total))
		}
	}
	return nil
}

// miscHasCompendiumCounters ports _hasCompendiumCounters.
func (ed *editor) miscHasCompendiumCounters() (bool, error) {
	if !ed.tree.Has(collectionBlock) {
		return false, nil
	}
	entries, err := ed.miscStatEntries()
	if err != nil {
		return false, err
	}
	for _, key := range []string{"vehicles", "vehiclesbaseonly"} {
		row := miscStatAt(entries, "studied", key, "story000")
		if row == nil {
			return false, nil
		}
		if _, ok := miscStrictInt(row["value"]); !ok {
			return false, nil
		}
	}
	if miscStatAt(entries, "totalprogressmade", "vehiclesdiscovered", "story000") == nil {
		return false, nil
	}
	for _, rawPage := range ed.data.List("vehicle_compendium_data", "PAGES") {
		page, ok := rawPage.([]any)
		if !ok || len(page) < 2 {
			return false, nil
		}
		row := miscStatAt(entries, "studied", page[1], "story000")
		if row == nil {
			return false, nil
		}
		if _, ok := miscStrictInt(row["value"]); !ok {
			return false, nil
		}
	}
	return true, nil
}

// miscVehicleDiscoveries ports _vehicleDiscoveries.
func (ed *editor) miscVehicleDiscoveries() (map[string]any, []any, []any, error) {
	root, err := ed.tree.Payload(collectionBlock)
	if err != nil {
		return nil, nil, nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, nil, nil, newErr("layout_changed")
	}
	entries, ok := rootMap[collectionRowsCol].([]any)
	if !ok {
		return nil, nil, nil, newErr("layout_changed")
	}
	var matches []map[string]any
	for _, rawEntry := range entries {
		entry, ok := rawEntry.(map[string]any)
		if !ok {
			continue
		}
		if kind, ok := asInt(entry[collectionKindCol]); ok && kind == 3 {
			matches = append(matches, entry)
		}
	}
	if len(matches) != 1 {
		return nil, nil, nil, newErr("layout_changed")
	}
	hit := matches[0]
	ids, err := column(hit, collectionIDsCol)
	if err != nil {
		return nil, nil, nil, err
	}
	flags, err := column(hit, collectionFlagsCol)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(ids) != len(flags) {
		return nil, nil, nil, newErr("layout_changed")
	}
	return hit, ids, flags, nil
}

// miscDiscoverVehicles ports _discoverVehicles (the vehicle compendium part of
// game_updates.dart that _setProgress calls).
func (ed *editor) miscDiscoverVehicles(model *string, target *int) error {
	hit, ids, flags, err := ed.miscVehicleDiscoveries()
	if err != nil {
		return err
	}
	found := make(map[uint32]bool, len(ids))
	for _, raw := range ids {
		id, err := refID(raw)
		if err != nil {
			return err
		}
		found[id] = true
	}
	aliases := ed.data.Map("vehicle_compendium_data", "GAME_NAMES")
	held := stringSet(ed.data.List("vehicle_compendium_data", "HELD"))
	pages := ed.data.List("vehicle_compendium_data", "PAGES")
	entries, err := ed.miscStatEntries()
	if err != nil {
		return err
	}
	total := miscStatAt(entries, "studied", "vehicles", "story000")
	base := miscStatAt(entries, "studied", "vehiclesbaseonly", "story000")
	progress := miscStatAt(entries, "totalprogressmade", "vehiclesdiscovered", "story000")
	if total == nil || base == nil || progress == nil {
		return newErr("layout_changed")
	}
	totalVal, okTotal := miscStrictInt(total["value"])
	baseVal, okBase := miscStrictInt(base["value"])
	if !okTotal || !okBase {
		return newErr("layout_changed")
	}
	type miscTodo struct {
		key  uint32
		page int64
	}
	var todo []miscTodo
	counts := map[int64]int64{}
	var limit int64 = -1
	if target != nil {
		limit = int64(*target) - baseVal
		if limit < 0 {
			limit = 0
		}
	}
	for _, rawPage := range pages {
		page, ok := rawPage.([]any)
		if !ok || len(page) < 3 {
			return newErr("layout_changed")
		}
		pageHash, ok := miscStrictInt(page[1])
		if !ok {
			return newErr("layout_changed")
		}
		counter := miscStatAt(entries, "studied", page[1], "story000")
		if counter == nil {
			return newErr("layout_changed")
		}
		if _, ok := miscStrictInt(counter["value"]); !ok {
			return newErr("layout_changed")
		}
		models, ok := page[2].([]any)
		if !ok {
			return newErr("layout_changed")
		}
		for _, rawModel := range models {
			m := toString(rawModel)
			key := hashName(m)
			if alias, has := aliases[m]; has && alias != nil {
				key = hashName(toString(alias))
			}
			if held[m] || found[key] {
				continue
			}
			if model != nil && *model != m {
				continue
			}
			if target != nil && int64(len(todo)) >= limit {
				continue
			}
			todo = append(todo, miscTodo{key: key, page: pageHash})
			counts[pageHash]++
		}
	}
	ids, err = columnCreate(hit, collectionIDsCol)
	if err != nil {
		return err
	}
	flags, err = columnCreate(hit, collectionFlagsCol)
	if err != nil {
		return err
	}
	for _, item := range todo {
		signed, err := signedLike(ids, int64(item.key))
		if err != nil {
			return err
		}
		ids = append(ids, signed)
		flags = append(flags, int64(1))
	}
	setColumn(hit, collectionIDsCol, ids)
	setColumn(hit, collectionFlagsCol, flags)
	bump := func(row map[string]any, amount int64) error {
		value, _ := miscStrictInt(row["value"])
		return ed.miscSetStat(row, value+amount)
	}
	if err := bump(total, int64(len(todo))); err != nil {
		return err
	}
	if err := bump(base, int64(len(todo))); err != nil {
		return err
	}
	for pageHash, count := range counts {
		row := miscStatAt(entries, "studied", pageHash, "story000")
		if row == nil {
			return newErr("layout_changed")
		}
		if err := bump(row, count); err != nil {
			return err
		}
	}
	if err := ed.miscSetStat(progress, miscFloat32(math.Min(float64(baseVal+int64(len(todo))), 200.0)/2.0)); err != nil {
		return err
	}
	if ed.tree.Has(challengeBlock) {
		changes := map[uint32][2]int64{
			hashName("vehicles"):         {totalVal, totalVal + int64(len(todo))},
			hashName("vehiclesbaseonly"): {baseVal, baseVal + int64(len(todo))},
		}
		var update func(part any)
		update = func(part any) {
			switch p := part.(type) {
			case map[string]any:
				if reference, ok := p[challengeRefCol].(map[string]any); ok {
					baseID := refOrZero(reference[challengeRefBase])
					itemID := refOrZero(reference[challengeRefItem])
					scope := refOrZero(reference[challengeRefScope])
					if baseID == hashName("studied") {
						if change, ok := changes[itemID]; ok && (scope == 0 || scope == hashName("story000")) {
							if current, ok := asInt(p[challengeTrackerValue]); ok && current == change[0] {
								p[challengeTrackerValue] = change[1]
							}
						}
					}
				}
				for _, child := range p {
					update(child)
				}
			case []any:
				for _, child := range p {
					update(child)
				}
			}
		}
		root, err := ed.tree.Payload(challengeBlock)
		if err != nil {
			return err
		}
		rootMap, ok := root.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		groups, ok := rootMap[challengeGroups].([]any)
		if !ok {
			return newErr("layout_changed")
		}
		for _, rawGroup := range groups {
			group, ok := rawGroup.(map[string]any)
			if !ok {
				return newErr("layout_changed")
			}
			entries, ok := group[challengeEntries].([]any)
			if !ok {
				return newErr("layout_changed")
			}
			for _, rawEntry := range entries {
				entry, ok := rawEntry.(map[string]any)
				if !ok {
					continue
				}
				if done, _ := entry[challengeDoneCol].(bool); done {
					continue
				}
				update(entry[challengeTrackerCol])
			}
		}
	}
	return nil
}
