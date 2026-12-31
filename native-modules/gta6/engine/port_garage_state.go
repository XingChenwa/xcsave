package xcengine

import (
	"encoding/json"
	"math"
	"sort"
	"sync"
)

// Vehicle-table value keys (game_garage.dart constants).
const (
	garageGVImpound   = "$0x3ac987de"
	garageGVPark      = "$0xc63eb2eb"
	garageGVSerial    = "$0x851442d9"
	garageGVBits      = "$0x28ce0fff"
	garageGVOwner     = "$0xfb1eff6a"
	garageGVProperty  = "$0xb4ca9f4d"
	garageGVRepair    = "$0xa0481ea1"
	garageGVValid     = "$0x953769aa"
	garageGVRadio     = "$0x6a775761"
	garageNameOpt1Key = "$0xa4605006" // saveKey(hashName("NameOptions1"))
	garageNameOpt2Key = "$0xb62af39b" // saveKey(hashName("NameOptions2"))
)

var (
	garageOmitParts = map[uint32]bool{
		0xbcd8a25f: true,
		0x3a402c7e: true,
		0x41c9fac3: true,
	}
	garageTrackerParts = map[uint32]bool{
		0xbcd8a25f: true,
		0x3a402c7e: true,
		0x499debec: true,
		0x6cfddd3e: true,
	}
	garageTrackerItems = map[uint32]bool{
		0x2650b00f: true,
		0x24532939: true,
	}
	garageSignedColumns = map[string]bool{
		garageGVImpound:      true,
		garageGVPark:         true,
		garageGVSerial:       true,
		garagePayloadRefKey:  true,
		garageGVOwner:        true,
		garageGVProperty:     true,
		garageNamedPresetKey: true,
		garageGVRadio:        true,
	}
)

// garageJSONInt converts an integer-typed JSON/action value; unlike asInt it
// also accepts uint32/uint64 values built in Go code.
func garageJSONInt(value any) (int64, bool) {
	switch x := value.(type) {
	case uint32:
		return int64(x), true
	case uint64:
		if x <= math.MaxInt64 {
			return int64(x), true
		}
		return 0, false
	}
	return asInt(value)
}

func garageIsInt(value any) bool {
	_, ok := garageJSONInt(value)
	return ok
}

func garageContainsInt(list []any, target int64) bool {
	for _, raw := range list {
		if n, ok := garageJSONInt(raw); ok && n == target {
			return true
		}
	}
	return false
}

// ---------- per-Apply-request retired identifiers ----------
//
// Dart's GameInventory keeps `_retiredIdentifiers` for one editor instance and
// `bin/xcengine.dart` builds a fresh editor for every apply request. The Go
// engine reuses the cached inventory across requests, so removed GUIDs are
// remembered per inventory until the slot bytes change (each finished Apply
// replaces slot.Bytes with a freshly allocated slice, which marks the next
// request).
type garageInvState struct {
	slotFirst *byte
	slotLen   int
	retired   map[int64]bool
}

var garageBatchStates = struct {
	mu sync.Mutex
	m  map[*Inventory]*garageInvState
}{m: map[*Inventory]*garageInvState{}}

func (ed *editor) garageBatch() *garageInvState {
	var first *byte
	slotLen := 0
	if ed.slot != nil {
		slotLen = len(ed.slot.Bytes)
		if slotLen > 0 {
			first = &ed.slot.Bytes[0]
		}
	}
	states := &garageBatchStates
	states.mu.Lock()
	defer states.mu.Unlock()
	if current, ok := states.m[ed.inv]; ok && current.slotFirst == first && current.slotLen == slotLen {
		return current
	}
	next := &garageInvState{slotFirst: first, slotLen: slotLen, retired: map[int64]bool{}}
	if len(states.m) > 32 {
		for key := range states.m {
			if len(states.m) <= 16 {
				break
			}
			delete(states.m, key)
		}
	}
	states.m[ed.inv] = next
	return next
}

func (ed *editor) garageRetired() map[int64]bool { return ed.garageBatch().retired }

// ---------- inventory group / column helpers ----------

