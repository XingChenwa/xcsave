package xcengine

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	mapBlock         uint32 = 0x6ac593ca
	mapEntriesColumn        = "$0x31bfd061"
	mapEntryIDColumn        = "$0xbf2c8a79"
	mapEntryStateCol        = "$0x9e96c714"
	mapSchemaColumn         = "$0x3521b964"

	collectionBlock    uint32 = 0xdbf71c51
	collectionRowsCol         = "$0x1b02caf4"
	collectionKindCol         = "$0x53786a88"
	collectionIDsCol          = "$0x872289a1"
	collectionFlagsCol        = "$0x4b621302"

	challengeBlock        uint32 = 0x3000010d
	challengeGroups              = "$0x0d01aa6b"
	challengeEntries             = "$0x272d68ad"
	challengeIDCol               = "$0xb96168ee"
	challengeDoneCol             = "$0x5b6d61b8"
	challengeTrackerCol          = "$0xb7440b46"
	challengeTrailerType         = 0xef1e099c
	challengePartType            = 0xcc131657
	challengeRefCol              = "$0x371c022c"
	challengeRefBase             = "$0xf489d8ba"
	challengeRefItem             = "$0xf50c1b43"
	challengeRefScope            = "$0x24d122e8"
	challengeTrackerValue        = "$0x7f35e4f5"
)

func collectionType(category string) int64 {
	switch {
	case strings.HasPrefix(category, "PROG_VEHICLES"):
		return 3
	case strings.HasPrefix(category, "PROG_WEAPONS"):
		return 5
	case category == "PROG_EQUIP":
		return 6
	}
	return 1
}

// ---------- map ----------

func (ed *editor) viewMap() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	root, err := ed.tree.Payload(mapBlock)
	if err != nil {
		return nil, nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, nil, newErr("layout_changed")
	}
	entries, _ := rootMap[mapEntriesColumn].([]any)
	found := map[uint32]bool{}
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := asInt(entry[mapEntryIDColumn]); ok {
			found[toUint32(id)] = true
		}
	}
	gated := map[int64]bool{}
	for _, raw := range d.List("map_data", "GATED") {
		if id, ok := asInt(raw); ok {
			gated[id] = true
		}
	}
	rows := []map[string]any{}
	for _, rawSpec := range d.List("map_data", "REGIONS") {
		spec, ok := rawSpec.([]any)
		if !ok || len(spec) == 0 {
			continue
		}
		id, _ := asInt(spec[0])
		zh, en := d.mapRegionTitle(spec)
		explored := found[toUint32(id)]
		subtitle := d.translated("未探索", "Unexplored")
		actions := []map[string]any{}
		if explored {
			subtitle = d.translated("已探索", "Explored")
		} else {
			actions = append(actions, d.action("reveal_one", d.translated("探索此区域", "Reveal region"), map[string]any{
				"id":    id,
				"state": int64(2),
			}, nil, true))
		}
		rows = append(rows, d.row(d.translated(zh, en), subtitle, rowOptions{
			actions:     actions,
			category:    "Regions",
			hasCategory: true,
		}))
	}
	for _, rawID := range d.List("map_data", "AREAS") {
		id, ok := asInt(rawID)
		if !ok {
			continue
		}
		subtitle := "—"
		actions := []map[string]any{}
		if found[toUint32(id)] {
			subtitle = "√"
		} else if !gated[id] {
			actions = append(actions, d.action("reveal_one", d.translated("探索此区块", "Reveal area"), map[string]any{
				"id":    id,
				"state": int64(1),
			}, nil, true))
		}
		rows = append(rows, d.row(d.mapAreaTitle(toUint32(id)), subtitle, rowOptions{
			actions:     actions,
			category:    "Areas",
			hasCategory: true,
		}))
	}
	tools := []map[string]any{
		d.action("reveal", d.translated("探索全部地图", "Reveal map"), nil, nil, true),
	}
	return rows, tools, nil
}

type revealTarget struct {
	id    int64
	state int64
}

