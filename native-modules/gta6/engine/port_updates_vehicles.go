package xcengine

import (
	"encoding/binary"
	"hash/crc32"
	"strings"
)

const (
	updatesDiscoverRowsCol = "$0x1b02caf4"
	updatesDiscoverKindCol = "$0x53786a88"
	updatesDiscoverIDsCol  = "$0x872289a1"
	updatesDiscoverFlagCol = "$0x4b621302"
	updatesPayloadRowsCol  = "$0x74b31be3"
	updatesPayloadIDCol    = "$0x1b60404d"
	updatesPayloadDataCol  = "$0x08ccb621"
	updatesPayloadCRCCol   = "$0x5405a4f4"
	updatesVehicleRefCol   = "$0xd65b1f97"
	updatesChallengeBlock  = uint32(0x3000010d)
)

type updatesBinarySection struct {
	Offset int
	Data   []byte
}

func updatesU32(raw []byte, offset int) uint32 {
	return binary.LittleEndian.Uint32(raw[offset : offset+4])
}

func updatesCRC32(raw []byte) uint32 { return crc32.ChecksumIEEE(raw) }

// updatesPayloadBytes ports `Uint8List.fromList(column(row, $0x08ccb621).cast<int>())`.
func updatesPayloadBytes(row map[string]any, viaColumn bool) ([]byte, error) {
	var list []any
	if viaColumn {
		values, _, err := updatesColumnSlot(row, updatesPayloadDataCol, false)
		if err != nil {
			return nil, err
		}
		list = values
	} else {
		holderRaw, has := row[updatesPayloadDataCol]
		if !has || holderRaw == nil {
			return nil, errUpdatesTypeError
		}
		holder, ok := holderRaw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		data, hasData := holder["$data"]
		if !hasData || data == nil {
			return nil, errUpdatesTypeError
		}
		parsed, ok := data.([]any)
		if !ok {
			return nil, errUpdatesTypeError
		}
		list = parsed
	}
	out := make([]byte, len(list))
	for i, raw := range list {
		n, ok := updatesStrictInt(raw)
		if !ok {
			return nil, errUpdatesTypeError
		}
		out[i] = byte(n)
	}
	return out, nil
}

// updatesBinarySections ports _binarySections(row).
func updatesBinarySections(row map[string]any) (map[uint32]updatesBinarySection, error) {
	raw, err := updatesPayloadBytes(row, true)
	if err != nil {
		return nil, err
	}
	crcRaw, hasCRC := row[updatesPayloadCRCCol]
	crcValue, ok := updatesStrictInt(crcRaw)
	if !hasCRC || !ok {
		return nil, errUpdatesTypeError
	}
	if len(raw) < 54 ||
		updatesU32(raw, 0) != uint32(len(raw)) ||
		updatesU32(raw, 4) != 0 ||
		updatesU32(raw, 8) != 10 ||
		updatesU32(raw, 12) != 1 ||
		updatesCRC32(raw) != uint32(crcValue)&0xffffffff {
		return nil, newErr("layout_changed", "Vehicle payload CRC mismatch")
	}
	size := updatesU32(raw, 30)
	count := updatesU32(raw, 38)
	if uint64(size) != 4+4*uint64(count) || 38+uint64(size) > uint64(len(raw)-12) {
		return nil, newErr("layout_changed")
	}
	position := 38 + int(size)
	result := map[uint32]updatesBinarySection{}
	for position+12 <= len(raw) {
		tag := updatesU32(raw, position)
		length := updatesU32(raw, position+4)
		if tag == 0xffffffff {
			if position+12 != len(raw) {
				return nil, newErr("layout_changed")
			}
			return result, nil
		}
		if _, seen := result[tag]; seen || uint64(length) > uint64(len(raw)-position-12) {
			return nil, newErr("layout_changed")
		}
		start := position + 12
		result[tag] = updatesBinarySection{Offset: start, Data: raw[start : start+int(length)]}
		position += 12 + int(length)
	}
	return nil, newErr("layout_changed")
}

