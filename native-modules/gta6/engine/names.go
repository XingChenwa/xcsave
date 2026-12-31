package xcengine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// NameData holds the display-only dictionaries exported by
// scripts/generate_engine_assets.py from lib/src/game_name_zh.dart and
// lib/src/data/*.dart (see extras["nameData"]).
type NameData struct {
	PhraseZh            map[string]string
	WordZh              map[string]string
	IdentifierZh        map[string]string
	IdentKinds          [][2]string
	VehicleClassZh      map[string]string
	WeaponCategoryZh    map[string]string
	StatKindZh          map[string]string
	StatIndexZh         map[int64]string
	StatSpecialLabelsZh map[string]string
	RegionZh            map[uint32]string
	MapRegionNames      map[uint32]string
	StatIndexNames      map[int64]string
	ItemNames           map[uint32]string
	GarmentHashes       map[uint32]bool
	ExtraVehicleModels  []vehicleModel
	ConditionCapacities [][]any // [key, index, statItem, label]
	ConditionFitness    [][]any // [key, kind, label, levelKey, pointsKey, max]
	ConditionOwners     [][]any // [name, payloadKey]
}

type vehicleModel struct {
	ID       uint32
	Name     string
	Class    string
	Internal string
}

var (
	baseSpecSuffixRe   = regexp.MustCompile(`_base_spec_item$`)
	weaponDefaultRe    = regexp.MustCompile(`(?i)_default$`)
	vehiclePrefixRe    = regexp.MustCompile(`(?i)^PROG_VEHICLES_`)
	fallbackStatLabel  = regexp.MustCompile(`^(Stat|Item|Scope|Outfit|Character) (\d+)$`)
	slotVehicleNameRe  = regexp.MustCompile(`^slotid_vehicle_(\d+)$`)
	mapAreaRegionKeyRe = regexp.MustCompile(`^region_`)
)

func loadNameData(raw any) *NameData {
	out := &NameData{
		PhraseZh:            map[string]string{},
		WordZh:              map[string]string{},
		IdentifierZh:        map[string]string{},
		VehicleClassZh:      map[string]string{},
		WeaponCategoryZh:    map[string]string{},
		StatKindZh:          map[string]string{},
		StatIndexZh:         map[int64]string{},
		StatSpecialLabelsZh: map[string]string{},
		RegionZh:            map[uint32]string{},
		MapRegionNames:      map[uint32]string{},
		StatIndexNames:      map[int64]string{},
		ItemNames:           map[uint32]string{},
		GarmentHashes:       map[uint32]bool{},
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return out
	}
	strMap := func(key string) map[string]string {
		res := map[string]string{}
		if mm, ok := m[key].(map[string]any); ok {
			for k, v := range mm {
				if s, ok := v.(string); ok {
					res[k] = s
				}
			}
		}
		return res
	}
	intMap := func(key string) map[int64]string {
		res := map[int64]string{}
		if mm, ok := m[key].(map[string]any); ok {
			for k, v := range mm {
				n, err := strconv.ParseInt(k, 10, 64)
				if err != nil {
					continue
				}
				if s, ok := v.(string); ok {
					res[n] = s
				}
			}
		}
		return res
	}
	u32Map := func(key string) map[uint32]string {
		res := map[uint32]string{}
		if mm, ok := m[key].(map[string]any); ok {
			for k, v := range mm {
				n, err := strconv.ParseUint(k, 10, 32)
				if err != nil {
					continue
				}
				if s, ok := v.(string); ok {
					res[uint32(n)] = s
				}
			}
		}
		return res
	}
	out.PhraseZh = strMap("phraseZh")
	out.WordZh = strMap("wordZh")
	out.IdentifierZh = strMap("identifierZh")
	out.VehicleClassZh = strMap("vehicleClassZh")
	out.WeaponCategoryZh = strMap("weaponCategoryZh")
	out.StatKindZh = strMap("statKindZh")
	out.StatSpecialLabelsZh = strMap("statSpecialLabelsZh")
	out.StatIndexZh = intMap("statIndexZh")
	out.StatIndexNames = intMap("statIndexNames")
	out.RegionZh = u32Map("regionZh")
	out.MapRegionNames = u32Map("mapRegionNames")
	out.ItemNames = u32Map("itemNames")
	if list, ok := m["identKindZh"].([]any); ok {
		for _, raw := range list {
			pair, ok := raw.([]any)
			if !ok || len(pair) < 2 {
				continue
			}
			out.IdentKinds = append(out.IdentKinds, [2]string{toString(pair[0]), toString(pair[1])})
		}
	}
	if list, ok := m["garmentHashes"].([]any); ok {
		for _, raw := range list {
			if n, ok := asInt(raw); ok {
				out.GarmentHashes[toUint32(n)] = true
			}
		}
	}
	if list, ok := m["extraVehicleModels"].([]any); ok {
		for _, raw := range list {
			row, ok := raw.([]any)
			if !ok || len(row) < 3 {
				continue
			}
			id, _ := asInt(row[0])
			internal := ""
			if len(row) > 3 {
				internal = toString(row[3])
			}
			out.ExtraVehicleModels = append(out.ExtraVehicleModels, vehicleModel{
				ID:       toUint32(id),
				Name:     toString(row[1]),
				Class:    toString(row[2]),
				Internal: internal,
			})
		}
	}
	copyRows := func(key string) [][]any {
		var res [][]any
		if list, ok := m[key].([]any); ok {
			for _, raw := range list {
				if row, ok := raw.([]any); ok {
					res = append(res, row)
				}
			}
		}
		return res
	}
	out.ConditionCapacities = copyRows("conditionCapacities")
	out.ConditionFitness = copyRows("conditionFitness")
	out.ConditionOwners = copyRows("conditionOwners")
	return out
}

