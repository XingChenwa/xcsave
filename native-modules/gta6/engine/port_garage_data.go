package xcengine

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// The Dart sidecar preserves JSON map insertion order (Dart LinkedHashMap), and
// the garage views iterate catalogue maps (models, builds, properties, editions)
// in that order. Go maps are unordered, so the catalogue's insertion order is
// read once from the raw asset file and cached per assets directory.
type garageOrder struct {
	tables    map[string][]string
	slotOrder map[string][]string // model key -> slot suffix order (nested "slots")
}

var garageOrderCache sync.Map // assetsDir -> *garageOrder

func garageWantedOrderTable(name string) bool {
	switch name {
	case "models", "builds", "properties", "editions", "slots", "slotLabels",
		"partLabels", "shopItems", "policeSpecs", "policeEquipment", "mounts",
		"skeletons", "departments":
		return true
	}
	return false
}

// garageConsumeValue consumes one complete JSON value from the token stream.
func garageConsumeValue(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		for dec.More() {
			if _, err := dec.Token(); err != nil {
				return err
			}
			if err := garageConsumeValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := garageConsumeValue(dec); err != nil {
				return err
			}
		}
		_, err = dec.Token()
		return err
	}
	return nil
}

// garageReadObjectKeys consumes one JSON value and returns the key order when
// that value is an object (nil otherwise).
func garageReadObjectKeys(dec *json.Decoder) ([]string, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return nil, nil
	}
	switch delim {
	case '[':
		for dec.More() {
			if err := garageConsumeValue(dec); err != nil {
				return nil, err
			}
		}
		_, err := dec.Token()
		return nil, err
	case '{':
		var keys []string
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyToken.(string)
			keys = append(keys, key)
			if err := garageConsumeValue(dec); err != nil {
				return nil, err
			}
		}
		if _, err := dec.Token(); err != nil { // closing '}'
			return nil, err
		}
		return keys, nil
	}
	return nil, nil
}

// garageReadSlotsOrder consumes the nested "slots" table, returning each model's
// slot suffix order.
func garageReadSlotsOrder(dec *json.Decoder) (map[string][]string, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, newErr("layout_changed")
	}
	out := map[string][]string{}
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, err
		}
		modelKey, _ := keyToken.(string)
		keys, err := garageReadObjectKeys(dec)
		if err != nil {
			return nil, err
		}
		if keys != nil {
			out[modelKey] = keys
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return out, nil
}

func garageLoadOrder(assetsDir string) (*garageOrder, error) {
	if cached, ok := garageOrderCache.Load(assetsDir); ok {
		return cached.(*garageOrder), nil
	}
	raw, err := readMaybeGzip(filepath.Join(assetsDir, "garage_catalogue.json.gz"))
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, newErr("layout_changed")
	}
	order := &garageOrder{tables: map[string][]string{}, slotOrder: map[string][]string{}}
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := keyToken.(string)
		switch {
		case key == "slots":
			slots, err := garageReadSlotsOrder(dec)
			if err != nil {
				return nil, err
			}
			order.slotOrder = slots
			keys := make([]string, 0, len(slots))
			for modelKey := range slots {
				keys = append(keys, modelKey)
			}
			order.tables["slots"] = keys
		case garageWantedOrderTable(key):
			keys, err := garageReadObjectKeys(dec)
			if err != nil {
				return nil, err
			}
			order.tables[key] = keys
		default:
			if err := garageConsumeValue(dec); err != nil {
				return nil, err
			}
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	garageOrderCache.Store(assetsDir, order)
	return order, nil
}

func (ed *editor) garageCatalogueOrder() *garageOrder {
	if ed.engine == nil || ed.engine.assetsDir == "" {
		return nil
	}
	order, err := garageLoadOrder(ed.engine.assetsDir)
	if err != nil {
		return nil
	}
	return order
}

// ---------- catalogue accessors (Dart _garageMap / _garageData helpers) ----------