func (ed *editor) applyReveal(v map[string]any, all bool) error {
	d := ed.data
	root, err := ed.tree.Payload(mapBlock)
	if err != nil {
		return err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	if schema, ok := asInt(rootMap[mapSchemaColumn]); !ok || schema != 9 {
		return newErr("layout_changed", "Map schema is not 9")
	}
	list, ok := rootMap[mapEntriesColumn].([]any)
	if !ok {
		return newErr("layout_changed")
	}
	ids := map[uint32]bool{}
	signed := false
	for _, raw := range list {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := asInt(entry[mapEntryIDColumn]); ok {
			if id < 0 {
				signed = true
			}
			ids[toUint32(id)] = true
		}
	}
	gated := map[int64]bool{}
	for _, raw := range d.List("map_data", "GATED") {
		if id, ok := asInt(raw); ok {
			gated[id] = true
		}
	}
	var wanted []revealTarget
	if !all {
		id, err := intField(v, "id", nil, nil)
		if err != nil {
			return err
		}
		state, err := intField(v, "state", nil, nil)
		if err != nil {
			return err
		}
		wanted = append(wanted, revealTarget{id: id, state: state})
	} else {
		for _, raw := range d.List("map_data", "AREAS") {
			id, ok := asInt(raw)
			if !ok || gated[id] {
				continue
			}
			wanted = append(wanted, revealTarget{id: id, state: 1})
		}
		for _, raw := range d.List("map_data", "REGIONS") {
			spec, ok := raw.([]any)
			if !ok || len(spec) == 0 {
				continue
			}
			id, _ := asInt(spec[0])
			wanted = append(wanted, revealTarget{id: id, state: 2})
		}
	}
	for _, target := range wanted {
		if target.state != 1 && target.state != 2 {
			return newErr("bad_request")
		}
		h := target.id
		h32 := toUint32(h)
		if ids[h32] || gated[h] {
			continue
		}
		idVal := any(h)
		if signed && h > 0x7fffffff {
			idVal = h - 0x100000000
		}
		list = append(list, map[string]any{
			mapEntryIDColumn: idVal,
			mapEntryStateCol: target.state,
		})
		ids[h32] = true
	}
	rootMap[mapEntriesColumn] = list
	return nil
}

// ---------- collections ----------

func (ed *editor) viewCollections() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	root, err := ed.tree.Payload(collectionBlock)
	if err != nil {
		return nil, nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, nil, newErr("layout_changed")
	}
	entries, ok := rootMap[collectionRowsCol].([]any)
	if !ok {
		return nil, nil, newErr("layout_changed")
	}
	rows := []map[string]any{}
	for _, rawCat := range d.List("catalog_data", "COLLECTIONS") {
		cat, ok := rawCat.([]any)
		if !ok || len(cat) < 2 {
			continue
		}
		catName := toString(cat[0])
		kind := collectionType(catName)
		var saved map[string]any
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			if k, ok := asInt(entry[collectionKindCol]); ok && k == kind {
				saved = entry
				break
			}
		}
		found := map[uint32]bool{}
		if saved != nil {
			if ids, err := column(saved, collectionIDsCol); err == nil {
				for _, v := range ids {
					if id, ok := asInt(v); ok {
						found[toUint32(id)] = true
					}
				}
			}
		}
		items, _ := cat[1].([]any)
		for _, rawItem := range items {
			spec, ok := rawItem.([]any)
			if !ok || len(spec) < 2 {
				continue
			}
			name := toString(spec[0])
			label := toString(spec[1])
			actions := []map[string]any{}
			subtitle := "—"
			if found[hashName(name)] {
				subtitle = "√"
			} else {
				actions = append(actions, d.action("discovery", d.translated("标记发现", "Mark discovered"), map[string]any{
					"names": []any{name},
				}, nil, true))
			}
			rows = append(rows, d.row(label, subtitle, rowOptions{
				actions:     actions,
				category:    catName,
				hasCategory: true,
			}))
		}
	}
	tools := []map[string]any{
		d.action("discover_all", d.translated("发现全部图鉴", "Discover all collections"), nil, nil, true),
	}
	return rows, tools, nil
}

type catalogueEntry struct {
	name     string
	category string
}

func (ed *editor) collectionCatalogue() []catalogueEntry {
	var out []catalogueEntry
	for _, rawCat := range ed.data.List("catalog_data", "COLLECTIONS") {
		cat, ok := rawCat.([]any)
		if !ok || len(cat) < 2 {
			continue
		}
		catName := toString(cat[0])
		items, _ := cat[1].([]any)
		for _, rawItem := range items {
			spec, ok := rawItem.([]any)
			if !ok || len(spec) == 0 {
				continue
			}
			out = append(out, catalogueEntry{name: toString(spec[0]), category: catName})
		}
	}
	return out
}

