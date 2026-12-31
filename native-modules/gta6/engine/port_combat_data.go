package xcengine

// Shared data / inventory helpers for the combat port (game_combat.dart).
// These are port_combat_* helpers only used by port_combat.go; they live in a
// separate file to keep the action logic readable.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Save keys used by the legacy combat editor.
const (
	cwDamage         = "$0x4b22373a"
	cwAttach         = "$0xc0251e62"
	cwMode           = "$0x73d707b5"
	cwLocations      = "$0xce559722"
	cwSources        = "$0x37cd3fc1"
	cwFavourite      = "$0xc84eb3e9"
	cwAvailable      = "$0x0882cd47"
	cwSpecial        = "$0x590ad213"
	combatHistoryCol = "$0x62edb0ef"
)

var combatWeaponTable = inventoryTables[2]

// combatEquipmentHashRe matches the raw 8-hex equipment labels the game uses
// for unnamed parts (see _combatEquipmentLabel).
var combatEquipmentHashRe = regexp.MustCompile(`^[0-9a-f]{8}$`)

// ---------- combat catalogue (ordered like the Dart JSON maps) ----------

type combatEntry struct {
	Key   string
	Value map[string]any
}

type combatCatalogue struct {
	raw       map[string]any
	weapons   []combatEntry
	equipment []combatEntry
	ammo      []combatEntry
	awards    []combatEntry

	weaponMap map[string]map[string]any
	equipMap  map[string]map[string]any
	ammoMap   map[string]map[string]any
	awardMap  map[string]map[string]any
}

func (c *combatCatalogue) empty() bool {
	return c == nil || len(c.raw) == 0
}

var combatCatalogueCache sync.Map // *Data -> *combatCatalogue

func (ed *editor) combatCatalogue() *combatCatalogue {
	if ed == nil || ed.data == nil {
		return &combatCatalogue{}
	}
	if cached, ok := combatCatalogueCache.Load(ed.data); ok {
		return cached.(*combatCatalogue)
	}
	cat := buildCombatCatalogue(ed)
	actual, _ := combatCatalogueCache.LoadOrStore(ed.data, cat)
	return actual.(*combatCatalogue)
}

func buildCombatCatalogue(ed *editor) *combatCatalogue {
	cat := &combatCatalogue{
		weaponMap: map[string]map[string]any{},
		equipMap:  map[string]map[string]any{},
		ammoMap:   map[string]map[string]any{},
		awardMap:  map[string]map[string]any{},
	}
	raw, _ := ed.data.JSON["combatCatalogue"].(map[string]any)
	cat.raw = raw
	if raw == nil {
		return cat
	}
	// The catalogue is loaded by Data.LoadData as an unordered map, but the
	// views and actions iterate it in JSON order (Dart LinkedHashMap). Recover
	// the original key order from the asset file once per Data instance.
	order := map[string][]string{}
	if ed.engine != nil {
		if file, err := readMaybeGzip(filepath.Join(ed.engine.assetsDir, "combat_catalogue.json.gz")); err == nil {
			for _, section := range []string{"weapons", "equipment", "ammo", "awards"} {
				if keys, err := combatJSONObjectKeys(file, section); err == nil {
					order[section] = keys
				}
			}
		}
	}
	for _, section := range []string{"weapons", "equipment", "ammo", "awards"} {
		sub, _ := raw[section].(map[string]any)
		keys := order[section]
		if len(keys) == 0 {
			keys = sortedCombatKeys(sub)
		}
		seen := map[string]bool{}
		entries := make([]combatEntry, 0, len(sub))
		add := func(key string) {
			if seen[key] {
				return
			}
			seen[key] = true
			value, has := sub[key]
			if !has {
				return
			}
			m, ok := value.(map[string]any)
			if !ok {
				return
			}
			entries = append(entries, combatEntry{Key: key, Value: m})
		}
		for _, key := range keys {
			add(key)
		}
		// Defensive: include keys the raw scan missed, in deterministic order.
		for _, key := range sortedCombatKeys(sub) {
			add(key)
		}
		switch section {
		case "weapons":
			cat.weapons = entries
			for _, e := range entries {
				cat.weaponMap[e.Key] = e.Value
			}
		case "equipment":
			cat.equipment = entries
			for _, e := range entries {
				cat.equipMap[e.Key] = e.Value
			}
		case "ammo":
			cat.ammo = entries
			for _, e := range entries {
				cat.ammoMap[e.Key] = e.Value
			}
		case "awards":
			cat.awards = entries
			for _, e := range entries {
				cat.awardMap[e.Key] = e.Value
			}
		}
	}
	return cat
}

func sortedCombatKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// combatJSONObjectKeys scans raw JSON and returns the keys of the object at
// targetPath in file order. Used to mirror Dart's LinkedHashMap iteration for
// tables that Data stores as Go maps.
func combatJSONObjectKeys(raw []byte, target ...string) ([]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var out []string
	if err := combatScanJSON(decoder, nil, target, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func combatScanJSON(decoder *json.Decoder, path, target []string, out *[]string) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		matches := len(path) == len(target)
		if matches {
			for i := range target {
				if path[i] != target[i] {
					matches = false
					break
				}
			}
		}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, _ := keyToken.(string)
			if matches {
				*out = append(*out, key)
			}
			if err := combatScanJSON(decoder, append(path, key), target, out); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case '[':
		index := 0
		for decoder.More() {
			if err := combatScanJSON(decoder, append(path, strconv.Itoa(index)), target, out); err != nil {
				return err
			}
			index++
		}
		_, err = decoder.Token()
		return err
	}
	return nil
}

// ---------- research AMMO definitions (fallback ammo_* actions) ----------

type combatAmmoDef struct {
	Key  string
	Item int64
	Spec []any
}

var combatResearchAmmoCache sync.Map // *Data -> []combatAmmoDef

func (ed *editor) combatResearchAmmo() []combatAmmoDef {
	if ed == nil || ed.data == nil {
		return nil
	}
	if cached, ok := combatResearchAmmoCache.Load(ed.data); ok {
		return cached.([]combatAmmoDef)
	}
	defs := ed.data.Map("research", "AMMO")
	var order []string
	if ed.engine != nil {
		if file, err := readMaybeGzip(filepath.Join(ed.engine.assetsDir, "game_data.json.gz")); err == nil {
			if keys, err := combatJSONObjectKeys(file, "constants", "research", "AMMO"); err == nil {
				order = keys
			}
		}
	}
	if len(order) == 0 {
		order = sortedCombatKeys(defs)
	}
	seen := map[string]bool{}
	out := make([]combatAmmoDef, 0, len(defs))
	add := func(key string) {
		if seen[key] {
			return
		}
		seen[key] = true
		spec, ok := defs[key].([]any)
		if !ok || len(spec) < 2 {
			return
		}
		item, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return
		}
		out = append(out, combatAmmoDef{Key: key, Item: item, Spec: spec})
	}
	for _, key := range order {
		add(key)
	}
	for _, key := range sortedCombatKeys(defs) {
		add(key)
	}
	actual, _ := combatResearchAmmoCache.LoadOrStore(ed.data, out)
	return actual.([]combatAmmoDef)
}

// ---------- catalogue lookups / labels ----------

func (ed *editor) combatWeaponSpec(id int64) map[string]any {
	spec := ed.combatCatalogue().weaponMap[strconv.FormatInt(id, 10)]
	if spec == nil {
		return map[string]any{}
	}
	return spec
}

func (ed *editor) combatEquipmentSpec(id int64) map[string]any {
	spec := ed.combatCatalogue().equipMap[strconv.FormatInt(id, 10)]
	if spec == nil {
		return map[string]any{}
	}
	return spec
}

func (ed *editor) combatAmmoSpec(id int64) map[string]any {
	spec := ed.combatCatalogue().ammoMap[strconv.FormatInt(id, 10)]
	if spec == nil {
		return map[string]any{}
	}
	return spec
}

// combatGunLabel ports _combatGunLabel.
func (ed *editor) combatGunLabel(id int64) string {
	label := toString(ed.combatWeaponSpec(id)["label"])
	if label == "" || strings.HasPrefix(label, "weaponspec_") {
		return ed.data.itemDisplayEnglish(toUint32(id))
	}
	return label
}

// combatEquipmentLabel ports _combatEquipmentLabel.
func (ed *editor) combatEquipmentLabel(id int64) string {
	label := toString(ed.combatEquipmentSpec(id)["label"])
	if label == "" || combatEquipmentHashRe.MatchString(label) || strings.HasPrefix(label, "weapon") {
		return ed.data.itemDisplayEnglish(toUint32(id))
	}
	return label
}

