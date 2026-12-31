package xcengine

// Vehicle configuration payload access (game_garage.dart _garagePayload /
// _garageRecord / _garageWriteRecord and the payload id helpers from
// game_vehicle_add.dart).

// garageAt mirrors game_inventory.dart's at(): a missing step OR a null value
// raises layout_changed.
func garageAt(value any, path ...any) (any, error) {
	cur := value
	for _, part := range path {
		switch key := part.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			child, has := m[key]
			if !has || child == nil {
				return nil, newErr("layout_changed")
			}
			cur = child
		case int:
			list, ok := cur.([]any)
			if !ok || key < 0 || key >= len(list) {
				return nil, newErr("layout_changed")
			}
			cur = list[key]
		case int64:
			list, ok := cur.([]any)
			if !ok || key < 0 || key >= int64(len(list)) {
				return nil, newErr("layout_changed")
			}
			cur = list[int(key)]
		default:
			return nil, newErr("layout_changed")
		}
	}
	if cur == nil {
		return nil, newErr("layout_changed")
	}
	return cur, nil
}

// garageTreePayload mirrors tree.payload(id): at(block, ['$0x7a47cb05', saveKey(id)]).
func garageTreePayload(tree *Tree, id uint32) (any, error) {
	block, err := tree.Block(id)
	if err != nil {
		return nil, err
	}
	return garageAt(block, "$0x7a47cb05", saveKey(id))
}

func garageBytesToAny(raw []byte) []any {
	out := make([]any, len(raw))
	for i, b := range raw {
		out[i] = int64(b)
	}
	return out
}

func (ed *editor) garagePayloadRows() ([]any, error) {
	payload, err := garageTreePayload(ed.tree, garagePayloadBlockID)
	if err != nil {
		return nil, err
	}
	rowsRaw, err := garageAt(payload, garagePayloadRowsKey)
	if err != nil {
		return nil, err
	}
	rows, ok := rowsRaw.([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return rows, nil
}

// garagePayloadOf mirrors _garagePayload: the payload row a vehicle references,
// or nil when it has no record (ref 0 / missing block).
func (ed *editor) garagePayloadOf(car InvRecord) (map[string]any, error) {
	key, err := ed.garageValue(car, garagePayloadRefKey)
	if err != nil {
		return nil, err
	}
	if key == 0 || !ed.tree.Has(garagePayloadBlockID) {
		return nil, nil
	}
	rows, err := ed.garagePayloadRows()
	if err != nil {
		return nil, err
	}
	var matches []map[string]any
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		idRaw, ok := garageJSONInt(row[garagePayloadIDKey])
		if !ok {
			return nil, newErr("layout_changed")
		}
		if toUint32(idRaw) == key {
			matches = append(matches, row)
		}
	}
	if len(matches) != 1 {
		return nil, newErr("layout_changed", "车辆配置引用不存在或重复")
	}
	row := matches[0]
	kind, ok := asNumber(row[garagePayloadKindKey])
	if !ok || kind != 1 {
		return nil, newErr("layout_changed", "车辆配置版本不受支持")
	}
	if _, ok := garageJSONInt(row[garagePayloadCRCKey]); !ok {
		return nil, newErr("layout_changed", "车辆配置版本不受支持")
	}
	return row, nil
}

// garageRecordOf mirrors _garageRecord: nil when the vehicle has no payload.
func (ed *editor) garageRecordOf(car InvRecord) (*garageRecord, error) {
	payload, err := ed.garagePayloadOf(car)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, nil
	}
	values, err := column(payload, garagePayloadDataKey)
	if err != nil {
		return nil, err
	}
	raw, err := garageRawBytes(values)
	if err != nil {
		return nil, err
	}
	crcRaw, ok := garageJSONInt(payload[garagePayloadCRCKey])
	if !ok {
		return nil, newErr("layout_changed", "车辆配置版本不受支持")
	}
	crc := toUint32(crcRaw)
	return garageRecordRead(raw, &crc)
}