func updatesUpgradeKeys(ed *editor) []string {
	specs := ed.data.Map("vehicle_upgrades", "UPGRADES")
	return ed.updatesOrderedMapKeys("game_data.json.gz", []string{"constants", "vehicle_upgrades", "UPGRADES"}, specs)
}

type updatesUpgradeState struct {
	Model     string
	HasModel  bool
	Payload   map[string]any
	Bytes     []byte
	Count     int
	Can       []string
	Installed []string
}

// updatesUpgradeState ports _upgradeState.
func (ed *editor) updatesUpgradeState(r InvRecord) (updatesUpgradeState, error) {
	state := updatesUpgradeState{}
	name := ""
	if raw, ok := ed.data.Map("names", "NAMES")[idKey(r.Item)].(string); ok {
		name = raw
	}
	if strings.HasPrefix(name, "vehiclespec_") && strings.HasSuffix(name, "_base_spec_item") && len(name) >= 27 {
		state.Model = name[12 : len(name)-15]
		state.HasModel = true
	}
	ref := uint32(0)
	if r.Group >= 0 {
		groups, err := ed.inv.groups()
		if err != nil {
			return state, err
		}
		if int(r.Group) < len(groups) {
			group, _ := groups[r.Group].(map[string]any)
			if group != nil {
				refs, _, colErr := updatesColumnSlot(group[r.Table], updatesVehicleRefCol, false)
				if colErr != nil {
					return state, colErr
				}
				if r.Index < len(refs) {
					ref, err = updatesRefID(refs[r.Index])
					if err != nil {
						return state, err
					}
				}
			}
		}
	}
	payloadRoot, err := ed.updatesPayload(updatesPayloadBlock)
	if err != nil {
		return state, err
	}
	rootMap, ok := payloadRoot.(map[string]any)
	if !ok {
		return state, errUpdatesStateError
	}
	payloadRows, err := updatesListField(rootMap, updatesPayloadRowsCol)
	if err != nil {
		return state, err
	}
	var payload map[string]any
	for _, raw := range payloadRows {
		entry, ok := raw.(map[string]any)
		if !ok {
			return state, errUpdatesStateError
		}
		entryRef, err := updatesRefIDAt(entry, updatesPayloadIDCol)
		if err != nil {
			return state, err
		}
		if entryRef == ref {
			payload = entry
			break
		}
	}
	if !state.HasModel || payload == nil {
		return state, nil
	}
	if _, err := updatesBinarySections(payload); err != nil {
		return state, err
	}
	bytesValue, err := updatesPayloadBytes(payload, false)
	if err != nil {
		return state, err
	}
	if len(bytesValue) < 42 ||
		updatesU32(bytesValue, 26) != 1 ||
		updatesU32(bytesValue, 34) != 0 {
		return state, newErr("layout_changed")
	}
	count := updatesU32(bytesValue, 38)
	if updatesU32(bytesValue, 30) != count*4+4 || 42+int(count)*4 > len(bytesValue) {
		return state, newErr("layout_changed")
	}
	words := map[uint32]bool{}
	for i := uint32(0); i < count; i++ {
		words[updatesU32(bytesValue, 42+int(i)*4)] = true
	}
	children, err := ed.inv.children(r.Group, r.UID)
	if err != nil {
		return state, err
	}
	upgrades := ed.data.Map("vehicle_upgrades", "UPGRADES")
	for _, key := range updatesUpgradeKeys(ed) {
		specRaw, ok := upgrades[key].([]any)
		if !ok || len(specRaw) < 4 {
			return state, errUpdatesStateError
		}
		item, ok := asInt(specRaw[1])
		if !ok {
			return state, errUpdatesStateError
		}
		word, ok := asInt(specRaw[2])
		if !ok {
			return state, errUpdatesStateError
		}
		suffix := toString(specRaw[3])
		slot := hashName("slotid_vmod_" + state.Model + "_base_" + suffix)
		var matches []InvRecord
		for _, child := range children {
			if child.Slot == slot {
				matches = append(matches, child)
			}
		}
		hasItem := false
		for _, match := range matches {
			if match.Item == toUint32(item) {
				hasItem = true
				break
			}
		}
		hasWord := words[toUint32(word)]
		if hasItem && hasWord {
			state.Installed = append(state.Installed, key)
		} else if len(matches) == 0 && !hasWord {
			state.Can = append(state.Can, key)
		}
	}
	state.Payload = payload
	state.Bytes = bytesValue
	state.Count = int(count)
	return state, nil
}

