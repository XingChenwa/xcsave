package xcengine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Completion-report helpers used by the updates port: trophy_progress,
// mission_state (overall progress repair) and the completion caching logic of
// the legacy engine. They mirror game_progress.dart and stay local to the
// updates files so the misc group can implement completion independently.

func updatesStrictInt(value any) (int64, bool) {
	switch value.(type) {
	case int64, int, uint64:
		return asInt(value)
	}
	return 0, false
}

func updatesStrictDouble(value any) (float64, bool) {
	f, ok := value.(float64)
	return f, ok
}

func updatesNumberValue(value any) (float64, bool) {
	if n, ok := updatesStrictInt(value); ok {
		return float64(n), true
	}
	if f, ok := value.(float64); ok {
		return f, true
	}
	return 0, false
}

// updatesStatHash ports _statHash: ints stay as-is, numbers are masked to
// uint32, empty/null hash to 0 and everything else is hashed as a string.
func updatesStatHash(value any) uint32 {
	if n, ok := updatesStrictInt(value); ok {
		return toUint32(n)
	}
	if value == nil {
		return 0
	}
	text := toString(value)
	if text == "" {
		return 0
	}
	return hashName(text)
}

func updatesStatKey(stat, item, scope any) string {
	return fmt.Sprintf("%d|%d|%d", updatesStatHash(stat), updatesStatHash(item), updatesStatHash(scope))
}

// updatesStatEntries ports _statEntries: statistics rows indexed by their
// identity triple, dropping ambiguous duplicates.
func (ed *editor) updatesStatEntries() (map[string]statRow, error) {
	rows, err := ed.statistics()
	if err != nil {
		return nil, err
	}
	entries := map[string]statRow{}
	ambiguous := map[string]bool{}
	for _, row := range rows {
		identity, ok := row["identity"].([]any)
		if !ok || len(identity) != 3 {
			continue
		}
		a, ok1 := asInt(identity[0])
		b, ok2 := asInt(identity[1])
		c, ok3 := asInt(identity[2])
		if !ok1 || !ok2 || !ok3 {
			continue
		}
		key := fmt.Sprintf("%d|%d|%d", toUint32(a), toUint32(b), toUint32(c))
		if _, exists := entries[key]; exists {
			ambiguous[key] = true
		}
		entries[key] = row
	}
	for key := range ambiguous {
		delete(entries, key)
	}
	return entries, nil
}

func (ed *editor) updatesStatAt(entries map[string]statRow, stat, item, scope any) (statRow, bool) {
	row, ok := entries[updatesStatKey(stat, item, scope)]
	return row, ok
}

// updatesChallengeFlags reads the challenge completion flags in tree order.
// available is false when the challenge block is missing or contains duplicate
// ids (the Dart helper returns null then).
func (ed *editor) updatesChallengeFlags() (order []uint32, flags map[uint32]bool, available bool, err error) {
	if !ed.tree.Has(challengeBlock) {
		return nil, nil, false, nil
	}
	root, err := ed.updatesPayload(challengeBlock)
	if err != nil {
		return nil, nil, false, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, nil, false, errUpdatesTypeError
	}
	groups, ok := rootMap[challengeGroups].([]any)
	if !ok {
		return nil, nil, false, errUpdatesTypeError
	}
	known := ed.data.Map("challenge_data", "CHALLENGES")
	flags = map[uint32]bool{}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			return nil, nil, false, errUpdatesTypeError
		}
		entries, ok := group[challengeEntries].([]any)
		if !ok {
			return nil, nil, false, errUpdatesTypeError
		}
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				return nil, nil, false, errUpdatesTypeError
			}
			id, refErr := refID(entry[challengeIDCol])
			if refErr != nil {
				return nil, nil, false, newErr("internal_error", "Bad state: invalid challenge id")
			}
			if _, ok := known[idKey(id)]; !ok {
				continue
			}
			if _, duplicate := flags[id]; duplicate {
				return nil, nil, false, nil
			}
			done, _ := entry[challengeDoneCol].(bool)
			flags[id] = done
			order = append(order, id)
		}
	}
	return order, flags, true, nil
}