// ---------- generic phrase helpers (game_name_zh.dart) ----------

func (d *Data) editorLocalizedZh(text string) string {
	if text == "" {
		return ""
	}
	zh := d.TextZh(text)
	if zh == text {
		return ""
	}
	return zh
}

func cleanWordKey(word string) string {
	lower := strings.ToLower(word)
	var b strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '\'' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isAllDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isHanRune(r rune) bool { return r >= 0x3400 && r <= 0x9fff }

func joinMixedZh(parts []string) string {
	var b strings.Builder
	for i, part := range parts {
		if i > 0 {
			prev := parts[i-1]
			bothHan := false
			if prev != "" && part != "" {
				pr := []rune(prev)
				cr := []rune(part)
				bothHan = isHanRune(pr[len(pr)-1]) && isHanRune(cr[0])
			}
			if !bothHan {
				b.WriteByte(' ')
			}
		}
		b.WriteString(part)
	}
	return b.String()
}

func (d *Data) gamePhraseZh(english string) (string, bool) {
	text := strings.TrimSpace(english)
	if text == "" {
		return "", false
	}
	if v, ok := d.Names.PhraseZh[strings.ToLower(text)]; ok {
		return v, true
	}
	spaced := splitEnglishWords(text)
	if v, ok := d.Names.PhraseZh[strings.ToLower(spaced)]; ok {
		return v, true
	}
	if shared := d.editorLocalizedZh(text); shared != "" {
		return shared, true
	}
	if shared := d.editorLocalizedZh(spaced); shared != "" {
		return shared, true
	}
	words := strings.Split(spaced, " ")
	parts := make([]string, 0, len(words))
	changed := false
	for _, word := range words {
		if zh, ok := d.Names.WordZh[cleanWordKey(word)]; ok {
			parts = append(parts, zh)
			changed = true
		} else {
			parts = append(parts, word)
		}
	}
	if !changed {
		return "", false
	}
	return joinMixedZh(parts), true
}

func (d *Data) gameNameZh(english string) string {
	if zh, ok := d.gamePhraseZh(english); ok {
		return zh
	}
	return english
}

func (d *Data) gamePhraseStrictZh(english string) (string, bool) {
	text := strings.TrimSpace(english)
	if text == "" {
		return "", false
	}
	if v, ok := d.Names.PhraseZh[strings.ToLower(text)]; ok {
		return v, true
	}
	if v, ok := d.Names.PhraseZh[strings.ToLower(splitEnglishWords(text))]; ok {
		return v, true
	}
	if shared := d.editorLocalizedZh(text); shared != "" {
		return shared, true
	}
	words := strings.Split(splitEnglishWords(text), " ")
	parts := make([]string, 0, len(words))
	for _, word := range words {
		key := cleanWordKey(word)
		if key == "" || isAllDigits(key) {
			parts = append(parts, word)
			continue
		}
		zh, ok := d.Names.WordZh[key]
		if !ok {
			return "", false
		}
		parts = append(parts, zh)
	}
	return joinMixedZh(parts), true
}

func (d *Data) gameNameWithEnglishLabel(english string) any {
	zh, ok := d.gamePhraseStrictZh(english)
	if !ok || zh == english {
		return english
	}
	return map[string]any{"zh": zh + "（" + english + "）", "en": english}
}

func (d *Data) vehicleClassZh(classId string) string {
	if v, ok := d.Names.VehicleClassZh[strings.ToUpper(classId)]; ok {
		return v
	}
	stripped := vehiclePrefixRe.ReplaceAllString(classId, "")
	return d.gameNameZh(strings.ReplaceAll(stripped, "_", " "))
}

func (d *Data) vehicleClassEnglish(classId string) string {
	text := strings.ToLower(strings.ReplaceAll(vehiclePrefixRe.ReplaceAllString(classId, ""), "_", " "))
	if text == "" {
		return ""
	}
	words := strings.Split(text, " ")
	for i, word := range words {
		if word == "" {
			continue
		}
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

func (d *Data) weaponCategoryZh(category string) string {
	if v, ok := d.Names.WeaponCategoryZh[strings.ToLower(category)]; ok {
		return v
	}
	return d.gameNameZh(strings.ReplaceAll(category, "_", " "))
}

func (d *Data) statKindZh(kind string) string {
	if v, ok := d.Names.StatKindZh[strings.ToLower(kind)]; ok {
		return v
	}
	return d.gameNameZh(kind)
}

// ---------- vehicle models ----------

func (d *Data) allVehicleModels() []vehicleModel {
	if d.vehicleModels != nil {
		return d.vehicleModels
	}
	seen := map[uint32]bool{}
	var out []vehicleModel
	for _, raw := range d.List("vehicle_models_data", "ALL_VEHICLE_MODELS") {
		row, ok := raw.([]any)
		if !ok || len(row) < 3 {
			continue
		}
		idRaw, _ := asInt(row[0])
		id := toUint32(idRaw)
		internal := ""
		if len(row) > 3 {
			internal = toString(row[3])
		}
		out = append(out, vehicleModel{ID: id, Name: toString(row[1]), Class: toString(row[2]), Internal: internal})
		seen[id] = true
	}
	for _, m := range d.Names.ExtraVehicleModels {
		if seen[m.ID] {
			continue
		}
		out = append(out, m)
	}
	d.vehicleModels = out
	return out
}

func (d *Data) vehicleModelClass(item uint32) string {
	hash := item & 0xffffffff
	for _, m := range d.allVehicleModels() {
		if m.ID == hash {
			return m.Class
		}
	}
	return ""
}

func (d *Data) vehicleModelEnglish(item uint32) string {
	hash := item & 0xffffffff
	for _, m := range d.allVehicleModels() {
		if m.ID == hash {
			return m.Name
		}
	}
	return d.itemDisplayEnglish(hash)
}

// ---------- item names / kinds ----------

func (d *Data) readableIdentifier(ident string) string {
	lower := strings.ToLower(ident)
	if strings.HasPrefix(lower, "vehiclespec_") {
		internal := baseSpecSuffixRe.ReplaceAllString(lower[len("vehiclespec_"):], "")
		for _, m := range d.allVehicleModels() {
			if strings.ToLower(m.Internal) == internal {
				return m.Name
			}
		}
		return strings.ReplaceAll(internal, "_", " ")
	}
	if strings.HasPrefix(lower, "weaponspec_") {
		rest := weaponDefaultRe.ReplaceAllString(ident[len("weaponspec_"):], "")
		return splitEnglishWords(rest)
	}
	if strings.HasPrefix(lower, "slotid_") {
		return "slot " + strings.ReplaceAll(ident[len("slotid_"):], "_", " ")
	}
	return splitEnglishWords(ident)
}

func (d *Data) itemDisplayEnglish(item uint32) string {
	hash := item & 0xffffffff
	key := idKey(hash)
	if game, ok := d.Map("names", "GAME_TEXT")[key].(string); ok && game != "" {
		return game
	}
	if known, ok := d.Names.ItemNames[hash]; ok && known != "" {
		return known
	}
	if text, ok := d.Map("text_labels_data", "ENGLISH")[key].(string); ok && text != "" {
		return text
	}
	if ident, ok := d.Map("names", "NAMES")[key].(string); ok && ident != "" {
		if direct, ok := d.Names.IdentifierZh[strings.ToLower(ident)]; ok {
			return direct
		}
		return d.readableIdentifier(ident)
	}
	name := d.Name(hash)
	if strings.HasPrefix(name, "0x") || strings.HasPrefix(name, "0X") {
		return "物品 " + strings.ToUpper(name[2:])
	}
	return d.readableIdentifier(name)
}

func (d *Data) itemKindZh(item uint32) string {
	hash := item & 0xffffffff
	ident := strings.ToLower(toString(d.Map("names", "NAMES")[idKey(hash)]))
	for _, entry := range d.Names.IdentKinds {
		if strings.HasPrefix(ident, entry[0]) {
			return entry[1]
		}
	}
	if classId := d.vehicleModelClass(hash); classId != "" {
		return d.vehicleClassZh(classId)
	}
	if d.Names.GarmentHashes[hash] {
		return "服装"
	}
	if _, ok := d.Names.ItemNames[hash]; ok {
		return "物品"
	}
	return ""
}

func (d *Data) itemTitle(item uint32) any {
	english := d.itemDisplayEnglish(item)
	if english == "" {
		if kind := d.itemKindZh(item); kind != "" {
			return kind
		}
		return "物品 " + strings.ToUpper(hashHex(item & 0xffffffff)[2:])
	}
	return d.gameNameWithEnglishLabel(english)
}

func (d *Data) slotNameZh(slot string) string {
	lower := strings.ToLower(slot)
	if strings.HasPrefix(lower, "0x") {
		return "槽位 " + strings.ToUpper(slot[2:])
	}
	if m := slotVehicleNameRe.FindStringSubmatch(lower); m != nil {
		return "载具车位 " + m[1]
	}
	named := map[string]string{
		"slotid_owned_weapons_0":         "武器栏位 0",
		"slotid_owned_weapons_1":         "武器栏位 1",
		"slotid_ammo":                    "弹药栏位",
		"slotid_currency_cash_container": "现金容器栏位",
		"slotid_garage":                  "车库栏位",
		"slotid_property":                "房产栏位",
		"slotid_banks":                   "银行栏位",
		"slotid_safehouse_storage":       "藏身处仓库栏位",
		"slotid_safehouse_storage_0":     "藏身处仓库栏位 0",
	}
	if hit, ok := named[lower]; ok {
		return hit
	}
	if strings.HasPrefix(lower, "slotid_vmod_") {
		return "车辆改装栏位"
	}
	if strings.HasPrefix(lower, "slotid_weaponmod_") {
		return "武器改装栏位"
	}
	if strings.HasPrefix(lower, "slotid_") {
		rest := strings.ReplaceAll(lower[len("slotid_"):], "_", " ")
		if zh, ok := d.gamePhraseZh(rest); ok {
			return "槽位 " + zh
		}
		return "槽位 " + rest
	}
	if zh, ok := d.gamePhraseZh(slot); ok {
		return zh
	}
	return slot
}

func (d *Data) itemCategoryEnglish(kind string, item uint32, label string) string {
	text := strings.ToLower(label)
	ident := strings.ToLower(toString(d.Map("names", "NAMES")[idKey(item&0xffffffff)]))
	groups := func(key string) [][]any {
		var out [][]any
		for _, raw := range d.List("item_groups", key) {
			if row, ok := raw.([]any); ok {
				out = append(out, row)
			}
		}
		return out
	}
	if kind == "storage" {
		if strings.HasPrefix(ident, "consumable_food") {
			return "Food"
		}
		if strings.HasPrefix(ident, "consumable_drink") {
			return "Drinks"
		}
		if strings.HasPrefix(ident, "consumable_pocket") {
			return "Health & boosts"
		}
		pocket := groups("_POCKET")
		if len(pocket) > 0 && len(pocket[0]) > 1 {
			if words, ok := pocket[0][1].([]any); ok {
				for _, w := range words {
					if strings.Contains(text, toString(w)) {
						return "Health & boosts"
					}
				}
			}
		}
		return "Other"
	}
	table := groups("_POCKET")
	if kind == "tool" {
		table = groups("_TOOL")
	}
	for _, group := range table {
		if len(group) < 2 {
			continue
		}
		words, ok := group[1].([]any)
		if !ok {
			continue
		}
		for _, w := range words {
			if strings.Contains(text, toString(w)) {
				return toString(group[0])
			}
		}
	}
	return "Other"
}

func (d *Data) itemCategoryZh(kind string, item uint32, label string) string {
	return d.gameNameZh(d.itemCategoryEnglish(kind, item, label))
}

// ---------- statistics titles ----------

func (d *Data) scopeNameZh(scopeText string) string {
	lower := strings.ToLower(scopeText)
	switch lower {
	case "total", "story000":
		return "总计"
	case "lucia", "charlucia":
		return "Lucia"
	case "jason", "charjason":
		return "Jason"
	}
	if zh, ok := d.gamePhraseStrictZh(scopeText); ok {
		return zh
	}
	return scopeText
}

func (d *Data) friendlyHashName(hash *uint32) string {
	if hash == nil {
		return ""
	}
	key := idKey(*hash)
	if game, ok := d.Map("names", "GAME_TEXT")[key].(string); ok && game != "" {
		return game
	}
	if text, ok := d.Map("text_labels_data", "ENGLISH")[key].(string); ok && text != "" {
		return text
	}
	if english, ok := d.Map("hashdb_names_data", "ENGLISH")[key].(string); ok && english != "" {
		return english
	}
	return ""
}

func (d *Data) displayStatName(label string, statHash *uint32, index *int, zh bool) string {
	fallback := fallbackStatLabel.FindStringSubmatch(label)
	if fallback == nil {
		if !zh {
			return label
		}
		if v, ok := d.Names.StatSpecialLabelsZh[strings.ToLower(label)]; ok {
			return v
		}
		if v, ok := d.gamePhraseStrictZh(label); ok {
			return v
		}
		return label
	}
	number, err := strconv.Atoi(fallback[2])
	if err != nil {
		return label
	}
	friendly := d.friendlyHashName(statHash)
	if friendly != "" {
		if !zh {
			return friendly
		}
		if v, ok := d.Names.StatIndexZh[int64(number)]; ok {
			return v
		}
		if v, ok := d.gamePhraseStrictZh(friendly); ok {
			return v
		}
		return friendly
	}
	if english, ok := d.Names.StatIndexNames[int64(number)]; ok {
		if zh {
			if v, ok := d.Names.StatIndexZh[int64(number)]; ok {
				return v
			}
			return d.gameNameZh(english)
		}
		return english
	}
	if zh {
		return "统计 " + strconv.Itoa(number)
	}
	return label
}

func (d *Data) statTitle(stat map[string]any) (string, string) {
	label := strings.TrimSpace(toString(stat["label"]))
	if label == "" {
		label = strings.TrimSpace(toString(stat["stat"]))
	}
	itemText := toString(stat["itemText"])
	var indexPtr *int
	if n, ok := asInt(stat["index"]); ok {
		v := int(n)
		indexPtr = &v
	}
	var hashPtr *uint32
	if h, ok := asInt(stat["statHash"]); ok {
		v := toUint32(h)
		hashPtr = &v
	}
	zhLabel, enLabel := "", ""
	if label != "" {
		zhLabel = d.displayStatName(label, hashPtr, indexPtr, true)
		enLabel = d.displayStatName(label, hashPtr, indexPtr, false)
	}
	if zhLabel == "" {
		number := ""
		if indexPtr != nil {
			number = " " + strconv.Itoa(*indexPtr)
		}
		zhLabel = "统计" + number
		enLabel = "Statistics" + number
	}
	if itemText == "" {
		return zhLabel, enLabel
	}
	zhItem := itemText
	if zh, ok := d.gamePhraseStrictZh(itemText); ok {
		zhItem = zh
	}
	return zhLabel + " · " + zhItem, enLabel + " · " + itemText
}

func dartNumString(v any) string {
	switch x := v.(type) {
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		return formatDartDouble(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		return x
	case nil:
		return "null"
	}
	return fmt.Sprint(v)
}

func (d *Data) statSubtitle(stat map[string]any) (string, string) {
	scope := toString(stat["scopeText"])
	value := dartNumString(stat["value"])
	kind := toString(stat["kind"])
	zhKind, enKind := "", ""
	if kind != "" {
		zhKind = " · " + d.statKindZh(kind)
		enKind = " · " + kind
	}
	return d.scopeNameZh(scope) + " · " + value + zhKind, scope + " · " + value + enKind
}

// ---------- map names ----------

func (d *Data) readableRegionIdentifier(raw string) string {
	ident := mapAreaRegionKeyRe.ReplaceAllString(raw, "")
	words := strings.Split(splitEnglishWords(ident), " ")
	for i, w := range words {
		if w == "" {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

func (d *Data) mapRegionEnglish(id uint32) (string, bool) {
	hash := id & 0xffffffff
	if known, ok := d.Names.MapRegionNames[hash]; ok {
		return known, true
	}
	raw := d.Name(hash)
	if !strings.HasPrefix(raw, "0x") && !strings.HasPrefix(raw, "0X") {
		return d.readableRegionIdentifier(raw), true
	}
	return "", false
}

func (d *Data) mapRegionTitle(spec []any) (string, string) {
	idRaw, _ := asInt(spec[0])
	id := toUint32(idRaw)
	name := ""
	if len(spec) > 1 {
		name = strings.TrimSpace(toString(spec[1]))
	}
	english := name
	if english == "" {
		if e, ok := d.mapRegionEnglish(id); ok {
			english = e
		}
	}
	if english == "" {
		hex := fmt.Sprintf("%08X", id)
		return "区域 " + hex, "Region " + hex
	}
	zh, ok := d.Names.RegionZh[id]
	if !ok {
		zh = d.gameNameZh(english)
	}
	return zh, english
}

func (d *Data) mapAreaTitle(id uint32) any {
	raw := d.Name(id & 0xffffffff)
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		hex := fmt.Sprintf("%08X", uint32(id))
		return map[string]any{"zh": "区块 " + hex, "en": "Area " + hex}
	}
	return d.gameNameWithEnglishLabel(raw)
}

func (d *Data) mapAreaLabel(id uint32) any {
	return d.mapAreaTitle(id)
}