// garageObj mirrors _garageMap: only maps pass through, everything else is an
// empty map.
func garageObj(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

// garageMaps mirrors _garageMaps: list entries that are maps, in order.
func garageMaps(value any) []map[string]any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, raw := range list {
		if m, ok := raw.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func (ed *editor) garageData() map[string]any {
	return garageObj(ed.data.JSON["garageCatalogue"])
}

func (ed *editor) garageTable(name string) map[string]any {
	return garageObj(ed.garageData()[name])
}

func (ed *editor) garageTableOrder(name string) []string {
	if order := ed.garageCatalogueOrder(); order != nil {
		if keys, ok := order.tables[name]; ok {
			return keys
		}
	}
	table := ed.garageTable(name)
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (ed *editor) garageModels() map[string]any      { return ed.garageTable("models") }
func (ed *editor) garageBuilds() map[string]any      { return ed.garageTable("builds") }
func (ed *editor) garageProperties() map[string]any  { return ed.garageTable("properties") }
func (ed *editor) garageEditions() map[string]any    { return ed.garageTable("editions") }
func (ed *editor) garageSlots() map[string]any       { return ed.garageTable("slots") }
func (ed *editor) garageShopItems() map[string]any   { return ed.garageTable("shopItems") }
func (ed *editor) garagePoliceSpecs() map[string]any { return ed.garageTable("policeSpecs") }

func (ed *editor) garageSlotLabels() map[string]any  { return ed.garageTable("slotLabels") }
func (ed *editor) garagePartLabels() map[string]any  { return ed.garageTable("partLabels") }
func (ed *editor) garagePoliceEquip() map[string]any { return ed.garageTable("policeEquipment") }
func (ed *editor) garageMounts() map[string]any      { return ed.garageTable("mounts") }
func (ed *editor) garageSkeletons() map[string]any   { return ed.garageTable("skeletons") }
func (ed *editor) garageDepartments() map[string]any { return ed.garageTable("departments") }
func (ed *editor) garageNameRows() []map[string]any  { return garageMaps(ed.garageData()["names"]) }
func (ed *editor) garageRoofBars() []any             { list, _ := ed.garageData()["roofBars"].([]any); return list }
func (ed *editor) garageUpgradeSpecs() map[string]any {
	return ed.data.Map("vehicle_upgrades", "UPGRADES")
}

// garageOrderedMaps returns the maps of a catalogue table in file order.
func (ed *editor) garageOrderedMaps(table string) []map[string]any {
	source := ed.garageTable(table)
	keys := ed.garageTableOrder(table)
	seen := make(map[string]bool, len(keys))
	out := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		seen[key] = true
		if value, ok := source[key].(map[string]any); ok {
			out = append(out, value)
		}
	}
	var extra []string
	for key := range source {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		if value, ok := source[key].(map[string]any); ok {
			out = append(out, value)
		}
	}
	return out
}

type garageEntry struct {
	key   string
	value map[string]any
}

// garageOrderedEntries returns a catalogue table's (key, map) entries in file
// order (Dart's map.entries iteration order).
func (ed *editor) garageOrderedEntries(table string) []garageEntry {
	source := ed.garageTable(table)
	keys := ed.garageTableOrder(table)
	seen := make(map[string]bool, len(keys))
	out := make([]garageEntry, 0, len(keys))
	for _, key := range keys {
		seen[key] = true
		if value, ok := source[key].(map[string]any); ok {
			out = append(out, garageEntry{key: key, value: value})
		}
	}
	var extra []string
	for key := range source {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		if value, ok := source[key].(map[string]any); ok {
			out = append(out, garageEntry{key: key, value: value})
		}
	}
	return out
}

// ---------- typed value helpers (catalogue ints are int64 from our JSON parser) ----------

func garageInt(value any) (int64, bool) { return asInt(value) }

func garageU32(value any) (uint32, bool) {
	n, ok := asInt(value)
	if !ok {
		return 0, false
	}
	return toUint32(n), true
}

func garageString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

// garageHash mirrors _garageHash: an int or an 8-digit hex string identifies a
// part/model; anything else is invalid.
func garageHash(value any) (uint32, error) {
	var parsed *int64
	switch v := value.(type) {
	case string:
		if garageHex8Re.MatchString(v) {
			var n int64
			for _, r := range strings.ToLower(v) {
				n <<= 4
				switch {
				case r >= '0' && r <= '9':
					n += int64(r - '0')
				case r >= 'a' && r <= 'f':
					n += int64(r-'a') + 10
				}
			}
			parsed = &n
		}
	default:
		if n, ok := asInt(value); ok {
			parsed = &n
		}
	}
	if parsed == nil || *parsed < 0 || *parsed > 0xffffffff {
		return 0, newErr("bad_value", "车辆数据中的编号无效")
	}
	return toUint32(*parsed), nil
}

// garageIntField mirrors game_editor.dart's integer(v, key, min, max): accepts
// JSON ints or decimal strings, rejects everything else.
func garageIntField(v map[string]any, key string, min, max *int64) (int64, error) {
	value, has := v[key]
	if !has {
		return 0, newErr("bad_value", key)
	}
	parsed, ok := toInt64(value)
	if !ok || (min != nil && parsed < *min) || (max != nil && parsed > *max) {
		return 0, newErr("bad_value", key)
	}
	return parsed, nil
}

func garageIntMinMax(v map[string]any, key string, min, max int64) (int64, error) {
	return garageIntField(v, key, &min, &max)
}

// garageOrderedEntriesOf iterates an arbitrary nested catalogue map (e.g. one
// model's slot table) in the given key order, appending any keys missing from
// the recorded order in sorted order.
func garageOrderedEntriesOf(source map[string]any, order []string) []garageEntry {
	seen := make(map[string]bool, len(order))
	out := make([]garageEntry, 0, len(order))
	for _, key := range order {
		seen[key] = true
		if value, ok := source[key].(map[string]any); ok {
			out = append(out, garageEntry{key: key, value: value})
		}
	}
	var extra []string
	for key := range source {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		if value, ok := source[key].(map[string]any); ok {
			out = append(out, garageEntry{key: key, value: value})
		}
	}
	return out
}

// garageSlotEntries returns one model's slot suffix -> spec entries in file
// order (Dart `_garageSlots['${modelId}'].entries`).
func (ed *editor) garageSlotEntries(modelID uint32) []garageEntry {
	raw, ok := ed.garageSlots()[idKey(modelID)]
	if !ok {
		return nil
	}
	slots, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	var order []string
	if catalogue := ed.garageCatalogueOrder(); catalogue != nil {
		order = catalogue.slotOrder[idKey(modelID)]
	}
	return garageOrderedEntriesOf(slots, order)
}