// combatAmmoDisplayEnglish ports ammoDisplayEnglish: the save's ammo table
// may store an internal id ("pistol"); resolve it to the game's own name.
func (ed *editor) combatAmmoDisplayEnglish(item int64, fallback string) string {
	text := strings.TrimSpace(fallback)
	if text == "" || strings.Contains(text, " ") {
		return text
	}
	return ed.data.itemDisplayEnglish(toUint32(item))
}

// combatVisualItem ports _visualItem.
func (ed *editor) combatVisualItem(kind string, item int64, detail bool) map[string]any {
	group := "weapons"
	if kind == "vehicle" {
		group = "vehicles"
	}
	var image any
	if art, ok := ed.data.JSON["editorArt"].(map[string]any); ok {
		if items, ok := art[group].(map[string]any); ok {
			if value, has := items[strconv.FormatInt(item, 10)]; has {
				image = value
			}
		}
	}
	out := map[string]any{
		"kind":  kind,
		"item":  item,
		"image": image,
	}
	if detail {
		out["detail"] = true
	}
	return out
}

// ---------- combat views' owner / gun helpers ----------

func (ed *editor) combatGuns(group *int64) ([]InvRecord, error) {
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	var out []InvRecord
	for _, r := range records {
		if r.Table != combatWeaponTable {
			continue
		}
		if group != nil && r.Group != *group {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// combatOwners ports _combatOwners: pocket places (characters) filtered by
// group; selected == -1 or nil selects both characters.
func (ed *editor) combatOwners(selected int64) ([]place, error) {
	places, err := ed.inv.places("pocket")
	if err != nil {
		return nil, err
	}
	if selected == -1 {
		return places, nil
	}
	out := make([]place, 0, len(places))
	for _, p := range places {
		if p.Group == selected {
			out = append(out, p)
		}
	}
	return out, nil
}

// combatRecipients ports _combatRecipients.
func (ed *editor) combatRecipients(v map[string]any) ([]place, error) {
	group := int64(-1)
	if raw, has := v["group"]; has && raw != nil {
		parsed, err := intField(v, "group", nil, nil)
		if err != nil {
			return nil, err
		}
		group = parsed
	}
	owners, err := ed.combatOwners(group)
	if err != nil {
		return nil, err
	}
	if len(owners) == 0 {
		return nil, newErr("bad_value", "请选择有效的角色")
	}
	return owners, nil
}

// combatGun ports _combatGun.
func (ed *editor) combatGun(v map[string]any) (InvRecord, error) {
	group, err := intField(v, "group", nil, nil)
	if err != nil {
		return InvRecord{}, err
	}
	uid, err := intField(v, "uid", nil, nil)
	if err != nil {
		return InvRecord{}, err
	}
	gun, err := ed.inv.record(group, uid)
	if err != nil {
		return InvRecord{}, err
	}
	if gun.Table != combatWeaponTable {
		return InvRecord{}, newErr("bad_request")
	}
	owners, err := ed.combatOwners(gun.Group)
	if err != nil {
		return InvRecord{}, err
	}
	if len(owners) == 0 {
		return InvRecord{}, newErr("bad_request")
	}
	return gun, nil
}

// combatEquipped ports _combatEquipped.
func (ed *editor) combatEquipped(row InvRecord) (bool, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return false, err
	}
	if row.Group < 0 || int(row.Group) >= len(groups) {
		return false, newErr("layout_changed")
	}
	group, ok := groups[row.Group].(map[string]any)
	if !ok {
		return false, newErr("layout_changed")
	}
	flags, err := column(group[row.Table], flagCol)
	if err != nil {
		return false, err
	}
	if row.Index < 0 || row.Index >= len(flags) {
		return false, newErr("layout_changed")
	}
	value, _ := flags[row.Index].(bool)
	return value, nil
}

// combatFlag ports _combatFlag.
func (ed *editor) combatFlag(row InvRecord, equipped bool) error {
	current, err := ed.inv.record(row.Group, row.UID)
	if err != nil {
		return err
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	if current.Group < 0 || int(current.Group) >= len(groups) {
		return newErr("layout_changed")
	}
	group, ok := groups[current.Group].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	flags, err := column(group[current.Table], flagCol)
	if err != nil {
		return err
	}
	if current.Index < 0 || current.Index >= len(flags) {
		return newErr("layout_changed")
	}
	flags[current.Index] = equipped
	return nil
}

// combatParent ports _combatParent.
func (ed *editor) combatParent(row InvRecord) (int64, bool, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return 0, false, err
	}
	if row.Group < 0 || int(row.Group) >= len(groups) {
		return 0, false, newErr("layout_changed")
	}
	group, ok := groups[row.Group].(map[string]any)
	if !ok {
		return 0, false, newErr("layout_changed")
	}
	parents, err := column(group, parentList)
	if err != nil {
		return 0, false, err
	}
	if row.Parent < 0 || int(row.Parent) >= len(parents) {
		return 0, false, nil
	}
	uid, ok := asInt(parents[row.Parent])
	if !ok {
		return 0, false, nil
	}
	return uid, true, nil
}

// combatBaseKit ports _combatBaseKit.
func (ed *editor) combatBaseKit(gun InvRecord) (*InvRecord, error) {
	spec := ed.combatWeaponSpec(int64(gun.Item))
	kitRaw, hasKit := spec["kit"]
	if !hasKit || kitRaw == nil {
		return nil, nil
	}
	kitID, _ := asInt(kitRaw)
	children, err := ed.inv.children(gun.Group, gun.UID)
	if err != nil {
		return nil, err
	}
	for i := range children {
		child := children[i]
		if child.Table == mainTable && int64(child.Item) == kitID {
			return &child, nil
		}
	}
	return nil, nil
}

// combatPartSlot ports _combatPartSlot.
func (ed *editor) combatPartSlot(part map[string]any, gun uint32) int64 {
	if slots, ok := part["slots"].(map[string]any); ok {
		if value, has := slots[strconv.FormatUint(uint64(gun), 10)]; has {
			if n, ok := asInt(value); ok {
				return n
			}
		}
	}
	n, _ := asInt(part["slot"])
	return n
}

// combatPartsFor ports _combatPartsFor (catalogue equipment order).
func (ed *editor) combatPartsFor(weapon uint32, kind string) []map[string]any {
	var out []map[string]any
	for _, entry := range ed.combatCatalogue().equipment {
		part := entry.Value
		if kind != "" && toString(part["kind"]) != kind {
			continue
		}
		weapons, _ := part["weapons"].([]any)
		found := false
		for _, raw := range weapons {
			if n, ok := asInt(raw); ok && toUint32(n) == weapon {
				found = true
				break
			}
		}
		if found {
			out = append(out, part)
		}
	}
	return out
}

func combatFactoryPairs(spec map[string]any) [][2]int64 {
	raw, _ := spec["factory"].([]any)
	out := make([][2]int64, 0, len(raw))
	for _, item := range raw {
		pair, ok := item.([]any)
		if !ok || len(pair) < 2 {
			continue
		}
		first, _ := asInt(pair[0])
		second, _ := asInt(pair[1])
		out = append(out, [2]int64{first, second})
	}
	return out
}

// combatNodesAny converts typed nodes to the []any shape Inventory.insertNode
// expects for node["children"].
func combatNodesAny(nodes []map[string]any) []any {
	out := make([]any, len(nodes))
	for i, node := range nodes {
		out[i] = node
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func firstKeys(m map[int64]bool, n int) []int64 {
	out := make([]int64, 0, n)
	for key := range m {
		out = append(out, key)
		if len(out) >= n {
			break
		}
	}
	return out
}

// combatFactoryNodes ports _combatFactoryNodes.
func combatFactoryNodes(spec map[string]any) []map[string]any {
	kitRaw, hasKit := spec["kit"]
	if !hasKit || kitRaw == nil {
		return nil
	}
	kit, ok := asInt(kitRaw)
	if !ok || kit == 0 {
		return nil
	}
	kitSlot, _ := asInt(spec["kitSlot"])
	factory := make([]any, 0)
	for _, pair := range combatFactoryPairs(spec) {
		factory = append(factory, map[string]any{
			"table": mainTable,
			"item":  pair[0],
			"slot":  pair[1],
			"qty":   int64(1),
			"flag":  true,
		})
	}
	return []map[string]any{{
		"table":    mainTable,
		"item":     kit,
		"slot":     kitSlot,
		"qty":      int64(1),
		"flag":     true,
		"children": factory,
	}}
}

// ---------- equipped-state helpers used by actions ----------

// combatEquip ports _combatEquip.
func (ed *editor) combatEquip(row InvRecord) error {
	parent, has, err := ed.combatParent(row)
	if err != nil {
		return err
	}
	if !has {
		return newErr("layout_changed")
	}
	siblings, err := ed.inv.children(row.Group, parent)
	if err != nil {
		return err
	}
	for _, sibling := range siblings {
		if sibling.Table == mainTable && sibling.Slot == row.Slot {
			if err := ed.combatFlag(sibling, sibling.UID == row.UID); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- combat editor per-request state (retired ids + initial counts) ----------

type combatEditorState struct {
	retired    map[int64]bool
	hasInitial bool
	initial    []int
}

var combatStateStore = struct {
	mu     sync.Mutex
	states map[*editor]*combatEditorState
}{states: map[*editor]*combatEditorState{}}

func (ed *editor) combatState() *combatEditorState {
	combatStateStore.mu.Lock()
	defer combatStateStore.mu.Unlock()
	if state, ok := combatStateStore.states[ed]; ok {
		return state
	}
	if len(combatStateStore.states) > 256 {
		combatStateStore.states = map[*editor]*combatEditorState{}
	}
	state := &combatEditorState{retired: map[int64]bool{}}
	combatStateStore.states[ed] = state
	return state
}

func (ed *editor) combatForgetState() {
	combatStateStore.mu.Lock()
	delete(combatStateStore.states, ed)
	combatStateStore.mu.Unlock()
}

// combatRollback discards an editor's cached block tree after a failed combat
// action, mirroring the Dart sidecar (which builds a fresh GameEditor per
// apply request and only commits slot bytes when every operation succeeds).
func (ed *editor) combatRollback() {
	if ed != nil && ed.engine != nil && ed.slot != nil {
		delete(ed.engine.states, ed.slot.Name)
	}
	if ed != nil {
		ed.combatForgetState()
	}
}

// ---------- inventory subtree remove / insert with retired identifiers ----------

// combatRemoveSubtree ports GameInventory.removeSubtree. Go's Inventory has no
// remove helper yet, and Dart tracks removed identifiers so later inserts do
// not reuse them (this matters for byte-for-byte parity).
func (ed *editor) combatRemoveSubtree(groupIndex, uid int64) error {
	groups, err := ed.inv.groups()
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
	sequence, err := ed.inv.walk(group)
	if err != nil {
		return err
	}
	start := -1
	for i, entry := range sequence {
		id, err := ed.inv.uidAt(group, entry)
		if err != nil {
			return err
		}
		if id == uid {
			start = i
			break
		}
	}
	if start < 0 {
		return newErr("selection_changed")
	}
	end, err := ed.inv.subtreeEnd(group, sequence, uid)
	if err != nil {
		return err
	}
	removed := map[tableEntry]bool{}
	removedIDs := map[int64]bool{}
	for _, entry := range sequence[start:end] {
		removed[entry] = true
		id, err := ed.inv.uidAt(group, entry)
		if err != nil {
			return err
		}
		removedIDs[id] = true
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
		guids, err := column(table, guidCol)
		if err != nil {
			return err
		}
		count := len(guids)
		if count == 0 {
			// A table with no rows may keep wrapper columns without "$data";
			// rewriting them here would add empty arrays and change the bytes.
			continue
		}
		keep := make([]int, 0, count)
		for index := 0; index < count; index++ {
			if !removed[tableEntry{table: name, index: index}] {
				keep = append(keep, index)
			}
		}
		for newIndex, oldIndex := range keep {
			mapping[tableEntry{table: name, index: oldIndex}] = tableEntry{table: name, index: newIndex}
		}
		for key, value := range table {
			if _, isMap := value.(map[string]any); !isMap {
				if _, isList := value.([]any); !isList {
					continue
				}
			}
			values, err := column(table, key)
			if err != nil {
				return err
			}
			if len(values) != count {
				return newErr("layout_changed", "removeSubtree column length mismatch "+name+"."+key)
			}
			retained := make([]any, 0, len(keep))
			for _, index := range keep {
				retained = append(retained, values[index])
			}
			setColumn(table, key, retained)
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
		for _, value := range parents {
			n, ok := asInt(value)
			if !ok {
				return newErr("layout_changed", "removeSubtree parent is not int")
			}
			used[n] = true
		}
	}
	oldIndices := make([]int, 0, len(parentValues))
	for index := range parentValues {
		if used[int64(index)] {
			oldIndices = append(oldIndices, index)
		}
	}
	if len(oldIndices) != len(used) {
		return newErr("layout_changed", fmt.Sprintf("removeSubtree parent list mismatch used=%d old=%d", len(used), len(oldIndices)))
	}
	indices := make(map[int64]int64, len(oldIndices))
	retainedParents := make([]any, 0, len(oldIndices))
	for newIndex, oldIndex := range oldIndices {
		indices[int64(oldIndex)] = int64(newIndex)
		retainedParents = append(retainedParents, parentValues[oldIndex])
	}
	setColumn(group, parentList, retainedParents)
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
		for index, value := range parents {
			n, ok := asInt(value)
			if !ok {
				return newErr("layout_changed")
			}
			mapped, has := indices[n]
			if !has {
				return newErr("layout_changed")
			}
			parents[index] = mapped
		}
	}
	nextSeq := make([]tableEntry, 0, len(sequence)-len(removed))
	for _, entry := range sequence {
		if removed[entry] {
			continue
		}
		mapped, has := mapping[entry]
		if !has {
			return newErr("layout_changed")
		}
		nextSeq = append(nextSeq, mapped)
	}
	if err := ed.inv.relayout(group, nextSeq); err != nil {
		return err
	}
	state := ed.combatState()
	for id := range removedIDs {
		state.retired[id] = true
	}
	return nil
}

// combatInsert ports GameInventory.insert but also treats identifiers retired
// during this editor request as used, matching Dart's _retiredIdentifiers.
func (ed *editor) combatInsert(groupIndex, parent int64, nodes []map[string]any) error {
	state := ed.combatState()
	groups, err := ed.inv.groups()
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
	seq, err := ed.inv.walk(group)
	if err != nil {
		return err
	}
	atIndex, err := ed.inv.subtreeEnd(group, seq, parent)
	if err != nil {
		return err
	}
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	used := map[int64]bool{}
	for _, r := range records {
		used[r.UID] = true
	}
	for _, raw := range groups {
		gm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		parents, err := column(gm, parentList)
		if err != nil {
			continue
		}
		for _, p := range parents {
			if n, ok := asInt(p); ok {
				used[n] = true
			}
		}
	}
	for id := range state.retired {
		used[id] = true
	}
	var added []int64
	var newEntries []tableEntry
	for _, node := range nodes {
		if err := ed.inv.insertNode(group, node, parent, used, &added, &newEntries); err != nil {
			return err
		}
	}
	newSeq := make([]tableEntry, 0, len(seq)+len(newEntries))
	newSeq = append(newSeq, seq[:atIndex]...)
	newSeq = append(newSeq, newEntries...)
	newSeq = append(newSeq, seq[atIndex:]...)
	return ed.inv.relayout(group, newSeq)
}

// ---------- _garageValidateInventory / _combatBudget ----------

// combatValidateInventory ports _garageValidateInventory (used by combat).
func (ed *editor) combatValidateInventory() error {
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	identities := map[[2]int64]bool{}
	for _, r := range records {
		identity := [2]int64{r.Group, r.UID}
		if identities[identity] {
			return newErr("layout_changed", "库存中存在重复的车辆或物品身份")
		}
		identities[identity] = true
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		parents, err := column(group, parentList)
		if err != nil {
			return err
		}
		order, err := column(group, rowOrder)
		if err != nil {
			return err
		}
		expected := map[int64]bool{}
		for tableIndex, name := range inventoryTables {
			rawTable, has := group[name]
			if !has {
				continue
			}
			table, ok := rawTable.(map[string]any)
			if !ok {
				continue
			}
			guids, err := column(table, guidCol)
			if err != nil {
				return err
			}
			count := len(guids)
			for key, value := range table {
				if _, isMap := value.(map[string]any); !isMap {
					if _, isList := value.([]any); !isList {
						continue
					}
				}
				values, err := column(table, key)
				if err != nil {
					return err
				}
				if len(values) != count {
					return newErr("layout_changed", "库存字段长度不一致")
				}
			}
			parentIndexes, err := column(table, parentCol)
			if err != nil {
				return err
			}
			for _, value := range parentIndexes {
				index, ok := asInt(value)
				if !ok || index < 0 || int(index) >= len(parents) {
					return newErr("layout_changed", "库存父项索引无效")
				}
			}
			for index := 0; index < count; index++ {
				expected[int64((index<<4)|(tableIndex+1))] = true
			}
		}
		if len(order) != len(expected) {
			return newErr("layout_changed", "库存物品顺序损坏")
		}
		seen := map[int64]bool{}
		for _, value := range order {
			code, ok := asInt(value)
			if !ok || !expected[code] || seen[code] {
				return newErr("layout_changed", "库存物品顺序损坏")
			}
			seen[code] = true
		}
	}
	return nil
}

// combatBudget ports _combatBudget.
func (ed *editor) combatBudget() error {
	state := ed.combatState()
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	if !state.hasInitial {
		tree, err := NewTree(ed.slot.Bytes, true)
		if err != nil {
			return err
		}
		original := NewInventory(tree, ed.data)
		records, err := original.records()
		if err != nil {
			return err
		}
		counts := make([]int, len(groups))
		for _, r := range records {
			if r.Group >= 0 && int(r.Group) < len(counts) {
				counts[r.Group]++
			}
		}
		state.initial = counts
		state.hasInitial = true
	}
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	counts := make([]int, len(groups))
	for _, r := range records {
		if r.Group >= 0 && int(r.Group) < len(counts) {
			counts[r.Group]++
		}
	}
	for group := 0; group < len(groups); group++ {
		initial := 0
		if group < len(state.initial) {
			initial = state.initial[group]
		}
		if int64(counts[group]) > maxInt64Of(5492, int64(initial)+300) {
			return newErr("bad_value", "角色库存空间不足，请分批添加或先清理不用的配件")
		}
	}
	return nil
}

// ---------- history / unlock variants / discover ----------

// combatHistoryAdd ports _combatHistoryAdd.
func (ed *editor) combatHistoryAdd(group int64, weapon int64) error {
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	if group < 0 || int(group) >= len(groups) {
		return newErr("layout_changed")
	}
	gm, ok := groups[group].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	history, ok := gm[combatHistoryCol].([]any)
	if !ok {
		return newErr("layout_changed", "角色武器历史结构不受支持")
	}
	target := toUint32(weapon)
	for _, value := range history {
		if id, err := refID(value); err == nil && id == target {
			return nil
		}
	}
	history = append(history, hashRef(target))
	gm[combatHistoryCol] = history
	return nil
}

// combatUnlockVariants ports _combatUnlockVariants.
func (ed *editor) combatUnlockVariants() error {
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return err
	}
	playable := map[int64]bool{}
	for _, owner := range owners {
		playable[owner.Group] = true
	}
	guns, err := ed.combatGuns(nil)
	if err != nil {
		return err
	}
	cat := ed.combatCatalogue()
	owned := map[uint32]bool{}
	for _, gun := range guns {
		if !playable[gun.Group] {
			continue
		}
		spec := ed.combatWeaponSpec(int64(gun.Item))
		baseRaw, hasBase := spec["kit"]
		base, _ := asInt(baseRaw)
		children, err := ed.inv.children(gun.Group, gun.UID)
		if err != nil {
			return err
		}
		for _, kit := range children {
			if kit.Table != mainTable {
				continue
			}
			if hasBase && baseRaw != nil && int64(kit.Item) == base {
				continue
			}
			if toString(cat.equipMap[strconv.FormatUint(uint64(kit.Item), 10)]["kind"]) == "weapon_kit" {
				owned[kit.Item] = true
			}
		}
	}
	for _, block := range []uint32{0x6df5d2cf, 0x7f587594} {
		if !ed.tree.Has(block) {
			continue
		}
		root, err := ed.tree.Payload(block)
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
		seen := map[uint32]bool{}
		for index := range ids {
			id, err := refID(ids[index])
			if err != nil {
				return err
			}
			if seen[id] {
				return newErr("layout_changed")
			}
			seen[id] = true
			if !owned[id] {
				continue
			}
			state, ok := asInt(states[index])
			if !ok {
				return newErr("layout_changed")
			}
			states[index] = state | 15
		}
	}
	return nil
}

// combatDiscover ports _combatDiscover.
func (ed *editor) combatDiscover(id int64) error {
	if !ed.tree.Has(collectionBlock) {
		return nil
	}
	spec := ed.combatWeaponSpec(id)
	name := toString(spec["name"])
	if name == "" || spec["thrown"] == true {
		return nil
	}
	found := false
	for _, entry := range ed.collectionCatalogue() {
		if entry.name == name {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	return ed.applyDiscover([]string{name}, false)
}

// ---------- award columns (legacy list or current columnar layout) ----------

func combatAwardRef(value any) (uint32, bool) {
	if n, ok := asInt(value); ok {
		return toUint32(n), true
	}
	if value == nil {
		return 0, false
	}
	id, err := refID(value)
	if err != nil {
		return 0, false
	}
	return id, true
}

// combatAwardIDs ports _combatAwardIds. The game stores the character's awards
// column as {"$0x1234eb01": {...,"$data":[ids]}, "$0x1085b437": {...}} (a
// columnar typed-array object); older saves used a plain list of maps. The
// legacy Dart code only handled the list form and threw layout_changed on real
// saves; the Go engine accepts both (same approach as rewards.go awardTables).
func (ed *editor) combatAwardIDs(group int64) (map[uint32]bool, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	if group < 0 || int(group) >= len(groups) {
		return map[uint32]bool{}, nil
	}
	gm, ok := groups[group].(map[string]any)
	if !ok {
		return map[uint32]bool{}, nil
	}
	raw, has := gm[awardListCol]
	if !has || raw == nil {
		return map[uint32]bool{}, nil
	}
	out := map[uint32]bool{}
	switch value := raw.(type) {
	case []any:
		for _, entry := range value {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if id, ok := combatAwardRef(m[awardIDCol]); ok {
				out[id] = true
			}
		}
		return out, nil
	case map[string]any:
		ids, err := column(value, awardIDCol)
		if err != nil {
			return nil, newErr("layout_changed")
		}
		if _, err := column(value, awardFlagCol); err != nil {
			return nil, newErr("layout_changed")
		}
		for _, entry := range ids {
			if id, ok := combatAwardRef(entry); ok {
				out[id] = true
			}
		}
		return out, nil
	}
	return nil, newErr("layout_changed")
}

// combatFoundKit ports _combatFoundKit.
func (ed *editor) combatFoundKit(kit InvRecord) (bool, error) {
	ids, err := ed.combatAwardIDs(kit.Group)
	if err != nil {
		return false, err
	}
	award := ed.combatCatalogue().awardMap[strconv.FormatUint(uint64(kit.Item), 10)]
	if award == nil {
		return false, nil
	}
	awardID, ok := asInt(award["award"])
	if !ok {
		return false, nil
	}
	return ids[toUint32(awardID)], nil
}

// combatRecordAward ports the award-bookkeeping part of _combatStandout,
// supporting both the legacy list form and the columnar typed-array form.
func (ed *editor) combatRecordAward(group int64, award uint32) error {
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	if group < 0 || int(group) >= len(groups) {
		return newErr("layout_changed", "奖励拾取记录缺失")
	}
	gm, ok := groups[group].(map[string]any)
	if !ok {
		return newErr("layout_changed", "奖励拾取记录缺失")
	}
	raw, has := gm[awardListCol]
	if !has || raw == nil {
		return newErr("layout_changed", "奖励拾取记录缺失")
	}
	switch value := raw.(type) {
	case []any:
		matches := make([]map[string]any, 0, 1)
		for _, entry := range value {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			id, ok := combatAwardRef(m[awardIDCol])
			if ok && id == award {
				matches = append(matches, m)
			}
		}
		if len(matches) > 1 {
			return newErr("layout_changed")
		}
		if len(matches) == 0 {
			value = append(value, map[string]any{
				awardIDCol:   hashRef(award),
				awardFlagCol: int64(1),
			})
			gm[awardListCol] = value
			return nil
		}
		matches[0][awardFlagCol] = int64(1)
		return nil
	case map[string]any:
		ids, err := column(value, awardIDCol)
		if err != nil {
			return newErr("layout_changed", "奖励拾取记录缺失")
		}
		flags, err := column(value, awardFlagCol)
		if err != nil {
			return newErr("layout_changed", "奖励拾取记录缺失")
		}
		if len(ids) != len(flags) {
			return newErr("layout_changed")
		}
		matches := make([]int, 0, 1)
		for index, entry := range ids {
			if id, ok := combatAwardRef(entry); ok && id == award {
				matches = append(matches, index)
			}
		}
		if len(matches) > 1 {
			return newErr("layout_changed")
		}
		if len(matches) == 0 {
			ids = append(append([]any{}, ids...), int64(award))
			flags = append(append([]any{}, flags...), int64(1))
			setColumn(value, awardIDCol, ids)
			setColumn(value, awardFlagCol, flags)
			return nil
		}
		flags[matches[0]] = int64(1)
		setColumn(value, awardFlagCol, flags)
		return nil
	}
	return newErr("layout_changed", "奖励拾取记录缺失")
}