var updatesUpgradeLabels = map[string][2]string{
	"turbo":        {"涡轮", "turbo"},
	"transmission": {"变速箱", "transmission"},
	"nitrous":      {"氮气", "nitrous"},
}

func (ed *editor) updatesUpgradeRows() ([]map[string]any, error) {
	d := ed.data
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, record := range records {
		if record.Table != inventoryTables[1] {
			continue
		}
		state, err := ed.updatesUpgradeState(record)
		if err != nil {
			return nil, err
		}
		title := any(d.Name(record.Item))
		if state.HasModel {
			title = state.Model
		}
		installedZh := strings.Join(state.Installed, "、")
		installedEn := strings.Join(state.Installed, ", ")
		actions := make([]map[string]any, 0, len(state.Can))
		for _, key := range state.Can {
			zhName := key
			if pair, ok := updatesUpgradeLabels[key]; ok {
				zhName = pair[0]
			}
			actions = append(actions, d.action("vehicle_upgrade",
				d.translated("加装"+zhName, "Install "+key),
				map[string]any{"group": record.Group, "uid": record.UID, "key": key},
				nil, true))
		}
		rows = append(rows, d.row(title,
			d.translated("已安装："+installedZh, "Installed: "+installedEn),
			rowOptions{actions: actions}))
	}
	return rows, nil
}

func (ed *editor) updatesViewUpgrades() ([]map[string]any, error) {
	return ed.updatesUpgradeRows()
}

type updatesDiscovery struct {
	Hit   map[string]any
	IDs   []any
	Flags []any
}

// updatesVehicleDiscoveries ports _vehicleDiscoveries: it requires exactly one
// discovery table with kind 3 (Dart's .single throws StateError otherwise).
func (ed *editor) updatesVehicleDiscoveries() (*updatesDiscovery, error) {
	payload, err := ed.updatesPayload(updatesDiscoverBlock)
	if err != nil {
		return nil, err
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, errUpdatesStateError
	}
	entries, err := updatesListField(root, updatesDiscoverRowsCol)
	if err != nil {
		return nil, err
	}
	var hits []map[string]any
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		kindRaw, has := entry[updatesDiscoverKindCol]
		if !has {
			kindRaw = nil
		}
		kind, ok := asInt(kindRaw)
		if ok && kind == 3 {
			hits = append(hits, entry)
		}
	}
	if len(hits) != 1 {
		return nil, errUpdatesStateError
	}
	hit := hits[0]
	ids, _, err := updatesColumnSlot(hit, updatesDiscoverIDsCol, false)
	if err != nil {
		return nil, err
	}
	flags, _, err := updatesColumnSlot(hit, updatesDiscoverFlagCol, false)
	if err != nil {
		return nil, err
	}
	if len(ids) != len(flags) {
		return nil, newErr("layout_changed")
	}
	return &updatesDiscovery{Hit: hit, IDs: ids, Flags: flags}, nil
}

func updatesHeldModel(held []any, model string) bool {
	for _, raw := range held {
		if text, ok := raw.(string); ok && text == model {
			return true
		}
	}
	return false
}