// updatesProjected ports _projected: the projected overall completion computed
// with the game's float32 accumulation order.
func updatesProjected(report []map[string]any) float64 {
	acc := 0.0
	for _, row := range report {
		pct := 0.0
		if percent, ok := row["percent"].(float64); ok {
			pct = percent
		} else if value, ok := updatesNumberValue(row["value"]); ok {
			target, _ := updatesNumberValue(row["target"])
			pct = float32Round(math.Min(1.0, value/target) * 100.0)
		}
		weight, _ := updatesNumberValue(row["weight"])
		acc = float32Round(acc + float32Round(float32Round(weight/100.0)*float32Round(pct)))
	}
	return acc
}

// updatesCompletionReport ports _completionReport.
func (ed *editor) updatesCompletionReport() ([]map[string]any, error) {
	entries, err := ed.updatesStatEntries()
	if err != nil {
		return nil, err
	}
	var result []map[string]any
	for _, raw := range ed.data.List("completion", "_CHECKLIST") {
		req, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesTypeError
		}
		row := cloneValue(req).(map[string]any)
		progress, hasProgress := ed.updatesStatAt(entries, "TotalProgressMade", req["progress_item"], "Story000")
		var percent any
		if hasProgress {
			if f, ok := updatesStrictDouble(progress["value"]); ok && !math.IsInf(f, 0) && !math.IsNaN(f) && f >= 0 {
				if f > 100.0 {
					f = 100.0
				}
				percent = f
			}
		}
		var countRow statRow
		hasCount := false
		if counter, ok := req["counter"].([]any); ok {
			countRow, hasCount = ed.updatesStatAt(entries, counter[0], counter[1], req["scope"])
		} else if req["counter"] != nil {
			return nil, errUpdatesTypeError
		}
		var value any
		if hasCount {
			if n, ok := updatesStrictInt(countRow["value"]); ok && n >= 0 {
				value = n
			}
		}
		if req["unit"] == "percent" {
			value = percent
		} else if value == nil && percent != nil {
			target, _ := updatesNumberValue(req["target"])
			scaled := percent.(float64) * target / 100
			if math.Abs(scaled-math.Round(scaled)) < 0.0001 {
				value = int64(math.Round(scaled))
			}
		}
		editable := req["key"] != "story" && req["key"] != "challenges" && percent != nil
		if req["key"] == "challenges" && ed.tree.Has(challengeBlock) && value != nil && percent != nil {
			order, flags, available, flagErr := ed.updatesChallengeFlags()
			if flagErr != nil {
				return nil, flagErr
			}
			editable = false
			if available {
				if current, ok := updatesStrictInt(value); ok {
					done := 0
					for _, id := range order {
						if flags[id] {
							done++
						}
					}
					want := math.Min(float64(current)/70*100, 100)
					pct := percent.(float64)
					editable = done == int(current) &&
						math.Abs(pct-want) < 0.0001 &&
						current < 70 &&
						len(order) >= 70
				}
			}
		}
		row["value"] = value
		row["percent"] = percent
		row["editable"] = editable
		if hasProgress {
			row["progress"] = progress
		} else {
			row["progress"] = nil
		}
		result = append(result, row)
	}
	return result, nil
}

// updatesHasCompendiumCounters ports _hasCompendiumCounters.
func (ed *editor) updatesHasCompendiumCounters() (bool, error) {
	if !ed.tree.Has(updatesDiscoverBlock) {
		return false, nil
	}
	entries, err := ed.updatesStatEntries()
	if err != nil {
		return false, err
	}
	for _, key := range []string{"vehicles", "vehiclesbaseonly"} {
		row, ok := ed.updatesStatAt(entries, "studied", key, "story000")
		if !ok {
			return false, nil
		}
		if _, isInt := updatesStrictInt(row["value"]); !isInt {
			return false, nil
		}
	}
	if _, ok := ed.updatesStatAt(entries, "totalprogressmade", "vehiclesdiscovered", "story000"); !ok {
		return false, nil
	}
	for _, raw := range ed.data.List("vehicle_compendium_data", "PAGES") {
		page, ok := raw.([]any)
		if !ok || len(page) < 2 {
			return false, nil
		}
		row, ok := ed.updatesStatAt(entries, "studied", page[1], "story000")
		if !ok {
			return false, nil
		}
		if _, isInt := updatesStrictInt(row["value"]); !isInt {
			return false, nil
		}
	}
	return true, nil
}