func (ed *editor) applyDiscover(wanted []string, all bool) error {
	catalogue := ed.collectionCatalogue()
	byName := map[string]string{}
	var names []string
	for _, entry := range catalogue {
		byName[entry.name] = entry.category
		names = append(names, entry.name)
	}
	if all {
		wanted = names
	}
	root, err := ed.tree.Payload(collectionBlock)
	if err != nil {
		return err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	entries, ok := rootMap[collectionRowsCol].([]any)
	if !ok {
		return newErr("layout_changed")
	}
	for _, name := range wanted {
		category, ok := byName[name]
		if !ok {
			return newErr("bad_request")
		}
		kind := collectionType(category)
		var matches []map[string]any
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			if k, ok := asInt(entry[collectionKindCol]); ok && k == kind {
				matches = append(matches, entry)
			}
		}
		if len(matches) != 1 {
			return newErr("layout_changed")
		}
		match := matches[0]
		ids, err := columnCreate(match, collectionIDsCol)
		if err != nil {
			return err
		}
		vals, err := columnCreate(match, collectionFlagsCol)
		if err != nil {
			return err
		}
		if len(ids) != len(vals) {
			return newErr("layout_changed")
		}
		hash := hashName(name)
		exists := false
		for _, raw := range ids {
			if id, ok := asInt(raw); ok && toUint32(id) == hash {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		counts := map[int64]int{}
		var order []int64
		for _, raw := range vals {
			v, ok := asInt(raw)
			if !ok {
				continue
			}
			if _, seen := counts[v]; !seen {
				order = append(order, v)
			}
			counts[v]++
		}
		common := int64(1)
		best := -1
		for _, v := range order {
			if counts[v] > best {
				best = counts[v]
				common = v
			}
		}
		signed, err := signedLike(ids, int64(hash))
		if err != nil {
			return err
		}
		ids = append(ids, signed)
		vals = append(vals, common)
		setColumn(match, collectionIDsCol, ids)
		setColumn(match, collectionFlagsCol, vals)
	}
	return nil
}

// ---------- challenges ----------

func (ed *editor) viewChallenges() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	root, err := ed.tree.Payload(challengeBlock)
	if err != nil {
		return nil, nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, nil, newErr("layout_changed")
	}
	groups, ok := rootMap[challengeGroups].([]any)
	if !ok {
		return nil, nil, newErr("layout_changed")
	}
	defs := d.Map("challenge_data", "CHALLENGES")
	rows := []map[string]any{}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		entries, _ := group[challengeEntries].([]any)
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			id, err := refID(entry[challengeIDCol])
			if err != nil {
				return nil, nil, err
			}
			specRaw, hasSpec := defs[idKey(id)]
			spec, _ := specRaw.([]any)
			title := d.Name(id)
			category := "Other"
			if hasSpec && len(spec) >= 3 {
				title = toString(spec[2])
				if len(spec) > 1 {
					category = toString(spec[1])
				}
			}
			done, _ := entry[challengeDoneCol].(bool)
			actions := []map[string]any{}
			if !hasSpec || !done {
				if hasSpec {
					actions = append(actions, d.action("challenge", d.translated("完成挑战", "Complete challenge"), map[string]any{
						"id": int64(id),
					}, nil, true))
				}
			}
			rows = append(rows, d.row(title, dartNumString(entry[challengeDoneCol]), rowOptions{
				actions:     actions,
				category:    category,
				hasCategory: true,
			}))
		}
	}
	tools := []map[string]any{
		d.action("challenges_all", d.translated("完成全部已命名挑战", "Complete named challenges"), nil, nil, true),
	}
	return rows, tools, nil
}

func refOrZero(v any) uint32 {
	if v == nil {
		return 0
	}
	id, err := refID(v)
	if err != nil {
		return 0
	}
	return id
}

