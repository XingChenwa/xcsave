package xcengine

import (
	"math"
	"strconv"
	"strings"
)

// Statistic / flow / vehicle-compendium helpers the garage actions rely on
// (game_progress.dart _statEntries/_statAt/_float32, game_updates.dart
// _flowState/_discoverVehicles/_hasCompendiumCounters). Prefixed with garage so
// they cannot collide with the updates group's own ports.

func garageFloat32(value float64) float64 {
	return float64(math.Float32frombits(math.Float32bits(float32(value))))
}

func garageStatHash(value any) int64 {
	switch x := value.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x)
		}
	case uint32:
		return int64(x)
	case nil:
		return 0
	case string:
		if x == "" {
			return 0
		}
		return int64(hashName(x))
	}
	return int64(hashName(toString(value)))
}

func garageStatKey(stat, item, scope any) string {
	return strconv.FormatInt(garageStatHash(stat), 10) + "|" +
		strconv.FormatInt(garageStatHash(item), 10) + "|" +
		strconv.FormatInt(garageStatHash(scope), 10)
}

// garageStatEntries mirrors _statEntries: statistics rows indexed by
// identity, dropping ambiguous duplicates.
func (ed *editor) garageStatEntries() (map[string]statRow, error) {
	rows, err := ed.statistics()
	if err != nil {
		return nil, err
	}
	entries := map[string]statRow{}
	ambiguous := map[string]bool{}
	for _, row := range rows {
		identityRaw, ok := row["identity"].([]any)
		if !ok {
			continue
		}
		parts := make([]string, len(identityRaw))
		for i, part := range identityRaw {
			parts[i] = toString(part)
		}
		key := strings.Join(parts, "|")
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

// garageStatAt mirrors _statAt.
func garageStatAt(entries map[string]statRow, stat, item, scope any) (statRow, bool) {
	row, ok := entries[garageStatKey(stat, item, scope)]
	return row, ok
}

// garageRefID mirrors game_editor.dart's _refId.
func garageRefID(value any) (uint32, error) {
	switch v := value.(type) {
	case int64:
		return toUint32(v), nil
	case int:
		return toUint32(int64(v)), nil
	case uint32:
		return v, nil
	case uint64:
		return uint32(v), nil
	case float64:
		if v == math.Trunc(v) && !math.IsInf(v, 0) && !math.IsNaN(v) {
			return toUint32(int64(v)), nil
		}
		return 0, newErr("layout_changed")
	case map[string]any:
		return garageRefID(v["$data"])
	case string:
		text := strings.Replace(v, "0x", "", 1)
		n, err := strconv.ParseUint(text, 16, 64)
		if err != nil {
			return 0, newErr("layout_changed")
		}
		return uint32(n), nil
	}
	return 0, newErr("layout_changed")
}

// garageFlowState mirrors _flowState: set a flow/unlock state in one or both
// flow blocks.
func (ed *editor) garageFlowState(id uint32, state int64, block *uint32) error {
	blocks := []uint32{0x6df5d2cf, 0x7f587594}
	if block != nil {
		blocks = []uint32{*block}
	}
	for _, blockID := range blocks {
		if !ed.tree.Has(blockID) {
			continue
		}
		root, err := garageTreePayload(ed.tree, blockID)
		if err != nil {
			return err
		}
		ids, err := column(root, "$0xc17a88eb")
		if err != nil {
			return err
		}
		states, err := column(root, "$0xd681b464")
		if err != nil {
			return err
		}
		if len(ids) != len(states) {
			return newErr("layout_changed")
		}
		hits := make([]int, 0, 1)
		for i, raw := range ids {
			ref, err := garageRefID(raw)
			if err != nil {
				return err
			}
			if ref == id {
				hits = append(hits, i)
			}
		}
		if len(hits) > 1 {
			return newErr("layout_changed")
		}
		if len(hits) == 1 {
			states[hits[0]] = state
			if wrapper, ok := root.(map[string]any); ok {
				if _, isWrapper := wrapper["$0xd681b464"].(map[string]any); isWrapper {
					wrapper["$0xd681b464"].(map[string]any)["$data"] = states
				} else {
					wrapper["$0xd681b464"] = states
				}
			}
			return nil
		}
	}
	return newErr("selection_changed")
}

// garageVehicleDiscoveries mirrors _vehicleDiscoveries: the "vehicles" (3)
// discovery entry's id/flag columns.
func (ed *editor) garageVehicleDiscoveries() (map[string]any, []any, []any, error) {
	payload, err := garageTreePayload(ed.tree, 0xdbf71c51)
	if err != nil {
		return nil, nil, nil, err
	}
	rawEntries, err := garageAt(payload, "$0x1b02caf4")
	if err != nil {
		return nil, nil, nil, err
	}
	entries, ok := rawEntries.([]any)
	if !ok {
		return nil, nil, nil, newErr("layout_changed")
	}
	var hit map[string]any
	hits := 0
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if kind, ok := asNumber(entry["$0x53786a88"]); ok && kind == 3 {
			hit = entry
			hits++
		}
	}
	if hits != 1 || hit == nil {
		return nil, nil, nil, newErr("layout_changed")
	}
	ids, err := column(hit, "$0x872289a1")
	if err != nil {
		return nil, nil, nil, err
	}
	flags, err := column(hit, "$0x4b621302")
	if err != nil {
		return nil, nil, nil, err
	}
	if len(ids) != len(flags) {
		return nil, nil, nil, newErr("layout_changed")
	}
	return hit, ids, flags, nil
}

// garageHasCompendiumCounters mirrors _hasCompendiumCounters.
func (ed *editor) garageHasCompendiumCounters() (bool, error) {
	if !ed.tree.Has(0xdbf71c51) {
		return false, nil
	}
	entries, err := ed.garageStatEntries()
	if err != nil {
		return false, err
	}
	for _, key := range []string{"vehicles", "vehiclesbaseonly"} {
		row, ok := garageStatAt(entries, "studied", key, "story000")
		if !ok {
			return false, nil
		}
		if _, isInt := garageJSONInt(row["value"]); !isInt {
			return false, nil
		}
	}
	if _, ok := garageStatAt(entries, "totalprogressmade", "vehiclesdiscovered", "story000"); !ok {
		return false, nil
	}
	for _, raw := range ed.data.List("vehicle_compendium_data", "PAGES") {
		page, ok := raw.([]any)
		if !ok || len(page) < 2 {
			return false, nil
		}
		row, ok := garageStatAt(entries, "studied", page[1], "story000")
		if !ok {
			return false, nil
		}
		if _, isInt := garageJSONInt(row["value"]); !isInt {
			return false, nil
		}
	}
	return true, nil
}

// garageDiscoverVehicles mirrors _discoverVehicles: add missing vehicles to the
// vehicle compendium and sync the studied counters / challenge trackers.
func (ed *editor) garageDiscoverVehicles(model *string, target *int64) error {
	hit, ids, flags, err := ed.garageVehicleDiscoveries()
	if err != nil {
		return err
	}
	found := map[uint32]bool{}
	for _, raw := range ids {
		ref, err := garageRefID(raw)
		if err != nil {
			return err
		}
		found[ref] = true
	}
	aliases := ed.data.Map("vehicle_compendium_data", "GAME_NAMES")
	heldList := ed.data.List("vehicle_compendium_data", "HELD")
	held := map[string]bool{}
	for _, raw := range heldList {
		held[toString(raw)] = true
	}
	pages := ed.data.List("vehicle_compendium_data", "PAGES")
	entries, err := ed.garageStatEntries()
	if err != nil {
		return err
	}
	total, okTotal := garageStatAt(entries, "studied", "vehicles", "story000")
	base, okBase := garageStatAt(entries, "studied", "vehiclesbaseonly", "story000")
	progress, okProgress := garageStatAt(entries, "totalprogressmade", "vehiclesdiscovered", "story000")
	if !okTotal || !okBase || !okProgress {
		return newErr("layout_changed")
	}
	if _, ok := garageJSONInt(total["value"]); !ok {
		return newErr("layout_changed")
	}
	if _, ok := garageJSONInt(base["value"]); !ok {
		return newErr("layout_changed")
	}
	type garageTodo struct {
		model   string
		key     uint32
		counter int64
	}
	var todo []garageTodo
	counts := map[int64]int64{}
	baseValue, _ := garageJSONInt(base["value"])
	for _, rawPage := range pages {
		page, ok := rawPage.([]any)
		if !ok || len(page) < 3 {
			return newErr("layout_changed")
		}
		counter, ok := garageStatAt(entries, "studied", page[1], "story000")
		if !ok {
			return newErr("layout_changed")
		}
		if _, isInt := garageJSONInt(counter["value"]); !isInt {
			return newErr("layout_changed")
		}
		counterID, ok := garageJSONInt(page[1])
		if !ok {
			return newErr("layout_changed")
		}
		models, ok := page[2].([]any)
		if !ok {
			return newErr("layout_changed")
		}
		for _, rawModel := range models {
			name := toString(rawModel)
			alias := name
			if mapped, has := aliases[name]; has {
				alias = toString(mapped)
			}
			key := hashName(alias)
			if held[name] || found[key] {
				continue
			}
			if model != nil && *model != name {
				continue
			}
			if target != nil && int64(len(todo)) >= maxInt64Of(0, *target-baseValue) {
				continue
			}
			todo = append(todo, garageTodo{model: name, key: key, counter: counterID})
			counts[counterID]++
		}
	}
	ids, err = columnCreate(hit, "$0x872289a1")
	if err != nil {
		return err
	}
	flags, err = columnCreate(hit, "$0x4b621302")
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
	garageAssignColumn(hit, "$0x872289a1", ids)
	garageAssignColumn(hit, "$0x4b621302", flags)
	bump := func(row statRow, amount int64) error {
		current, ok := garageJSONInt(row["value"])
		if !ok {
			return newErr("layout_changed")
		}
		index, ok := garageJSONInt(row["index"])
		if !ok {
			return newErr("layout_changed")
		}
		return ed.setStat(toString(row["table"]), int(index), current+amount)
	}
	if err := bump(total, int64(len(todo))); err != nil {
		return err
	}
	if err := bump(base, int64(len(todo))); err != nil {
		return err
	}
	for counterID, count := range counts {
		row, ok := garageStatAt(entries, "studied", counterID, "story000")
		if !ok {
			return newErr("layout_changed")
		}
		if err := bump(row, count); err != nil {
			return err
		}
	}
	progressIndex, ok := garageJSONInt(progress["index"])
	if !ok {
		return newErr("layout_changed")
	}
	if err := ed.setStat(toString(progress["table"]), int(progressIndex), garageFloat32(float64(minInt64Of(baseValue+int64(len(todo)), 200))/2)); err != nil {
		return err
	}
	if !ed.tree.Has(0x3000010d) {
		return nil
	}
	payload, err := garageTreePayload(ed.tree, 0x3000010d)
	if err != nil {
		return err
	}
	changes := map[uint32][2]int64{
		hashName("vehicles"):         {baseValue + 0, baseValue + int64(len(todo))},
		hashName("vehiclesbaseonly"): {baseValue + 0, baseValue + int64(len(todo))},
	}
	// total may differ from base (base is the "base only" counter).
	totalValue, _ := garageJSONInt(total["value"])
	changes[hashName("vehicles")] = [2]int64{totalValue, totalValue + int64(len(todo))}
	changes[hashName("vehiclesbaseonly")] = [2]int64{baseValue, baseValue + int64(len(todo))}
	var update func(part any) error
	update = func(part any) error {
		switch node := part.(type) {
		case map[string]any:
			refRaw, hasRef := node["$0x371c022c"]
			if hasRef {
				if ref, ok := refRaw.(map[string]any); ok {
					baseRef := int64(0)
					if v, has := ref["$0xf489d8ba"]; has {
						refIDValue, err := garageRefID(v)
						if err != nil {
							return err
						}
						baseRef = int64(refIDValue)
					}
					if baseRef == int64(hashName("studied")) {
						itemRef := int64(0)
						if v, has := ref["$0xf50c1b43"]; has {
							refIDValue, err := garageRefID(v)
							if err != nil {
								return err
							}
							itemRef = int64(refIDValue)
						}
						scopeRef := int64(0)
						if v, has := ref["$0x24d122e8"]; has {
							refIDValue, err := garageRefID(v)
							if err != nil {
								return err
							}
							scopeRef = int64(refIDValue)
						}
						if change, hasChange := changes[uint32(itemRef)]; hasChange &&
							(scopeRef == 0 || scopeRef == int64(hashName("story000"))) {
							if current, ok := garageJSONInt(node["$0x7f35e4f5"]); ok && current == change[0] {
								node["$0x7f35e4f5"] = change[1]
							}
						}
					}
				}
			}
			keys := make([]string, 0, len(node))
			for key := range node {
				keys = append(keys, key)
			}
			for _, key := range keys {
				if err := update(node[key]); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range node {
				if err := update(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	groupsRaw, err := garageAt(payload, "$0x0d01aa6b")
	if err != nil {
		return err
	}
	groups, ok := groupsRaw.([]any)
	if !ok {
		return newErr("layout_changed")
	}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		entriesRaw, err := garageAt(group, "$0x272d68ad")
		if err != nil {
			return err
		}
		entryList, ok := entriesRaw.([]any)
		if !ok {
			return newErr("layout_changed")
		}
		for _, rawEntry := range entryList {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			if done, _ := entry["$0x5b6d61b8"].(bool); done {
				continue
			}
			if tracker, has := entry["$0xb7440b46"]; has {
				if err := update(tracker); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