// updatesSetProgress ports _setProgress for the keys that the updates actions
// can reach (trophies and mission repair).
func (ed *editor) updatesSetProgress(key string, target any) error {
	report, err := ed.updatesCompletionReport()
	if err != nil {
		return err
	}
	var row map[string]any
	for _, candidate := range report {
		if toString(candidate["key"]) == key {
			row = candidate
			break
		}
	}
	targetNum, targetIsNum := updatesNumberValue(target)
	targetRow, _ := updatesNumberValue(rowTarget(row))
	if row == nil || row["editable"] != true || !targetIsNum ||
		targetNum < 0 || targetNum > targetRow ||
		(row["unit"] != "percent" && !isStrictIntValue(target)) {
		return newErr("bad_value")
	}
	if key == "challenges" {
		current, ok := updatesStrictInt(row["value"])
		if !ok {
			return errUpdatesTypeError
		}
		if targetNum < float64(current) {
			return newErr("bad_value")
		}
		order, flags, available, flagErr := ed.updatesChallengeFlags()
		if flagErr != nil {
			return flagErr
		}
		if !available {
			return errUpdatesTypeError
		}
		needed := int(int64(targetNum) - current)
		wanted := map[uint32]bool{}
		for _, id := range order {
			if len(wanted) >= needed {
				break
			}
			if !flags[id] {
				wanted[id] = true
			}
		}
		if len(wanted) != needed {
			return newErr("layout_changed")
		}
		return ed.applyChallenges(wanted)
	}
	if key == "vehicles" {
		has, hasErr := ed.updatesHasCompendiumCounters()
		if hasErr != nil {
			return hasErr
		}
		if has {
			limit := int64(targetNum)
			return ed.updatesDiscoverVehicles(nil, &limit)
		}
	}
	if key == "range_gold" {
		courses, courseErr := ed.courses()
		if courseErr != nil {
			return courseErr
		}
		if len(courses.order) == 42 {
			current := int64(0)
			for _, courseKey := range courses.order {
				group := courses.groups[courseKey]
				medal, ok := group["highestmedal"]
				if !ok {
					continue
				}
				if value, _ := asInt(medal["value"]); value >= 4 {
					current++
				}
			}
			want := int64(targetNum)
			if want > current {
				var requested [][]string
				for _, courseKey := range courses.order {
					if int64(len(requested)) >= want-current {
						break
					}
					group := courses.groups[courseKey]
					value := int64(0)
					if medal, ok := group["highestmedal"]; ok {
						value, _ = asInt(medal["value"])
					}
					if value < 4 {
						requested = append(requested, strings.Split(courseKey, "|"))
					}
				}
				if err := ed.goldCourses(requested); err != nil {
					return err
				}
			}
		}
	}
	entries, err := ed.updatesStatEntries()
	if err != nil {
		return err
	}
	progress, ok := ed.updatesStatAt(entries, "TotalProgressMade", row["progress_item"], "Story000")
	if !ok {
		return newErr("layout_changed")
	}
	var percent float64
	if key == "tasks" {
		percent = math.Min(100.0, float32Round(float32Round(float32Round(targetNum/100.0)*float32Round(0.99))*100.0))
	} else {
		percent = float32Round(float32Round(math.Min(targetNum, targetRow)/targetRow) * 100.0)
	}
	progressTable := toString(progress["table"])
	progressIndex, _ := asInt(progress["index"])
	if err := ed.setStat(progressTable, int(progressIndex), percent); err != nil {
		return err
	}
	if counter, ok := row["counter"].([]any); ok {
		counterRow, hasCounter := ed.updatesStatAt(entries, counter[0], counter[1], row["scope"])
		if hasCounter {
			if value, isInt := updatesStrictInt(counterRow["value"]); isInt && value >= 0 {
				table := toString(counterRow["table"])
				index, _ := asInt(counterRow["index"])
				if err := ed.setStat(table, int(index), int64(targetNum)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func rowTarget(row map[string]any) any {
	if row == nil {
		return nil
	}
	return row["target"]
}

func isStrictIntValue(value any) bool {
	_, ok := updatesStrictInt(value)
	return ok
}

func updatesStringInt(text string) (int64, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, newErr("internal_error", "FormatException: invalid integer")
	}
	return n, nil
}