// garageWriteRecord mirrors _garageWriteRecord: update the payload bytes + CRC
// (keeping the signed representation the column uses), then re-validate.
func (ed *editor) garageWriteRecord(car InvRecord, value *garageRecord) error {
	payload, err := ed.garagePayloadOf(car)
	if err != nil {
		return err
	}
	if payload == nil {
		return newErr("bad_value", "该车辆没有完整配置，请先重建车辆")
	}
	oldRaw, ok := garageJSONInt(payload[garagePayloadCRCKey])
	if !ok {
		return newErr("layout_changed")
	}
	crc := value.crc()
	newCRC := int64(crc)
	if oldRaw < 0 && crc > 0x7fffffff {
		newCRC = int64(crc) - 0x100000000
	}
	payload[garagePayloadCRCKey] = newCRC
	bytesList := garageBytesToAny(value.bytes)
	if target, ok := payload[garagePayloadDataKey].(map[string]any); ok {
		target["$data"] = bytesList
	} else {
		payload[garagePayloadDataKey] = bytesList
	}
	_, err = ed.garageRecordOf(car)
	return err
}

// garagePayloadRowsForced returns the payload rows, requiring the payload block.
func (ed *editor) garagePayloadRowsForced() ([]any, error) {
	if !ed.tree.Has(garagePayloadBlockID) {
		return nil, newErr("layout_changed", "存档缺少车辆配置区块")
	}
	return ed.garagePayloadRows()
}

// garageUsedPayloadIDs mirrors _usedPayloadIds.
func (ed *editor) garageUsedPayloadIDs() (map[uint32]bool, error) {
	used := map[uint32]bool{}
	if !ed.tree.Has(garagePayloadBlockID) {
		return used, nil
	}
	rows, err := ed.garagePayloadRows()
	if err != nil {
		return nil, err
	}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := garageJSONInt(row[garagePayloadIDKey]); ok {
			used[toUint32(id)] = true
		}
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			continue
		}
		table, ok := group[inventoryTables[garageVehicleTableIdx]].(map[string]any)
		if !ok {
			continue
		}
		refsRaw, has := table[garagePayloadRefKey]
		if !has {
			continue
		}
		var values []any
		switch refs := refsRaw.(type) {
		case []any:
			values = refs
		case map[string]any:
			if data, ok := refs["$data"].([]any); ok {
				values = data
			}
		}
		for _, ref := range values {
			if n, ok := garageJSONInt(ref); ok {
				used[toUint32(n)] = true
			}
		}
	}
	return used, nil
}

// garageFreePayloadID mirrors _freePayloadId: max used + 1, wrapping inside u32.
func garageFreePayloadID(used map[uint32]bool) (uint32, error) {
	var candidate int64
	if len(used) == 0 {
		candidate = 1
	} else {
		var maxUsed uint32
		for id := range used {
			if id > maxUsed {
				maxUsed = id
			}
		}
		candidate = int64(maxUsed) + 1
	}
	attempts := 0
	for candidate <= 0 || candidate > 0xffffffff || used[uint32(candidate)] {
		candidate = (candidate + 1) & 0xffffffff
		attempts++
		if attempts > 0xffff {
			return 0, newErr("layout_changed", "载具自定义数据编号已用尽。")
		}
	}
	return uint32(candidate), nil
}

// garageModelOf mirrors _garageModel: the catalogue model for a vehicle (by its
// configuration record model id first, then by inventory item).
func (ed *editor) garageModelOf(car InvRecord) (map[string]any, error) {
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return nil, err
	}
	models := ed.garageModels()
	if record != nil {
		if model, ok := models[idKey(record.model())].(map[string]any); ok {
			return model, nil
		}
	}
	for _, model := range ed.garageOrderedMaps("models") {
		item, ok := garageJSONInt(model["item"])
		if ok && toUint32(item) == car.Item {
			return model, nil
		}
	}
	return map[string]any{}, nil
}

// garageModelByID returns the catalogue model map for a model id (empty when
// unknown).
func (ed *editor) garageModelByID(id uint32) map[string]any {
	return garageObj(ed.garageModels()[idKey(id)])
}

// garageModelID reads a model's id field.
func garageModelID(model map[string]any) (uint32, bool) {
	return garageU32(model["id"])
}

// garageModelName reads a model's internal name ("${model['name']}").
func garageModelName(model map[string]any) string { return toString(model["name"]) }