// syncChallengeTrackers is the port of GameEditor._syncChallengeTrackers.
func (ed *editor) syncChallengeTrackers(groups []any, counts map[string]int64, total int64) {
	d := ed.data
	newValues := map[uint32]int64{0: total}
	for name := range d.Map("challenges", "GROUP_TEXT") {
		newValues[hashName(name)] = counts[name]
	}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		entries, _ := group[challengeEntries].([]any)
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			tracker, ok := entry[challengeTrackerCol].(map[string]any)
			if !ok {
				continue
			}
			parts := []any{tracker}
			if refOrZero(tracker["$type"]) == challengeTrailerType {
				if list, ok := tracker["$0xa0f018c6"].([]any); ok {
					parts = list
				} else {
					parts = nil
				}
			}
			for _, partRaw := range parts {
				part, ok := partRaw.(map[string]any)
				if !ok || refOrZero(part["$type"]) != challengePartType {
					continue
				}
				reference, ok := part[challengeRefCol].(map[string]any)
				if !ok {
					continue
				}
				base := refOrZero(reference[challengeRefBase])
				item := refOrZero(reference[challengeRefItem])
				scope := refOrZero(reference[challengeRefScope])
				if base == hashName("ChallengesCompleted") {
					if value, has := newValues[item]; has && (scope == 0 || scope == hashName("Story000")) {
						part[challengeTrackerValue] = value
					}
				}
			}
		}
	}
}

func float32Round(f float64) float64 { return float64(float32(f)) }

func (ed *editor) applyChallenges(wanted map[uint32]bool) error {
	if len(wanted) == 0 {
		return nil
	}
	d := ed.data
	defs := d.Map("challenge_data", "CHALLENGES")
	for id := range wanted {
		if _, ok := defs[idKey(id)]; !ok {
			return newErr("bad_request")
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
	counts := map[string]int64{}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		entries, _ := group[challengeEntries].([]any)
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]any)
			if !ok {
				continue
			}
			id, err := refID(entry[challengeIDCol])
			if err != nil {
				return err
			}
			specRaw, hasSpec := defs[idKey(id)]
			if wanted[id] {
				entry[challengeDoneCol] = true
				if _, has := entry[challengeTrackerCol]; has {
					var empty any = map[string]any{"$type": "0x209f39e2"}
					if v := d.Value("challenges", "EMPTY_TRACKER"); v != nil {
						empty = v
					}
					entry[challengeTrackerCol] = cloneValue(empty)
				}
			}
			if hasSpec {
				if done, ok := entry[challengeDoneCol].(bool); ok && done {
					if spec, ok := specRaw.([]any); ok && len(spec) > 1 {
						counts[toString(spec[1])]++
					}
				}
			}
		}
	}
	var total int64
	for _, n := range counts {
		total += n
	}
	ed.syncChallengeTrackers(groups, counts, total)
	stats, err := ed.statistics()
	if err != nil {
		return err
	}
	for _, r := range stats {
		stat := strings.ToLower(toString(r["stat"]))
		item := toString(r["item"])
		scope := strings.ToLower(toString(r["scope"]))
		if stat == "challengescompleted" && (scope == "story000" || scope == "scope 0") {
			var value any = total
			if item != "" {
				if c, ok := counts[item]; ok {
					value = c
				} else {
					value = r["value"]
				}
			}
			index, _ := asInt(r["index"])
			if err := ed.setStat(toString(r["table"]), int(index), value); err != nil {
				return err
			}
		}
		if stat == "totalprogressmade" && strings.ToLower(item) == "challengescompleted" {
			capped := total
			if capped > 70 {
				capped = 70
			}
			inner := float32Round(float64(capped) / 70.0)
			value := float32Round(inner * 100.0)
			index, _ := asInt(r["index"])
			if err := ed.setStat(toString(r["table"]), int(index), value); err != nil {
				return err
			}
		}
	}
	return nil
}

func (ed *editor) applyChallengeAction(v map[string]any, all bool) error {
	if all {
		wanted := map[uint32]bool{}
		for key := range ed.data.Map("challenge_data", "CHALLENGES") {
			n, err := strconv.ParseInt(key, 10, 64)
			if err != nil {
				continue
			}
			wanted[toUint32(n)] = true
		}
		return ed.applyChallenges(wanted)
	}
	id, err := intField(v, "id", nil, nil)
	if err != nil {
		return err
	}
	return ed.applyChallenges(map[uint32]bool{toUint32(id): true})
}

var _ = fmt.Sprintf