func updatesAliasedModel(aliases map[string]any, model string) string {
	if value, ok := aliases[model].(string); ok {
		return value
	}
	return model
}

// updatesDiscoverVehicles ports _discoverVehicles.
func (ed *editor) updatesDiscoverVehicles(model *string, target *int64) error {
	entry, err := ed.updatesVehicleDiscoveries()
	if err != nil {
		return err
	}
	found := map[uint32]bool{}
	for _, raw := range entry.IDs {
		id, err := updatesRefID(raw)
		if err != nil {
			return err
		}
		found[id] = true
	}
	aliases := ed.data.Map("vehicle_compendium_data", "GAME_NAMES")
	held := ed.data.List("vehicle_compendium_data", "HELD")
	pages := ed.data.List("vehicle_compendium_data", "PAGES")
	type vehicleTodo struct {
		model string
		key   uint32
		page  int64
	}
	var todo []vehicleTodo
	counts := map[int64]int64{}
	var countOrder []int64
	entries, err := ed.updatesStatEntries()
	if err != nil {
		return err
	}
	total, hasTotal := ed.updatesStatAt(entries, "studied", "vehicles", "story000")
	base, hasBase := ed.updatesStatAt(entries, "studied", "vehiclesbaseonly", "story000")
	progress, hasProgress := ed.updatesStatAt(entries, "totalprogressmade", "vehiclesdiscovered", "story000")
	totalValue, totalOK := updatesStrictInt(total["value"])
	baseValue, baseOK := updatesStrictInt(base["value"])
	if !hasTotal || !hasBase || !hasProgress || !totalOK || !baseOK {
		return newErr("layout_changed")
	}
	for _, rawPage := range pages {
		page, ok := rawPage.([]any)
		if !ok || len(page) < 3 {
			return errUpdatesStateError
		}
		pageCounter, ok := asInt(page[1])
		if !ok {
			return errUpdatesStateError
		}
		counter, hasCounter := ed.updatesStatAt(entries, "studied", page[1], "story000")
		if !hasCounter {
			return newErr("layout_changed")
		}
		if _, ok := updatesStrictInt(counter["value"]); !ok {
			return newErr("layout_changed")
		}
		models, ok := page[2].([]any)
		if !ok {
			return errUpdatesStateError
		}
		for _, rawModel := range models {
			modelName, ok := rawModel.(string)
			if !ok {
				return errUpdatesStateError
			}
			key := hashName(updatesAliasedModel(aliases, modelName))
			limitReached := false
			if target != nil {
				remaining := *target - baseValue
				if remaining < 0 {
					remaining = 0
				}
				limitReached = int64(len(todo)) >= remaining
			}
			if !updatesHeldModel(held, modelName) && !found[key] &&
				(model == nil || *model == modelName) && !limitReached {
				todo = append(todo, vehicleTodo{model: modelName, key: key, page: pageCounter})
				if _, seen := counts[pageCounter]; !seen {
					countOrder = append(countOrder, pageCounter)
				}
				counts[pageCounter]++
			}
		}
	}
	ids, storeIDs, err := updatesColumnSlot(entry.Hit, updatesDiscoverIDsCol, true)
	if err != nil {
		return err
	}
	flags, storeFlags, err := updatesColumnSlot(entry.Hit, updatesDiscoverFlagCol, true)
	if err != nil {
		return err
	}
	newIDs := append([]any{}, ids...)
	newFlags := append([]any{}, flags...)
	for _, t := range todo {
		signed, err := signedLike(newIDs, int64(t.key))
		if err != nil {
			return err
		}
		newIDs = append(newIDs, signed)
		newFlags = append(newFlags, int64(1))
	}
	storeIDs(newIDs)
	storeFlags(newFlags)
	bump := func(row statRow, amount int64) error {
		value, _ := updatesStrictInt(row["value"])
		index, _ := asInt(row["index"])
		return ed.setStat(toString(row["table"]), int(index), value+amount)
	}
	if err := bump(total, int64(len(todo))); err != nil {
		return err
	}
	if err := bump(base, int64(len(todo))); err != nil {
		return err
	}
	for _, pageKey := range countOrder {
		counter, ok := ed.updatesStatAt(entries, "studied", pageKey, "story000")
		if !ok {
			return newErr("layout_changed")
		}
		if err := bump(counter, counts[pageKey]); err != nil {
			return err
		}
	}
	limit := baseValue + int64(len(todo))
	if limit > 200 {
		limit = 200
	}
	progressIndex, _ := asInt(progress["index"])
	if err := ed.setStat(toString(progress["table"]), int(progressIndex), float32Round(float64(limit)/2)); err != nil {
		return err
	}
	if !ed.tree.Has(updatesChallengeBlock) {
		return nil
	}
	changes := map[uint32][2]int64{
		hashName("vehicles"):         {totalValue, totalValue + int64(len(todo))},
		hashName("vehiclesbaseonly"): {baseValue, baseValue + int64(len(todo))},
	}
	foundRef := hashName("studied")
	storyScope := hashName("story000")
	var updatePart func(part any) error
	updatePart = func(part any) error {
		switch value := part.(type) {
		case map[string]any:
			if refRaw, has := value["$0x371c022c"]; has {
				if ref, ok := refRaw.(map[string]any); ok {
					baseRef, err := updatesOptionalRefID(ref, "$0xf489d8ba")
					if err != nil {
						return err
					}
					if baseRef == foundRef {
						itemRef, err := updatesOptionalRefID(ref, "$0xf50c1b43")
						if err != nil {
							return err
						}
						scopeRef, err := updatesOptionalRefID(ref, "$0x24d122e8")
						if err != nil {
							return err
						}
						if change, ok := changes[itemRef]; ok && (scopeRef == 0 || scopeRef == storyScope) {
							currentRaw, hasCurrent := value["$0x7f35e4f5"]
							if hasCurrent {
								if current, ok := updatesStrictInt(currentRaw); ok && current == change[0] {
									value["$0x7f35e4f5"] = change[1]
								}
							}
						}
					}
				}
			}
			children := make([]any, 0, len(value))
			for _, child := range value {
				children = append(children, child)
			}
			for _, child := range children {
				if err := updatePart(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range value {
				if err := updatePart(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	root, err := ed.updatesPayload(updatesChallengeBlock)
	if err != nil {
		return err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return errUpdatesStateError
	}
	groups, err := updatesListField(rootMap, challengeGroups)
	if err != nil {
		return err
	}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		entries, err := updatesListField(group, challengeEntries)
		if err != nil {
			return err
		}
		for _, rawEntry := range entries {
			challengeEntry, ok := rawEntry.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			if done, _ := challengeEntry[challengeDoneCol].(bool); done {
				continue
			}
			if err := updatePart(challengeEntry[challengeTrackerCol]); err != nil {
				return err
			}
		}
	}
	return nil
}

// updatesAddVehicleUpgrades ports _addVehicleUpgrades.
func (ed *editor) updatesAddVehicleUpgrades(group, uid int64, key string) error {
	record, err := ed.inv.record(group, uid)
	if err != nil {
		return err
	}
	state, err := ed.updatesUpgradeState(record)
	if err != nil {
		return err
	}
	can := false
	for _, candidate := range state.Can {
		if candidate == key {
			can = true
			break
		}
	}
	if !can {
		return newErr("bad_value")
	}
	specRaw, ok := ed.data.Map("vehicle_upgrades", "UPGRADES")[key].([]any)
	if !ok || len(specRaw) < 4 {
		return newErr("bad_value")
	}
	item, ok := asInt(specRaw[1])
	if !ok {
		return errUpdatesStateError
	}
	word, ok := asInt(specRaw[2])
	if !ok {
		return errUpdatesStateError
	}
	suffix := toString(specRaw[3])
	raw := state.Bytes
	count := state.Count
	end := 42 + 4*count
	output := make([]byte, len(raw)+4)
	copy(output[:end], raw[:end])
	copy(output[end+4:], raw[end:])
	binary.LittleEndian.PutUint32(output[0:4], uint32(len(output)))
	binary.LittleEndian.PutUint32(output[30:34], uint32(4*(count+1)+4))
	binary.LittleEndian.PutUint32(output[38:42], uint32(count+1))
	binary.LittleEndian.PutUint32(output[end:end+4], uint32(word))
	crc := updatesCRC32(output)
	payload := state.Payload
	oldCRC, ok := updatesStrictInt(payload[updatesPayloadCRCCol])
	if !ok {
		return errUpdatesTypeError
	}
	holderRaw, has := payload[updatesPayloadDataCol]
	holder, ok := holderRaw.(map[string]any)
	if !has || !ok {
		return errUpdatesStateError
	}
	list := make([]any, len(output))
	for i, b := range output {
		list[i] = int64(b)
	}
	holder["$data"] = list
	crcValue := int64(crc)
	if oldCRC < 0 && crc > 0x7fffffff {
		crcValue = int64(crc) - 0x100000000
	}
	payload[updatesPayloadCRCCol] = crcValue
	if _, err := updatesBinarySections(payload); err != nil {
		return err
	}
	if err := ed.inv.insert(group, uid, []map[string]any{{
		"table": mainTable,
		"item":  item,
		"slot":  int64(hashName("slotid_vmod_" + state.Model + "_base_" + suffix)),
		"qty":   int64(1),
		"flag":  false,
	}}); err != nil {
		return err
	}
	return nil
}

func (ed *editor) updatesViewVehicleBook() ([]map[string]any, error) {
	d := ed.data
	entry, err := ed.updatesVehicleDiscoveries()
	if err != nil {
		return nil, err
	}
	found := map[uint32]bool{}
	for _, raw := range entry.IDs {
		id, err := updatesRefID(raw)
		if err != nil {
			return nil, err
		}
		found[id] = true
	}
	aliases := d.Map("vehicle_compendium_data", "GAME_NAMES")
	held := d.List("vehicle_compendium_data", "HELD")
	rows := []map[string]any{
		d.row(
			d.translated("车辆图鉴预设", "Compendium preset"),
			d.translated("同步图鉴列表、各分页计数与进度", "Synchronize model lists, page counters and completion"),
			rowOptions{actions: []map[string]any{
				d.action("vehicle_discover", d.translated("补齐可发现车型", "Discover offered models"), nil, nil, true),
			}},
		),
	}
	for _, rawPage := range d.List("vehicle_compendium_data", "PAGES") {
		page, ok := rawPage.([]any)
		if !ok || len(page) < 3 {
			return nil, errUpdatesStateError
		}
		models, ok := page[2].([]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		for _, rawModel := range models {
			model, ok := rawModel.(string)
			if !ok {
				return nil, errUpdatesStateError
			}
			id := hashName(updatesAliasedModel(aliases, model))
			heldByUpstream := updatesHeldModel(held, model)
			subtitle := d.translated("未发现", "Not discovered")
			if found[id] {
				subtitle = d.translated("已发现", "Discovered")
			} else if heldByUpstream {
				subtitle = d.translated("上游暂不开放", "Held by upstream")
			}
			var actions []map[string]any
			if !heldByUpstream && !found[id] {
				actions = []map[string]any{
					d.action("vehicle_discover", d.translated("发现此车型", "Discover model"),
						map[string]any{"model": model}, nil, true),
				}
			}
			rows = append(rows, d.row(model, subtitle, rowOptions{
				category:    toString(page[0]),
				hasCategory: true,
				actions:     actions,
			}))
		}
	}
	return rows, nil
}