func (ed *editor) garageGroup(groupIndex int64) (map[string]any, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	if groupIndex < 0 || int(groupIndex) >= len(groups) {
		return nil, newErr("layout_changed")
	}
	group, ok := groups[groupIndex].(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return group, nil
}

func (ed *editor) garageTableFor(car InvRecord) (map[string]any, error) {
	group, err := ed.garageGroup(car.Group)
	if err != nil {
		return nil, err
	}
	table, ok := group[car.Table].(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return table, nil
}

// garageValue mirrors _garageValue: raw u32 value of a vehicle-table column.
func (ed *editor) garageValue(car InvRecord, key string) (uint32, error) {
	table, err := ed.garageTableFor(car)
	if err != nil {
		return 0, err
	}
	if _, has := table[key]; !has {
		return 0, nil
	}
	values, err := column(table, key)
	if err != nil {
		return 0, err
	}
	if car.Index < 0 || car.Index >= len(values) {
		return 0, newErr("layout_changed")
	}
	if !garageIsInt(values[car.Index]) {
		return 0, newErr("layout_changed")
	}
	n, _ := garageJSONInt(values[car.Index])
	return toUint32(n), nil
}

// garageColumnInteger mirrors _garageColumnInteger.
func garageColumnInteger(values []any, value int64, signed bool) (int64, error) {
	if signed && value >= 0 && value <= 0xffffffff {
		anyBig := false
		for _, raw := range values {
			if n, ok := garageJSONInt(raw); ok && n > 0x7fffffff {
				anyBig = true
				break
			}
		}
		if !anyBig {
			if value > 0x7fffffff {
				return value - 0x100000000, nil
			}
			return value, nil
		}
	}
	return signedLike(values, value)
}

func garageIsSignedColumn(key string) bool {
	return garageSignedColumns[key] || key == garageNameOpt1Key || key == garageNameOpt2Key
}

// garageSet mirrors _garageSet: write one vehicle-table column cell, creating
// the whole column from the owner (or item) template when create is true.
func (ed *editor) garageSet(car InvRecord, key string, value any, create bool) error {
	table, err := ed.garageTableFor(car)
	if err != nil {
		return err
	}
	if _, has := table[key]; !has {
		if !create {
			return newErr("layout_changed")
		}
		var template any
		if ownerValue, ok := table[garageGVOwner]; ok {
			template = cloneValue(ownerValue)
		} else {
			template = cloneValue(table[itemCol])
		}
		guidCols, err := column(table, guidCol)
		if err != nil {
			return err
		}
		zeros := make([]any, len(guidCols))
		for i := range zeros {
			zeros[i] = int64(0)
		}
		if templateMap, ok := template.(map[string]any); ok {
			templateMap["$data"] = zeros
			table[key] = templateMap
		} else {
			table[key] = zeros
		}
	}
	values, err := column(table, key)
	if err != nil {
		return err
	}
	guidCols, err := column(table, guidCol)
	if err != nil {
		return err
	}
	if len(values) != len(guidCols) {
		return newErr("layout_changed")
	}
	if car.Index < 0 || car.Index >= len(values) {
		return newErr("layout_changed")
	}
	if n, ok := garageJSONInt(value); ok {
		converted, err := garageColumnInteger(values, n, garageIsSignedColumn(key))
		if err != nil {
			return err
		}
		values[car.Index] = converted
	} else {
		values[car.Index] = value
	}
	if wrapper, ok := table[key].(map[string]any); ok {
		wrapper["$data"] = values
	} else {
		table[key] = values
	}
	return nil
}

func (ed *editor) garageSetInt(car InvRecord, key string, value int64, create bool) error {
	return ed.garageSet(car, key, value, create)
}

func (ed *editor) garageSetBool(car InvRecord, key string, value bool, create bool) error {
	return ed.garageSet(car, key, value, create)
}

// garageReindex returns the current inventory records (Dart inventory.records()).
func (ed *editor) garageRecords() ([]InvRecord, error) { return ed.inv.records() }

func (ed *editor) garageRecord(group, uid int64) (InvRecord, error) {
	return ed.inv.record(group, uid)
}

func (ed *editor) garageChildren(group, uid int64) ([]InvRecord, error) {
	return ed.inv.children(group, uid)
}

// ---------- inventory insert / remove / move (game_inventory.dart ports) ----------

// garageInsert mirrors GameInventory.insert, returning the created GUIDs.
func (ed *editor) garageInsert(groupIndex, parent int64, nodes []map[string]any, retired map[int64]bool) ([]int64, error) {
	inv := ed.inv
	groups, err := inv.groups()
	if err != nil {
		return nil, err
	}
	if groupIndex < 0 || int(groupIndex) >= len(groups) {
		return nil, newErr("layout_changed")
	}
	group, ok := groups[groupIndex].(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	seq, err := inv.walk(group)
	if err != nil {
		return nil, err
	}
	atIndex, err := inv.subtreeEnd(group, seq, parent)
	if err != nil {
		return nil, err
	}
	records, err := inv.records()
	if err != nil {
		return nil, err
	}
	used := map[int64]bool{}
	for _, r := range records {
		used[r.UID] = true
	}
	for id := range retired {
		used[id] = true
	}
	for _, rawGroup := range groups {
		gm, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		parents, err := column(gm, parentList)
		if err != nil {
			return nil, err
		}
		for _, p := range parents {
			if n, ok := garageJSONInt(p); ok {
				used[n] = true
			}
		}
	}
	var added []int64
	var newEntries []tableEntry
	var place func(node map[string]any, parentUID int64) error
	place = func(node map[string]any, parentUID int64) error {
		tableName := toString(node["table"])
		tableRaw, has := group[tableName]
		if !has {
			return newErr("layout_changed")
		}
		tableMap, ok := tableRaw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		guid, err := nextInventoryIdentifier(used)
		if err != nil {
			return err
		}
		used[guid] = true
		parents, err := columnCreate(group, parentList)
		if err != nil {
			return err
		}
		if !garageContainsInt(parents, parentUID) {
			parents = append(parents, parentUID)
			if wrapper, ok := group[parentList].(map[string]any); ok {
				wrapper["$data"] = parents
			} else {
				group[parentList] = parents
			}
		}
		parentIndex := -1
		for i, p := range parents {
			if n, ok := garageJSONInt(p); ok && n == parentUID {
				parentIndex = i
				break
			}
		}
		if parentIndex < 0 {
			return newErr("layout_changed")
		}
		item, ok := garageJSONInt(node["item"])
		if !ok {
			return newErr("layout_changed")
		}
		slot, _ := garageJSONInt(node["slot"])
		qty := int64(1)
		if q, ok := garageJSONInt(node["qty"]); ok {
			qty = q
		}
		flag, _ := node["flag"].(bool)
		values := map[string]any{
			guidCol:     guid,
			parentCol:   int64(parentIndex),
			itemCol:     item,
			slotCol:     slot,
			quantityCol: qty,
			flagCol:     flag,
		}
		if extra, ok := node["extra"].(map[string]any); ok {
			for key, value := range extra {
				values[key] = value
			}
		}
		var cols []string
		for key, value := range tableMap {
			if _, ok := value.(map[string]any); ok {
				cols = append(cols, key)
				continue
			}
			if _, ok := value.([]any); ok {
				cols = append(cols, key)
			}
		}
		sort.Strings(cols)
		for _, key := range cols {
			if _, has := values[key]; !has {
				return newErr("layout_changed", "Unknown inventory column; nothing inserted")
			}
		}
		guidCols, err := column(tableMap, guidCol)
		if err != nil {
			return err
		}
		count := len(guidCols)
		for _, key := range cols {
			col, err := columnCreate(tableMap, key)
			if err != nil {
				return err
			}
			if len(col) != count {
				return newErr("layout_changed")
			}
			value := values[key]
			if n, ok := garageJSONInt(value); ok && key != guidCol && key != parentCol && key != quantityCol {
				signed, err := signedLike(col, n)
				if err != nil {
					return err
				}
				value = signed
			}
			col = append(col, value)
			if wrapper, ok := tableMap[key].(map[string]any); ok {
				wrapper["$data"] = col
			} else {
				tableMap[key] = col
			}
		}
		newEntries = append(newEntries, tableEntry{table: tableName, index: count})
		added = append(added, guid)
		switch children := node["children"].(type) {
		case []any:
			for _, raw := range children {
				child, ok := raw.(map[string]any)
				if !ok {
					return newErr("layout_changed")
				}
				if err := place(child, guid); err != nil {
					return err
				}
			}
		case []map[string]any:
			for _, child := range children {
				if err := place(child, guid); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, node := range nodes {
		if err := place(node, parent); err != nil {
			return nil, err
		}
	}
	newSeq := make([]tableEntry, 0, len(seq)+len(newEntries))
	newSeq = append(newSeq, seq[:atIndex]...)
	newSeq = append(newSeq, newEntries...)
	newSeq = append(newSeq, seq[atIndex:]...)
	if err := inv.relayout(group, newSeq); err != nil {
		return nil, err
	}
	return added, nil
}

func garageAssignColumn(table map[string]any, key string, values []any) {
	if wrapper, ok := table[key].(map[string]any); ok {
		wrapper["$data"] = values
	} else {
		table[key] = values
	}
}

// garageRemoveSubtree mirrors GameInventory.removeSubtree.
func (ed *editor) garageRemoveSubtree(groupIndex, uid int64, retired map[int64]bool) error {
	inv := ed.inv
	groups, err := inv.groups()
	if err != nil {
		return err
	}
	if groupIndex < 0 || int(groupIndex) >= len(groups) {
		return newErr("layout_changed")
	}
	group, ok := groups[groupIndex].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	sequence, err := inv.walk(group)
	if err != nil {
		return err
	}
	start := -1
	for i, entry := range sequence {
		u, err := inv.uidAt(group, entry)
		if err != nil {
			return err
		}
		if u == uid {
			start = i
			break
		}
	}
	if start < 0 {
		return newErr("selection_changed")
	}
	end, err := inv.subtreeEnd(group, sequence, uid)
	if err != nil {
		return err
	}
	removed := map[tableEntry]bool{}
	removedIDs := map[int64]bool{}
	for _, entry := range sequence[start:end] {
		removed[entry] = true
		u, err := inv.uidAt(group, entry)
		if err != nil {
			return err
		}
		removedIDs[u] = true
	}
	mapping := map[tableEntry]tableEntry{}
	for _, name := range inventoryTables {
		rawTable, has := group[name]
		if !has {
			continue
		}
		table, ok := rawTable.(map[string]any)
		if !ok {
			continue
		}
		guidCols, err := column(table, guidCol)
		if err != nil {
			return err
		}
		count := len(guidCols)
		keep := make([]int, 0, count)
		for index := 0; index < count; index++ {
			if !removed[tableEntry{table: name, index: index}] {
				keep = append(keep, index)
			}
		}
		for newIndex, oldIndex := range keep {
			mapping[tableEntry{table: name, index: oldIndex}] = tableEntry{table: name, index: newIndex}
		}
		for key := range table {
			rawValue := table[key]
			if _, ok := rawValue.(map[string]any); !ok {
				if _, ok := rawValue.([]any); !ok {
					continue
				}
			}
			values, err := column(table, key)
			if err != nil {
				return err
			}
			if len(values) != count {
				return newErr("layout_changed")
			}
			retained := make([]any, len(keep))
			for i, index := range keep {
				retained[i] = values[index]
			}
			garageAssignColumn(table, key, retained)
		}
	}
	parentValues, err := column(group, parentList)
	if err != nil {
		return err
	}
	used := map[int64]bool{}
	for _, name := range inventoryTables {
		rawTable, has := group[name]
		if !has {
			continue
		}
		table, ok := rawTable.(map[string]any)
		if !ok {
			continue
		}
		parents, err := column(table, parentCol)
		if err != nil {
			return err
		}
		for _, raw := range parents {
			n, ok := garageJSONInt(raw)
			if !ok {
				return newErr("layout_changed")
			}
			used[n] = true
		}
	}
	oldIndices := make([]int, 0, len(used))
	for index := 0; index < len(parentValues); index++ {
		if used[int64(index)] {
			oldIndices = append(oldIndices, index)
		}
	}
	if len(oldIndices) != len(used) {
		return newErr("layout_changed")
	}
	indices := make(map[int64]int64, len(oldIndices))
	retainedParents := make([]any, len(oldIndices))
	for newIndex, oldIndex := range oldIndices {
		indices[int64(oldIndex)] = int64(newIndex)
		retainedParents[newIndex] = parentValues[oldIndex]
	}
	garageAssignColumn(group, parentList, retainedParents)
	for _, name := range inventoryTables {
		rawTable, has := group[name]
		if !has {
			continue
		}
		table, ok := rawTable.(map[string]any)
		if !ok {
			continue
		}
		parents, err := column(table, parentCol)
		if err != nil {
			return err
		}
		for index := range parents {
			old, ok := garageJSONInt(parents[index])
			if !ok {
				return newErr("layout_changed")
			}
			mapped, ok := indices[old]
			if !ok {
				return newErr("layout_changed")
			}
			parents[index] = mapped
		}
		garageAssignColumn(table, parentCol, parents)
	}
	nextSeq := make([]tableEntry, 0, len(sequence))
	for _, entry := range sequence {
		if removed[entry] {
			continue
		}
		mapped, ok := mapping[entry]
		if !ok {
			return newErr("layout_changed")
		}
		nextSeq = append(nextSeq, mapped)
	}
	if err := inv.relayout(group, nextSeq); err != nil {
		return err
	}
	for id := range removedIDs {
		retired[id] = true
	}
	return nil
}

// garageMove mirrors GameInventory.move: re-parent one inventory row and place
// its whole subtree at the end of the new parent's subtree.
func (ed *editor) garageMove(groupIndex, uid, parentUID int64) error {
	if uid == parentUID {
		return newErr("bad_request")
	}
	inv := ed.inv
	groups, err := inv.groups()
	if err != nil {
		return err
	}
	if groupIndex < 0 || int(groupIndex) >= len(groups) {
		return newErr("layout_changed")
	}
	group, ok := groups[groupIndex].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	seq, err := inv.walk(group)
	if err != nil {
		return err
	}
	start := -1
	for i, entry := range seq {
		u, err := inv.uidAt(group, entry)
		if err != nil {
			return err
		}
		if u == uid {
			start = i
			break
		}
	}
	if start < 0 {
		return newErr("layout_changed")
	}
	end, err := inv.subtreeEnd(group, seq, uid)
	if err != nil {
		return err
	}
	moving := append([]tableEntry(nil), seq[start:end]...)
	seq = append(seq[:start], seq[end:]...)
	position, err := inv.subtreeEnd(group, seq, parentUID)
	if err != nil {
		return err
	}
	parents, err := columnCreate(group, parentList)
	if err != nil {
		return err
	}
	if !garageContainsInt(parents, parentUID) {
		parents = append(parents, parentUID)
		if wrapper, ok := group[parentList].(map[string]any); ok {
			wrapper["$data"] = parents
		} else {
			group[parentList] = parents
		}
	}
	parentIndex := -1
	for i, p := range parents {
		if n, ok := garageJSONInt(p); ok && n == parentUID {
			parentIndex = i
			break
		}
	}
	if parentIndex < 0 {
		return newErr("layout_changed")
	}
	first := moving[0]
	tableRaw, has := group[first.table]
	if !has {
		return newErr("layout_changed")
	}
	table, ok := tableRaw.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	col, err := column(table, parentCol)
	if err != nil {
		return err
	}
	if first.index < 0 || first.index >= len(col) {
		return newErr("layout_changed")
	}
	col[first.index] = int64(parentIndex)
	garageAssignColumn(table, parentCol, col)
	nextSeq := make([]tableEntry, 0, len(seq)+len(moving))
	nextSeq = append(nextSeq, seq[:position]...)
	nextSeq = append(nextSeq, moving...)
	nextSeq = append(nextSeq, seq[position:]...)
	return inv.relayout(group, nextSeq)
}

// ---------- small result helpers used by actions ----------

func garageBoolField(v map[string]any, key string) bool {
	value, ok := v[key].(bool)
	return ok && value
}

func garageBoolFieldDefault(v map[string]any, key string, fallback bool) bool {
	if raw, has := v[key]; has {
		if value, ok := raw.(bool); ok {
			return value
		}
	}
	return fallback
}

func garageCloneMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for k, v := range source {
		out[k] = cloneValue(v)
	}
	return out
}

func garageStringList(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, raw := range list {
		out = append(out, toString(raw))
	}
	return out
}

// garageJsonInt64 is a tiny alias used where Dart builds int values.
func garageJsonInt64(n int64) any { return n }

var _ = json.Number("")
