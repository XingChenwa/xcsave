package xcengine

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// Garage actions ported from legacy-src/lib/src/game_garage.dart,
// game_garage_extra.dart and game_vehicle_add.dart.

var garageModulePlateRE = regexp.MustCompile(`^[A-Z0-9 \x00]{8}$`)

func (ed *editor) applyGarage(v map[string]any, action string) (bool, error) {
	if action == "vehicle_add" || action == "model" || action == "plate" {
		return ed.applyVehicleLegacy(v, action)
	}
	if !strings.HasPrefix(action, "garage_") || !ed.garageHasData() {
		return false, nil
	}
	if err := ed.garageValidateInventory(); err != nil {
		return true, err
	}
	if handled, err := ed.applyGarageExtra(v, action); handled {
		return true, err
	}
	switch action {
	case "garage_add":
		replacement := toString(v["replaceTarget"])
		if replacement == "" {
			return true, ed.garageApplyAdd(v, nil)
		}
		parts := strings.Split(replacement, ":")
		if len(parts) != 2 {
			return true, newErr("bad_value")
		}
		group, err1 := garageParseInt(parts[0])
		uid, err2 := garageParseInt(parts[1])
		if err1 != nil || err2 != nil {
			return true, newErr("bad_value")
		}
		next := cloneMap(v)
		next["group"] = group
		next["uid"] = uid
		return true, ed.garageApplyReplace(next, nil)
	case "garage_remove":
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		return true, ed.garageApplyRemove(car)
	case "garage_move":
		return true, ed.garageApplyMove(v)
	case "garage_replace", "garage_rebuild":
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		model, err := ed.garageModelOf(car)
		if err != nil {
			return true, err
		}
		next := cloneMap(v)
		if action == "garage_rebuild" {
			next["model"] = mustInt64(model["id"])
			record, err := ed.garageRecordOf(car)
			if err != nil {
				return true, err
			}
			plate := ""
			if record != nil {
				if p, ok := record.plate(); ok {
					plate = trimPlate(p)
				}
			}
			next["plate"] = plate
		}
		next["experimental"] = true
		return true, ed.garageApplyReplace(next, nil)
	case "garage_plate":
		return true, ed.garageApplyPlate(v)
	case "garage_owner":
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		owner, err := garageIntField(v, "owner", nil, nil)
		if err != nil {
			return true, err
		}
		if owner != 0 && owner != int64(hashName("player_jason")) && owner != int64(hashName("player_lucia")) {
			return true, newErr("bad_value")
		}
		return true, ed.garageSet(car, garageGVOwner, owner, false)
	case "garage_name":
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		return true, ed.garageApplyName(car, []any{v["first"], v["last"]})
	case "garage_mod":
		if !garageBoolField(v, "experimental") {
			return true, newErr("bad_value", "请确认实验选项")
		}
		return true, ed.garageApplyMod(v)
	case "garage_siren":
		if !garageBoolField(v, "experimental") {
			return true, newErr("bad_value", "请确认实验选项")
		}
		return true, ed.garageApplySiren(v)
	case "garage_police_spec":
		return true, ed.garageApplyPoliceSpec(v)
	case "garage_untrack", "garage_untag":
		if !garageBoolField(v, "experimental") {
			return true, newErr("bad_value", "请确认实验选项")
		}
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		return true, ed.garageApplyClearTag(car, action == "garage_untag")
	case "garage_property", "garage_grant":
		id, err := garageIntField(v, "id", nil, nil)
		if err != nil {
			return true, err
		}
		changed, err := ed.garageGrantProperty(id, garageBoolField(v, "experimental"))
		if err != nil {
			return true, err
		}
		if changed && garageBoolField(v, "ledger") {
			return true, ed.garageLedger()
		}
		return true, nil
	case "garage_properties_all":
		for _, entry := range ed.garageOrderedEntries("properties") {
			if toString(entry.value["kind"]) != "garage" {
				continue
			}
			id, _ := garageInt(entry.value["id"])
			if _, err := ed.garageGrantProperty(id, false); err != nil {
				return true, err
			}
		}
		return true, nil
	case "garage_fill":
		return true, ed.garageApplyFill(v)
	case "garage_import":
		if !garageBoolField(v, "experimental") {
			return true, newErr("bad_value", "请确认实验选项")
		}
		return true, ed.garageApplyImport(v)
	}
	return false, nil
}

func cloneMap(v map[string]any) map[string]any {
	out := make(map[string]any, len(v))
	for key, value := range v {
		out[key] = value
	}
	return out
}

func (ed *editor) garageApplyName(car InvRecord, names []any) error {
	allowed := map[uint32]bool{0: true}
	for _, row := range ed.garageNameRows() {
		if hash, ok := garageInt(row["hash"]); ok {
			allowed[toUint32(hash)] = true
		}
	}
	if len(names) != 2 {
		return newErr("bad_value", "请选择游戏内车辆名称")
	}
	hashes := make([]uint32, 2)
	for i, raw := range names {
		hash, err := garageHash(raw)
		if err != nil || !allowed[hash] {
			return newErr("bad_value", "请选择游戏内车辆名称")
		}
		hashes[i] = hash
	}
	for i, hash := range hashes {
		key := garageNameOpt1Key
		if i == 1 {
			key = garageNameOpt2Key
		}
		if err := ed.garageSet(car, key, int64(hash), true); err != nil {
			return err
		}
	}
	return nil
}

func (ed *editor) garageApplyMove(v map[string]any) error {
	car, err := ed.garageCar(v)
	if err != nil {
		return err
	}
	if err := ed.garageUnique(car, false, false); err != nil {
		return err
	}
	active, err := ed.garageActive(car)
	if err != nil {
		return err
	}
	if active {
		return newErr("bad_value", "车辆正在游戏中使用，请换一辆车后保存存档")
	}
	spots, err := ed.garageSpots()
	if err != nil {
		return err
	}
	current, hasCurrent, err := ed.garageSpotOf(car, spots)
	if err != nil {
		return err
	}
	if hasCurrent && toString(v["spot"]) == current.id() {
		return nil
	}
	cars, err := ed.garageCars()
	if err != nil {
		return err
	}
	group := car.Group
	target, err := ed.garageTarget(v, &group, spots, cars)
	if err != nil {
		return err
	}
	if err := ed.garageMove(car.Group, car.UID, target.Parent); err != nil {
		return err
	}
	car, err = ed.garageRecord(car.Group, car.UID)
	if err != nil {
		return err
	}
	if err := ed.garageSet(car, slotCol, int64(target.slot()), false); err != nil {
		return err
	}
	if err := ed.garageSet(car, garageGVPark, int64(target.slot()), false); err != nil {
		return err
	}
	if err := ed.garageSet(car, garageGVProperty, int64(target.Property), false); err != nil {
		return err
	}
	if err := ed.garageSet(car, garageGVImpound, int64(0), false); err != nil {
		return err
	}
	bits, err := ed.garageValue(car, garageGVBits)
	if err != nil {
		return err
	}
	return ed.garageSet(car, garageGVBits, int64(bits&^0x1c00), false)
}

func (ed *editor) garageApplyRemove(car InvRecord) error {
	if err := ed.garageUnique(car, false, false); err != nil {
		return err
	}
	serial, err := ed.garageValue(car, garageGVSerial)
	if err != nil {
		return err
	}
	key, err := ed.garageValue(car, garagePayloadRefKey)
	if err != nil {
		return err
	}
	tracking, err := ed.garageTracking()
	if err != nil {
		return err
	}
	if trackingMap, ok := tracking.(map[string]any); ok {
		if personal, ok := trackingMap["$0x0e889caa"].([]any); ok && len(personal) <= 1 {
			for _, raw := range personal {
				if row, ok := raw.(map[string]any); ok {
					if n, ok := garageJSONInt(row["$0xfc9de891"]); ok && toUint32(n) == serial {
						return newErr("bad_value", "这是角色唯一正在使用的车辆，请先在游戏中换车并保存")
					}
				}
			}
		}
		for _, listKey := range []string{"$0x0e889caa", "$0xe2508dec", "$0x464def97", "$0x7babc747", "$0xdc7073fc"} {
			list, ok := trackingMap[listKey].([]any)
			if !ok || serial == 0 {
				continue
			}
			matches := func(raw any) bool {
				row, ok := raw.(map[string]any)
				if !ok {
					return false
				}
				n, ok := garageJSONInt(row["$0xfc9de891"])
				return ok && toUint32(n) == serial
			}
			if listKey == "$0x0e889caa" || listKey == "$0xe2508dec" || (listKey == "$0x464def97" && len(list) > 1) {
				kept := make([]any, 0, len(list))
				for _, raw := range list {
					if !matches(raw) {
						kept = append(kept, raw)
					}
				}
				trackingMap[listKey] = kept
			} else {
				for _, raw := range list {
					if !matches(raw) {
						continue
					}
					row := raw.(map[string]any)
					if listKey == "$0x7babc747" {
						row["$0xfc9de891"] = int64(-1)
						continue
					}
					for k, value := range row {
						switch typed := value.(type) {
						case int64:
							row[k] = int64(0)
						case bool:
							row[k] = false
						case map[string]any:
							text, _ := typed["$data"].(string)
							if len(typed) == 1 && len(text) == 18 && strings.HasPrefix(text, "0x") {
								row[k] = map[string]any{"$data": "0x0000000000000000"}
							} else {
								return newErr("layout_changed", "车辆追踪项无法安全清理")
							}
						default:
							return newErr("layout_changed", "车辆追踪项无法安全清理")
						}
					}
				}
			}
		}
	}
	if err := ed.garageRemoveSubtree(car.Group, car.UID, ed.garageRetired()); err != nil {
		return err
	}
	if key != 0 && ed.tree.Has(garagePayloadBlockID) {
		payloadRaw, err := garageTreePayload(ed.tree, garagePayloadBlockID)
		if err != nil {
			return err
		}
		payload, ok := payloadRaw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		rowsRaw, err := garageAt(payload, garagePayloadRowsKey)
		if err != nil {
			return err
		}
		if rows, ok := rowsRaw.([]any); ok {
			kept := make([]any, 0, len(rows))
			for _, raw := range rows {
				row, ok := raw.(map[string]any)
				if !ok {
					kept = append(kept, raw)
					continue
				}
				id, ok := garageJSONInt(row[garagePayloadIDKey])
				if !ok || toUint32(id) != key {
					kept = append(kept, raw)
				}
			}
			payload[garagePayloadRowsKey] = kept
		}
	}
	return ed.garageBudget()
}

func (ed *editor) garageApplyReplace(v map[string]any, shared map[string]any) error {
	car, err := ed.garageCar(v)
	if err != nil {
		return err
	}
	spots, err := ed.garageSpots()
	if err != nil {
		return err
	}
	target, hasSpot, err := ed.garageSpotOf(car, spots)
	if err != nil {
		return err
	}
	if !hasSpot {
		return newErr("bad_value", "只能原位替换车库中的车辆")
	}
	owner, err := ed.garageValue(car, garageGVOwner)
	if err != nil {
		return err
	}
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return err
	}
	var oldPlate string
	hasOldPlate := false
	if record != nil {
		if p, ok := record.plate(); ok {
			oldPlate = p
			hasOldPlate = true
		}
	}
	if err := ed.garageApplyRemove(car); err != nil {
		return err
	}
	next := cloneMap(v)
	next["spot"] = target.id()
	if _, has := next["owner"]; !has {
		next["owner"] = int64(owner)
	}
	if shared == nil && strings.TrimSpace(toString(v["plate"])) == "" && hasOldPlate &&
		strings.TrimSpace(oldPlate) != "" && !strings.ContainsRune(oldPlate, 0) {
		next["plate"] = oldPlate
	}
	return ed.garageApplyAdd(next, shared)
}

func (ed *editor) garageApplyPlate(v map[string]any) error {
	car, err := ed.garageCar(v)
	if err != nil {
		return err
	}
	if err := ed.garageUnique(car, true, true); err != nil {
		return err
	}
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return err
	}
	if record == nil {
		return newErr("bad_value", "该车辆没有完整配置，请先重建车辆")
	}
	plate, err := garagePlate(toString(v["text"]))
	if err != nil {
		return err
	}
	parts := make([]uint32, 0, len(record.parts()))
	for _, p := range record.parts() {
		if _, isPlateWord := garagePlateWords[p]; !isPlateWord {
			parts = append(parts, p)
		}
	}
	updated, err := record.withParts(parts)
	if err != nil {
		return err
	}
	updated, err = updated.withPlate(plate)
	if err != nil {
		return err
	}
	return ed.garageWriteRecord(car, updated)
}

func (ed *editor) garageApplyMod(v map[string]any) error {
	car, err := ed.garageCar(v)
	if err != nil {
		return err
	}
	if err := ed.garageUnique(car, true, true); err != nil {
		return err
	}
	if garageBoolField(v, "force") && ed.session != nil && !ed.session.IsZip {
		return newErr("bad_value", "强制配件仅用于本地存档编辑")
	}
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return err
	}
	if record == nil {
		return newErr("bad_value", "此车缺少配置记录，请先重建")
	}
	model, err := ed.garageModelOf(car)
	if err != nil {
		return err
	}
	modelID, _ := garageInt(model["id"])
	suffix := toString(v["suffix"])
	targetSlots := garageObj(ed.garageSlots()[fmt.Sprintf("%d", modelID)])
	donorID := modelID
	if raw, has := v["donor"]; has && raw != nil {
		parsed, err := garageIntField(v, "donor", nil, nil)
		if err != nil {
			return err
		}
		donorID = parsed
	}
	donorSlots := garageObj(ed.garageSlots()[fmt.Sprintf("%d", donorID)])
	source := garageObj(donorSlots[suffix])
	target := garageObj(targetSlots[suffix])
	part, err := garageIntField(v, "part", ptrInt64(0), ptrInt64(0xffffffff))
	if err != nil {
		return err
	}
	if len(source) == 0 || (len(target) == 0 && !garageBoolField(v, "force")) {
		return newErr("bad_value", "该车型不支持此配件槽位")
	}
	options, _ := source["options"].([]any)
	if part == 0 {
		if source["nullable"] != true {
			return newErr("bad_value", "该配件不属于所选车型与槽位")
		}
	} else {
		found := false
		for _, raw := range options {
			if n, ok := garageInt(raw); ok && n == part {
				found = true
				break
			}
		}
		if !found {
			return newErr("bad_value", "该配件不属于所选车型与槽位")
		}
	}
	if garageTrackerParts[toUint32(part)] || garageTrackerItems[toUint32(part)] {
		return newErr("bad_value", "此入口不能写入追踪器")
	}
	slot := hashName("slotid_vmod_" + garageModelName(model) + "_base_" + suffix)
	oldParts := map[uint32]bool{}
	if targetOptions, ok := target["options"].([]any); ok {
		for _, raw := range targetOptions {
			if n, ok := garageInt(raw); ok {
				oldParts[toUint32(n)] = true
			}
		}
	}
	for _, other := range ed.garageSlots() {
		if slotSpec := garageObj(garageObj(other)[suffix]); len(slotSpec) > 0 {
			if list, ok := slotSpec["options"].([]any); ok {
				for _, raw := range list {
					if n, ok := garageInt(raw); ok {
						oldParts[toUint32(n)] = true
					}
				}
			}
		}
	}
	original := record.parts()
	next := make([]uint32, 0, len(original)+1)
	inserted := false
	for _, word := range original {
		if oldParts[word] {
			if !inserted && part != 0 {
				next = append(next, toUint32(part))
				inserted = true
			}
		} else {
			next = append(next, word)
		}
	}
	if !inserted && part != 0 {
		next = append(next, toUint32(part))
	}
	var shopItem any
	if donorID == modelID {
		shopItem = ed.garageShopItems()[fmt.Sprintf("%d", part)]
	}
	children, err := ed.garageChildren(car.Group, car.UID)
	if err != nil {
		return err
	}
	var slotChildren []InvRecord
	for _, child := range children {
		if child.Slot == slot {
			slotChildren = append(slotChildren, child)
		}
	}
	item, itemOK := garageInt(shopItem)
	matchingRow := false
	if !itemOK || part == 0 {
		matchingRow = len(slotChildren) == 0
	} else {
		matchingRow = len(slotChildren) == 1 && int64(slotChildren[0].Item) == item && slotChildren[0].Amount == 1
	}
	sameParts := len(next) == len(original)
	if sameParts {
		for i := range next {
			if next[i] != original[i] {
				sameParts = false
				break
			}
		}
	}
	if matchingRow && sameParts {
		return nil
	}
	for _, child := range slotChildren {
		if err := ed.garageRemoveSubtree(child.Group, child.UID, ed.garageRetired()); err != nil {
			return err
		}
	}
	current, err := ed.garageRecord(car.Group, car.UID)
	if err != nil {
		return err
	}
	if itemOK && part != 0 {
		if _, err := ed.garageInsert(current.Group, current.UID, []map[string]any{{
			"table": mainTable, "item": item, "slot": int64(slot), "qty": int64(1), "flag": false,
		}}, ed.garageRetired()); err != nil {
			return err
		}
	}
	current, err = ed.garageRecord(car.Group, car.UID)
	if err != nil {
		return err
	}
	updated, err := record.withParts(next)
	if err != nil {
		return err
	}
	if err := ed.garageWriteRecord(current, updated); err != nil {
		return err
	}
	return ed.garageBudget()
}

func (ed *editor) garageApplySiren(v map[string]any) error {
	car, err := ed.garageCar(v)
	if err != nil {
		return err
	}
	if err := ed.garageUnique(car, true, true); err != nil {
		return err
	}
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return err
	}
	if record == nil {
		return newErr("bad_value", "此车缺少配置记录，请先重建")
	}
	model, err := ed.garageModelOf(car)
	if err != nil {
		return err
	}
	modelID, _ := garageInt(model["id"])
	equipment := garageObj(ed.garagePoliceEquip()[fmt.Sprintf("%d", modelID)])
	kind := toString(v["kind"])
	part := int64(0)
	if raw, has := v["part"]; has && raw != nil {
		part, err = garageIntField(v, "part", ptrInt64(0), ptrInt64(0xffffffff))
		if err != nil {
			return err
		}
	}
	if kind != "bar" && kind != "lights" && kind != "livery" && kind != "sound" {
		return newErr("bad_value", "未知警用配置类型")
	}
	var candidates []int64
	switch kind {
	case "bar":
		for _, raw := range ed.garageRoofBars() {
			if row, ok := raw.([]any); ok && len(row) > 0 {
				if n, ok := garageInt(row[0]); ok {
					candidates = append(candidates, n)
				}
			}
		}
	case "sound":
		if list, ok := equipment["sound"].([]any); ok {
			for _, raw := range list {
				if n, ok := garageInt(raw); ok {
					candidates = append(candidates, n)
				}
			}
		}
	default:
		field := "lights"
		if kind == "livery" {
			field = "liveries"
		}
		if list, ok := equipment[field].([]any); ok {
			for _, raw := range list {
				if row, ok := raw.([]any); ok && len(row) > 0 {
					if n, ok := garageInt(row[0]); ok {
						candidates = append(candidates, n)
					}
				}
			}
		}
	}
	if kind != "bar" && len(equipment) == 0 {
		return newErr("bad_value", "该车型没有警灯或警笛配置")
	}
	candidateSet := map[uint32]bool{}
	for _, candidate := range candidates {
		candidateSet[toUint32(candidate)] = true
	}
	if part != 0 && !candidateSet[toUint32(part)] {
		return newErr("bad_value", "未知的警用配件")
	}
	next := make([]uint32, 0, len(record.parts())+len(candidates))
	for _, p := range record.parts() {
		if !candidateSet[p] {
			next = append(next, p)
		}
	}
	if kind == "sound" && garageBoolField(v, "enabled") {
		for _, candidate := range candidates {
			next = append(next, toUint32(candidate))
		}
	} else if part != 0 {
		next = append(next, toUint32(part))
	}
	updated, err := record.withParts(next)
	if err != nil {
		return err
	}
	return ed.garageWriteRecord(car, updated)
}

func (ed *editor) garageApplyPoliceSpec(v map[string]any) error {
	car, err := ed.garageCar(v)
	if err != nil {
		return err
	}
	model, err := ed.garageModelOf(car)
	if err != nil {
		return err
	}
	if err := ed.garageUnique(car, true, true); err != nil {
		return err
	}
	modelID, _ := garageInt(model["id"])
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return err
	}
	if record == nil {
		return newErr("bad_value", "此车缺少配置记录，请先重建")
	}
	var spec int64
	if garageBoolField(v, "enabled") {
		raw, ok := ed.garagePoliceSpecs()[fmt.Sprintf("%d", modelID)]
		if !ok {
			return newErr("bad_value", "此车型没有可用警用规格")
		}
		spec, _ = garageInt(raw)
	} else {
		spec = int64(hashName(garageModelName(model) + "_base_spec"))
	}
	if spec < 0 || spec > 0xffffffff || !garageBoolField(v, "experimental") {
		return newErr("bad_value", "此车型没有可用警用规格")
	}
	updated, err := record.withSpec(toUint32(spec))
	if err != nil {
		return err
	}
	return ed.garageWriteRecord(car, updated)
}

func (ed *editor) garageApplyClearTag(car InvRecord, untag bool) error {
	if err := ed.garageUnique(car, true, true); err != nil {
		return err
	}
	if untag {
		bits, err := ed.garageValue(car, garageGVBits)
		if err != nil {
			return err
		}
		if err := ed.garageSet(car, garageGVBits, int64(bits&^0x10), false); err != nil {
			return err
		}
		record, err := ed.garageRecordOf(car)
		if err != nil {
			return err
		}
		if record == nil {
			return newErr("bad_value", "此车缺少配置记录，请先重建")
		}
		key, err := ed.garageValue(car, garagePayloadRefKey)
		if err != nil {
			return err
		}
		updated, err := record.withIdentity(key)
		if err != nil {
			return err
		}
		return ed.garageWriteRecord(car, updated)
	}
	children, err := ed.garageChildren(car.Group, car.UID)
	if err != nil {
		return err
	}
	for _, child := range children {
		if !garageTrackerItems[child.Item] {
			continue
		}
		if child.Amount != 1 {
			return newErr("layout_changed", "配件项含有其他内容，无法安全替换")
		}
		grand, err := ed.garageChildren(child.Group, child.UID)
		if err != nil {
			return err
		}
		if len(grand) != 0 {
			return newErr("layout_changed", "配件项含有其他内容，无法安全替换")
		}
		if err := ed.garageRemoveSubtree(child.Group, child.UID, ed.garageRetired()); err != nil {
			return err
		}
	}
	current, err := ed.garageRecord(car.Group, car.UID)
	if err != nil {
		return err
	}
	record, err := ed.garageRecordOf(current)
	if err != nil {
		return err
	}
	if record == nil {
		return newErr("bad_value", "此车缺少配置记录，请先重建")
	}
	parts := make([]uint32, 0, len(record.parts()))
	for _, p := range record.parts() {
		if !garageTrackerParts[p] {
			parts = append(parts, p)
		}
	}
	updated, err := record.withParts(parts)
	if err != nil {
		return err
	}
	return ed.garageWriteRecord(current, updated)
}

func (ed *editor) garageGrantProperty(id int64, experimental bool) (bool, error) {
	spec := garageObj(ed.garageProperties()[fmt.Sprintf("%d", id)])
	if len(spec) == 0 {
		return false, newErr("bad_value", "未知车库或房产")
	}
	records, err := ed.garageRecords()
	if err != nil {
		return false, err
	}
	slotProperty := hashName("slotid_property")
	for _, record := range records {
		if record.Item == toUint32(id) && record.Slot == slotProperty {
			return false, nil
		}
	}
	if toString(spec["kind"]) != "garage" && !experimental {
		return false, newErr("bad_value", "该房产需要确认实验选项")
	}
	storageID, _ := garageInt(spec["storage"])
	var stores []InvRecord
	for _, record := range records {
		if record.Table == mainTable && record.Item == toUint32(storageID) {
			stores = append(stores, record)
		}
	}
	if len(stores) != 1 {
		return false, newErr("layout_changed", "找不到对应的房产存储")
	}
	store := stores[0]
	section, hasSection := garageInt(spec["section"])
	state, hasState := garageInt(spec["state"])
	if hasSection && hasState && section != 0 {
		block := toUint32(section)
		if err := ed.garageFlowState(toUint32(id), state, &block); err != nil {
			return false, err
		}
	}
	containersRaw, _ := spec["containers"].([]any)
	containers := make([]any, 0, len(containersRaw))
	for _, raw := range containersRaw {
		row, ok := raw.([]any)
		if !ok || len(row) < 4 {
			return false, newErr("layout_changed")
		}
		containers = append(containers, map[string]any{
			"table": mainTable,
			"item":  row[0],
			"slot":  row[1],
			"qty":   int64(1),
			"flag":  false,
			"children": []any{map[string]any{
				"table": mainTable,
				"item":  row[3],
				"slot":  int64(hashName("slotid_garage")),
				"qty":   int64(1),
				"flag":  false,
			}},
		})
	}
	if _, err := ed.garageInsert(store.Group, store.UID, []map[string]any{{
		"table":    mainTable,
		"item":     id,
		"slot":     int64(slotProperty),
		"qty":      int64(1),
		"flag":     false,
		"children": containers,
	}}, ed.garageRetired()); err != nil {
		return false, err
	}
	if spec["counted"] == true && ed.tree.Has(0x0635cbd9) {
		stats, err := ed.garageStatEntries()
		if err != nil {
			return false, err
		}
		if row, ok := garageStatAt(stats, "propertiesowned", int64(0), "story000"); ok {
			if value, ok := garageJSONInt(row["value"]); ok {
				if err := ed.setStat(toString(row["table"]), int(asIntOrZero(row["index"])), value+1); err != nil {
					return false, err
				}
			}
		}
	}
	if err := ed.garageBudget(); err != nil {
		return false, err
	}
	return true, nil
}

func asIntOrZero(value any) int64 {
	if n, ok := asInt(value); ok {
		return n
	}
	return 0
}

func (ed *editor) garageApplyFill(v map[string]any) error {
	cars, err := ed.garageCars()
	if err != nil {
		return err
	}
	owned := map[uint32]bool{}
	for _, car := range cars {
		model, err := ed.garageModelOf(car)
		if err != nil {
			return err
		}
		id, _ := garageInt(model["id"])
		owned[toUint32(id)] = true
	}
	duplicates := garageBoolField(v, "duplicates")
	category := toString(v["category"])
	for _, entry := range ed.garageOrderedEntries("models") {
		model := entry.value
		if model["road"] != true {
			continue
		}
		modelID, _ := garageInt(model["id"])
		if _, ok := ed.garageBuilds()[fmt.Sprintf("%d:stock", modelID)]; !ok {
			continue
		}
		if !duplicates && owned[toUint32(modelID)] {
			continue
		}
		if category != "" && toString(model["category"]) != category {
			continue
		}
		cars, err := ed.garageCars()
		if err != nil {
			return err
		}
		spots, err := ed.garageSpots()
		if err != nil {
			return err
		}
		free := false
		for _, spot := range spots {
			if spot.Ambient {
				continue
			}
			_, occupied, err := ed.garageOccupant(spot, cars, spots)
			if err != nil {
				return err
			}
			if !occupied {
				free = true
				break
			}
		}
		if len(cars) >= 40 || !free {
			break
		}
		next := cloneMap(v)
		next["model"] = modelID
		next["spot"] = ""
		next["experimental"] = true
		if err := ed.garageApplyAdd(next, nil); err != nil {
			return err
		}
	}
	return nil
}

func (ed *editor) garageApplyAdd(v map[string]any, shared map[string]any) error {
	modelID, err := garageIntField(v, "model", nil, nil)
	if err != nil && shared == nil {
		return err
	}
	var model map[string]any
	if shared != nil {
		hash, err := garageHash(shared["model"])
		if err != nil {
			return err
		}
		modelID = int64(hash)
	}
	model = garageObj(ed.garageModels()[fmt.Sprintf("%d", modelID)])
	if len(model) == 0 || toUint32(modelID) == 0x5e2e6cb6 {
		return newErr("bad_value", "此车型不可添加")
	}
	buildKey := toString(v["build"])
	if buildKey == "" {
		buildKey = fmt.Sprintf("%d:stock", modelID)
	}
	build := shared
	if build == nil {
		build = garageObj(ed.garageBuilds()[buildKey])
	}
	if shared == nil && len(build) > 0 {
		if buildModel, ok := garageInt(build["model"]); !ok || buildModel != modelID {
			return newErr("bad_value")
		}
	}
	if !garageBoolField(v, "experimental") && (model["road"] != true || buildKey != fmt.Sprintf("%d:stock", modelID)) {
		return newErr("bad_value", "该车型或配置需要确认实验选项")
	}
	cars, err := ed.garageCars()
	if err != nil {
		return err
	}
	if len(cars) >= 40 {
		return newErr("bad_value", "车辆已达 40 辆，请先删除一辆")
	}
	spots, err := ed.garageSpots()
	if err != nil {
		return err
	}
	target, err := ed.garageTarget(v, nil, spots, cars)
	if err != nil {
		return err
	}
	if prop := garageObj(ed.garageProperties()[fmt.Sprintf("%d", target.Property)]); toString(prop["kind"]) == "impound" {
		return newErr("bad_value", "不能将新车添加到扣押车场")
	}
	noRecord := toString(v["record"]) == "none" || len(build) == 0
	if noRecord && !garageBoolField(v, "experimental") {
		return newErr("bad_value", "该车型没有完整配置，请选择其他车型或确认实验选项")
	}
	if !ed.tree.Has(garagePayloadBlockID) && !noRecord {
		return newErr("layout_changed", "存档缺少车辆配置区块")
	}
	var payloadKey uint32
	if !noRecord {
		used, err := ed.garageUsedPayloadIDs()
		if err != nil {
			return err
		}
		payloadKey, err = garageFreePayloadID(used)
		if err != nil {
			return err
		}
	}
	var parts []uint32
	if shared == nil {
		if raw, ok := build["parts"].([]any); ok {
			for _, item := range raw {
				if n, ok := garageInt(item); ok {
					p := toUint32(n)
					if !garageOmitParts[p] {
						parts = append(parts, p)
					}
				}
			}
		}
	} else {
		if raw, ok := shared["words"].([]any); ok {
			for _, item := range raw {
				hash, err := garageHash(item)
				if err != nil {
					return err
				}
				if !garageOmitParts[hash] {
					parts = append(parts, hash)
				}
			}
		}
	}
	explicitPlate := strings.TrimSpace(toString(v["plate"]))
	plate := "XCS  AVE"
	if shared != nil {
		plate = toString(shared["plate"])
	}
	if explicitPlate != "" {
		plate, err = garagePlate(explicitPlate)
		if err != nil {
			return err
		}
	}
	if explicitPlate != "" || shared == nil {
		filtered := parts[:0]
		for _, p := range parts {
			if _, isPlateWord := garagePlateWords[p]; !isPlateWord {
				filtered = append(filtered, p)
			}
		}
		parts = filtered
	}
	var slotModel map[string]any
	if borrowedRaw, has := v["slotModel"]; has && borrowedRaw != nil {
		borrowed, err := garageIntField(v, "slotModel", nil, nil)
		if err != nil {
			return err
		}
		if borrowed != 0 {
			slotModel = garageObj(ed.garageModels()[fmt.Sprintf("%d", borrowed)])
		}
	}
	if slotModel != nil {
		if slotModel["road"] != true || !garageBoolField(v, "experimental") || !garageSpecialModelCategory(toString(model["category"])) {
			return newErr("bad_value", "仅特殊车辆可使用道路车辆的呼叫槽位")
		}
	}
	serialSource := make([]uint32, 0, len(cars))
	for _, car := range cars {
		if s, err := ed.garageValue(car, garageGVSerial); err == nil {
			serialSource = append(serialSource, s)
		}
	}
	tracked, err := ed.garageTrackedSerials()
	if err != nil {
		return err
	}
	for serial := range tracked {
		serialSource = append(serialSource, serial)
	}
	serial := garageFresh(serialSource)
	owner, err := garageIntMinMax(v, "owner", 0, 0xffffffff)
	if err != nil {
		owner = 0
	}
	itemValue := model["item"]
	if slotModel != nil {
		itemValue = slotModel["item"]
	}
	extra := map[string]any{
		garageGVImpound:     int64(0),
		garageGVPark:        int64(target.slot()),
		garageGVSerial:      int64(serial),
		"$0xb3d46c50":       int64(0),
		"$0xa5a2cfed":       int64(0),
		garagePayloadRefKey: int64(payloadKey),
		garageGVBits:        int64(32),
		garageGVOwner:       owner,
		garageGVProperty:    int64(target.Property),
		garageGVRepair:      int64(0),
		garageNamedPresetKey: func() int64 {
			if shared == nil {
				return mustInt64(build["preset"])
			}
			hash, _ := garageHash(shared["preset"])
			return int64(hash)
		}(),
		garageGVValid: true,
		garageGVRadio: int64(0),
	}
	vehicleTable := garageObj(ed.garageGroupsFor(target.Group)[inventoryTables[garageVehicleTableIdx]])
	for _, name := range []string{"NameOptions1", "NameOptions2"} {
		key := saveKey(hashName(name))
		if _, has := vehicleTable[key]; has {
			extra[key] = int64(0)
		}
	}
	for key := range garageSignedColumns {
		rawValue, has := extra[key]
		if !has {
			continue
		}
		if _, exists := vehicleTable[key]; !exists {
			continue
		}
		if n, ok := garageJSONInt(rawValue); ok {
			col, err := column(vehicleTable, key)
			if err != nil {
				return err
			}
			signed, err := garageColumnInteger(col, n, true)
			if err != nil {
				return err
			}
			extra[key] = signed
		}
	}
	var children []any
	if shared == nil {
		built := ed.garageBuildChildren(model, build, parts)
		children = make([]any, 0, len(built))
		for _, child := range built {
			children = append(children, child)
		}
	} else if rawRows, ok := shared["rows"].([]any); ok {
		for _, raw := range rawRows {
			row, ok := raw.([]any)
			if !ok || len(row) < 4 {
				continue
			}
			item, _ := garageHash(row[0])
			slot, _ := garageHash(row[1])
			children = append(children, map[string]any{
				"table": mainTable, "item": int64(item), "slot": int64(slot), "flag": row[2], "qty": row[3],
			})
		}
	}
	row := map[string]any{
		"table":    inventoryTables[garageVehicleTableIdx],
		"item":     itemValue,
		"slot":     int64(target.slot()),
		"qty":      int64(1),
		"flag":     false,
		"extra":    extra,
		"children": children,
	}
	added, err := ed.garageInsert(target.Group, target.Parent, []map[string]any{row}, ed.garageRetired())
	if err != nil {
		return err
	}
	if !noRecord {
		specValue := mustInt64(build["spec"])
		if garageBoolField(v, "policeSpec") {
			raw, ok := ed.garagePoliceSpecs()[fmt.Sprintf("%d", modelID)]
			if !ok {
				return newErr("bad_value", "此车型没有可用警用规格")
			}
			specValue, _ = garageInt(raw)
		}
		if shared != nil {
			specValue = int64(hashName(garageModelName(model) + "_base_spec"))
		}
		record, err := garageRecordCreate(toUint32(modelID), toUint32(specValue), payloadKey, parts, plate, 2)
		if err != nil {
			return err
		}
		payloadRaw, err := garageTreePayload(ed.tree, garagePayloadBlockID)
		if err != nil {
			return err
		}
		payload, ok := payloadRaw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		rowsRaw, err := garageAt(payload, garagePayloadRowsKey)
		if err != nil {
			return err
		}
		rows, ok := rowsRaw.([]any)
		if !ok {
			return newErr("layout_changed")
		}
		rows = append(rows, map[string]any{
			garagePayloadIDKey:   int64(payloadKey),
			garagePayloadKindKey: int64(1),
			garagePayloadCRCKey:  int64(record.crc()),
			garagePayloadDataKey: map[string]any{
				"$content": "char_array",
				"$data":    garageBytesToAny(record.bytes),
			},
		})
		payload[garagePayloadRowsKey] = rows
	}
	created, err := ed.garageRecord(target.Group, added[0])
	if err != nil {
		return err
	}
	if shared != nil {
		if names, ok := shared["name"].([]any); ok {
			if err := ed.garageApplyName(created, names); err != nil {
				return err
			}
		}
	}
	spots, err = ed.garageSpots()
	if err != nil {
		return err
	}
	spot, hasSpot, err := ed.garageSpotOf(created, spots)
	if err != nil {
		return err
	}
	currentKey, err := ed.garageValue(created, garagePayloadRefKey)
	if err != nil {
		return err
	}
	if !hasSpot || spot.id() != target.id() || currentKey != payloadKey {
		return newErr("layout_changed", "新增车辆校验失败")
	}
	if !noRecord {
		if _, err := ed.garageRecordOf(created); err != nil {
			return err
		}
	}
	hasCounters, err := ed.garageHasCompendiumCounters()
	if err != nil {
		return err
	}
	if hasCounters && garageModelName(model) != "" {
		name := garageModelName(model)
		if err := ed.garageDiscoverVehicles(&name, nil); err != nil {
			return err
		}
	}
	return ed.garageBudget()
}

func ptrInt64(value int64) *int64 { return &value }

func (ed *editor) garageGroupsFor(group int64) map[string]any {
	groups, err := ed.inv.groups()
	if err != nil || group < 0 || int(group) >= len(groups) {
		return map[string]any{}
	}
	return garageObj(groups[group])
}

func (ed *editor) applyGarageExtra(v map[string]any, action string) (bool, error) {
	switch action {
	case "garage_upgrade", "garage_upgrade_all", "garage_untag_all", "garage_untrack_all", "garage_edition", "garage_tracker_unlock":
	default:
		return false, nil
	}
	if !garageBoolField(v, "experimental") {
		return true, newErr("bad_value", "请确认实验选项")
	}
	switch action {
	case "garage_upgrade":
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		return true, ed.garageApplyUpgrade(car, v)
	case "garage_upgrade_all":
		cars, err := ed.garageCars()
		if err != nil {
			return true, err
		}
		spots, err := ed.garageSpots()
		if err != nil {
			return true, err
		}
		for _, car := range cars {
			if _, hasSpot, err := ed.garageSpotOf(car, spots); err != nil {
				return true, err
			} else if !hasSpot {
				continue
			}
			record, err := ed.garageRecordOf(car)
			if err != nil {
				return true, err
			}
			if record == nil || !record.garageForm() {
				continue
			}
			current, err := ed.garageRecord(car.Group, car.UID)
			if err != nil {
				return true, err
			}
			if err := ed.garageApplyUpgrade(current, v); err != nil {
				return true, err
			}
		}
		return true, nil
	case "garage_untag_all", "garage_untrack_all":
		cars, err := ed.garageCars()
		if err != nil {
			return true, err
		}
		spots, err := ed.garageSpots()
		if err != nil {
			return true, err
		}
		for _, car := range cars {
			if _, hasSpot, err := ed.garageSpotOf(car, spots); err != nil {
				return true, err
			} else if !hasSpot {
				continue
			}
			record, err := ed.garageRecordOf(car)
			if err != nil {
				return true, err
			}
			if record == nil || !record.garageForm() {
				continue
			}
			current, err := ed.garageRecord(car.Group, car.UID)
			if err != nil {
				return true, err
			}
			if err := ed.garageApplyClearTag(current, action == "garage_untag_all"); err != nil {
				return true, err
			}
		}
		return true, nil
	case "garage_edition":
		return true, ed.garageApplyEdition(v)
	case "garage_tracker_unlock":
		return true, ed.garageApplyTrackerUnlock()
	}
	return false, nil
}

func (ed *editor) garageApplyUpgrade(car InvRecord, v map[string]any) error {
	if err := ed.garageUnique(car, true, true); err != nil {
		return err
	}
	model, err := ed.garageModelOf(car)
	if err != nil {
		return err
	}
	overwrite := garageBoolField(v, "overwrite")
	for _, name := range []string{"turbo", "transmission", "nitrous"} {
		if _, has := v[name]; has && !garageBoolField(v, name) {
			continue
		}
		specRaw, ok := ed.garageUpgradeSpecs()[name].([]any)
		if !ok || len(specRaw) < 4 {
			continue
		}
		suffix := toString(specRaw[3])
		part, _ := garageInt(specRaw[2])
		item, _ := garageInt(specRaw[1])
		slot := hashVar("slotid_vmod_%s_base_%s", garageModelName(model), suffix)
		children, err := ed.garageChildren(car.Group, car.UID)
		if err != nil {
			return err
		}
		var slotChildren []InvRecord
		for _, child := range children {
			if child.Slot == slot {
				slotChildren = append(slotChildren, child)
			}
		}
		if !overwrite {
			conflict := false
			for _, child := range slotChildren {
				if int64(child.Item) != item {
					conflict = true
				}
			}
			if conflict {
				continue
			}
		}
		current, err := ed.garageRecord(car.Group, car.UID)
		if err != nil {
			return err
		}
		record, err := ed.garageRecordOf(current)
		if err != nil {
			return err
		}
		if record == nil {
			return newErr("bad_value", "此车缺少配置记录，请先重建")
		}
		hasPart := false
		for _, p := range record.parts() {
			if int64(p) == part {
				hasPart = true
				break
			}
		}
		if hasPart && len(slotChildren) == 1 && int64(slotChildren[0].Item) == item {
			continue
		}
		previous := map[uint32]bool{}
		if slotSpec := garageObj(garageObj(ed.garageSlots()[fmt.Sprintf("%d", mustInt64(model["id"]))])[suffix]); len(slotSpec) > 0 {
			if list, ok := slotSpec["options"].([]any); ok {
				for _, raw := range list {
					if n, ok := garageInt(raw); ok {
						previous[toUint32(n)] = true
					}
				}
			}
		}
		words := make([]uint32, 0, len(record.parts())+1)
		for _, p := range record.parts() {
			if !previous[p] && int64(p) != part {
				words = append(words, p)
			}
		}
		words = append(words, toUint32(part))
		for _, child := range slotChildren {
			if child.Amount != 1 {
				return newErr("layout_changed", "配件项含有其他内容，无法安全替换")
			}
			if err := ed.garageRemoveSubtree(child.Group, child.UID, ed.garageRetired()); err != nil {
				return err
			}
		}
		current, err = ed.garageRecord(car.Group, car.UID)
		if err != nil {
			return err
		}
		if _, err := ed.garageInsert(current.Group, current.UID, []map[string]any{{
			"table": mainTable, "item": item, "slot": int64(slot), "qty": int64(1), "flag": false,
		}}, ed.garageRetired()); err != nil {
			return err
		}
		current, err = ed.garageRecord(car.Group, car.UID)
		if err != nil {
			return err
		}
		updated, err := record.withParts(words)
		if err != nil {
			return err
		}
		if err := ed.garageWriteRecord(current, updated); err != nil {
			return err
		}
	}
	return ed.garageBudget()
}

func hashVar(pattern string, args ...any) uint32 {
	return hashName(fmt.Sprintf(pattern, args...))
}

func (ed *editor) garageApplyEdition(v map[string]any) error {
	modelID, err := garageIntField(v, "model", nil, nil)
	if err != nil {
		return err
	}
	edition := garageObj(ed.garageEditions()[fmt.Sprintf("%d", modelID)])
	if len(edition) == 0 {
		return newErr("bad_value", "该车型没有版本专属配置")
	}
	cars, err := ed.garageCars()
	if err != nil {
		return err
	}
	for _, car := range cars {
		model, err := ed.garageModelOf(car)
		if err != nil {
			return err
		}
		if mustInt64(model["id"]) == modelID {
			return nil
		}
	}
	property, ok := garageInt(edition["garage"])
	if !ok {
		return newErr("bad_value", "该车型没有版本专属配置")
	}
	if _, err := ed.garageGrantProperty(property, true); err != nil {
		return err
	}
	spots, err := ed.garageSpots()
	if err != nil {
		return err
	}
	cars, err = ed.garageCars()
	if err != nil {
		return err
	}
	var target *garageSpot
	for i := range spots {
		spot := spots[i]
		if int64(spot.Property) != property || spot.Ambient {
			continue
		}
		if _, occupied, err := ed.garageOccupant(spot, cars, spots); err != nil {
			return err
		} else if !occupied {
			copied := spot
			target = &copied
			break
		}
	}
	if target == nil {
		return newErr("bad_value", "专属车库没有空车位")
	}
	previous := map[int64]bool{}
	for _, car := range cars {
		previous[car.UID] = true
	}
	next := cloneMap(v)
	next["spot"] = target.id()
	next["experimental"] = true
	if err := ed.garageApplyAdd(next, nil); err != nil {
		return err
	}
	cars, err = ed.garageCars()
	if err != nil {
		return err
	}
	var created InvRecord
	found := false
	for _, car := range cars {
		if !previous[car.UID] {
			created = car
			found = true
			break
		}
	}
	if !found {
		return newErr("layout_changed", "新增车辆校验失败")
	}
	deliveredBits := int64(64)
	if raw, ok := garageInt(edition["delivered_bits"]); ok {
		deliveredBits = raw
	}
	if err := ed.garageSet(created, garageGVBits, deliveredBits, false); err != nil {
		return err
	}
	preset := int64(0)
	if raw, ok := garageInt(edition["delivered_preset"]); ok {
		preset = raw
	}
	if err := ed.garageSet(created, garageNamedPresetKey, preset, false); err != nil {
		return err
	}
	children, err := ed.garageChildren(created.Group, created.UID)
	if err != nil {
		return err
	}
	rows := []map[string]any{}
	kitSlot, _ := garageInt(edition["kit_slot"])
	hasKit := false
	for _, child := range children {
		if int64(child.Slot) == kitSlot {
			hasKit = true
		}
	}
	if !hasKit {
		kit, _ := garageInt(edition["kit"])
		rows = append(rows, map[string]any{
			"table": mainTable, "item": kit, "slot": kitSlot, "qty": int64(1), "flag": false,
		})
	}
	registrationSlot := hashName("slotid_registration")
	hasRegistration := false
	for _, child := range children {
		if child.Slot == registrationSlot {
			hasRegistration = true
		}
	}
	if !hasRegistration {
		registration, _ := garageInt(edition["registration"])
		rows = append(rows, map[string]any{
			"table": mainTable, "item": registration, "slot": int64(registrationSlot), "qty": int64(1), "flag": true,
		})
	}
	if len(rows) > 0 {
		if _, err := ed.garageInsert(created.Group, created.UID, rows, ed.garageRetired()); err != nil {
			return err
		}
	}
	return ed.garageBudget()
}

func (ed *editor) garageApplyTrackerUnlock() error {
	if !ed.tree.Has(0x86572177) {
		return newErr("layout_changed")
	}
	block, err := ed.tree.Block(0x86572177)
	if err != nil {
		return err
	}
	ambient, err := garageAt(block, "$0x24d043f2", "$0x86572177", "$0x45a134ec")
	if err != nil {
		return err
	}
	ambientMap, ok := ambient.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	contacts, ok := ambientMap["$0xf0bdb803"].([]any)
	if !ok {
		return newErr("layout_changed")
	}
	var contact map[string]any
	hits := 0
	for _, raw := range contacts {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, err := refID(row["$0xe30a73b2"])
		if err != nil {
			return err
		}
		if id == 0x7915dfdf {
			contact = row
			hits++
		}
	}
	if hits != 1 || contact == nil {
		return newErr("bad_value", "请先在游戏中认识相关联系人，再解锁追踪器拆除")
	}
	state, ok := garageJSONInt(contact["$0x4b621302"])
	if !ok {
		return newErr("bad_value", "请先在游戏中认识相关联系人，再解锁追踪器拆除")
	}
	unlock, err := ed.tree.Payload(0x6df5d2cf)
	if err != nil {
		return err
	}
	unlockMap, ok := unlock.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	ids, err := column(unlockMap, "$0xc17a88eb")
	if err != nil {
		return err
	}
	states, err := column(unlockMap, "$0xd681b464")
	if err != nil {
		return err
	}
	if len(ids) != len(states) {
		return newErr("layout_changed")
	}
	for id, value := range map[uint32]int64{0x74113c00: 15, 0x143011d4: 2} {
		index := -1
		for i, raw := range ids {
			ref, err := refID(raw)
			if err != nil {
				return err
			}
			if ref == id {
				if index >= 0 {
					return newErr("layout_changed")
				}
				index = i
			}
		}
		if index < 0 {
			return newErr("layout_changed")
		}
		current, ok := garageJSONInt(states[index])
		if !ok {
			return newErr("layout_changed")
		}
		if id == 0x74113c00 {
			states[index] = value
		} else {
			states[index] = current | value
		}
	}
	garageAssignColumn(unlockMap, "$0xc17a88eb", ids)
	garageAssignColumn(unlockMap, "$0xd681b464", states)
	contact["$0x4b621302"] = state | 0x40
	persistent, err := ed.tree.Block(0xc5c89169)
	if err != nil {
		return err
	}
	persistentRoot, err := garageAt(persistent, "$0x24d043f2", "$0xc5c89169", "$0x45a134ec")
	if err != nil {
		return err
	}
	rootMap, ok := persistentRoot.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	booleans, ok := rootMap["$0x7e28a2a9"].([]any)
	if !ok {
		return newErr("layout_changed")
	}
	for _, id := range []uint32{0x1b81b212, 0x247feca8} {
		var target map[string]any
		count := 0
		for _, raw := range booleans {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			ref, err := refID(row["$0x6098a50e"])
			if err != nil {
				return err
			}
			if ref == id {
				target = row
				count++
			}
		}
		if count > 1 {
			return newErr("layout_changed")
		}
		if count == 0 {
			booleans = append(booleans, map[string]any{
				"$0x6098a50e": map[string]any{"$data": fmt.Sprintf("0x%x", id)},
				"$0xf4e53011": true,
			})
		} else {
			target["$0xf4e53011"] = true
		}
	}
	garageAssignColumn(rootMap, "$0x7e28a2a9", booleans)
	return nil
}

func (ed *editor) garageLedger() error {
	if !ed.tree.Has(0x6296c122) {
		return newErr("layout_changed", "该存档缺少银行流水")
	}
	block, err := ed.tree.Block(0x6296c122)
	if err != nil {
		return err
	}
	root, err := garageAt(block, "$0x24d043f2", "$0x6296c122", "$0x45a134ec")
	if err != nil {
		return err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return newErr("layout_changed", "该存档没有可用银行流水")
	}
	list, ok := rootMap["$0x1e1e8a08"].([]any)
	if !ok || len(list) == 0 {
		return newErr("layout_changed", "该存档没有可用银行流水")
	}
	var last map[string]any
	for i := len(list) - 1; i >= 0; i-- {
		if row, ok := list[i].(map[string]any); ok {
			last = row
			break
		}
	}
	if last == nil {
		return newErr("layout_changed")
	}
	balance, ok := garageJSONInt(last["$0x818f6f6d"])
	if !ok {
		return newErr("layout_changed")
	}
	var maxID int64
	for _, raw := range list {
		row, ok := raw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		id, ok := garageJSONInt(row["$0x9d8e7980"])
		if !ok {
			return newErr("layout_changed")
		}
		if id > maxID {
			maxID = id
		}
	}
	id := maxID + 1
	if id > math.MaxInt64 || id < 0 {
		return newErr("bad_value")
	}
	list = append(list, map[string]any{
		"$0x9d8e7980": id,
		"$0x6d0bd92f": int64(0xc0000002),
		"$0xf0e40798": map[string]any{"$data": "0x00000000"},
		"$0x37f7ebed": map[string]any{"$data": "0x00000000"},
		"$0xd876c338": map[string]any{"$data": "0xbde010d8"},
		"$0xcfcdc72c": int64(0),
		"$0x706a1287": int64(6980245290434382473),
		"$0xa662d8be": int64(0),
		"$0x818f6f6d": balance,
	})
	if len(list) > 100 {
		list = list[len(list)-100:]
	}
	rootMap["$0x1e1e8a08"] = list
	return nil
}

func (ed *editor) garageApplyImport(v map[string]any) error {
	cars, err := garageVehicleFileDecode(toString(v["text"]))
	if err != nil {
		return err
	}
	for _, car := range cars {
		if err := ed.garageValidateShared(car); err != nil {
			return err
		}
	}
	if garageBoolField(v, "replace") && len(cars) != 1 {
		return newErr("bad_value", "原位替换每次只能导入一辆车")
	}
	for index, car := range cars {
		if garageBoolField(v, "replace") {
			if err := ed.garageApplyReplace(v, car); err != nil {
				return err
			}
		} else {
			next := cloneMap(v)
			if index > 0 {
				next["spot"] = ""
			}
			if err := ed.garageApplyAdd(next, car); err != nil {
				return err
			}
		}
	}
	return nil
}

// garageValidateShared ports _garageValidateShared for imported vehicle files.
func (ed *editor) garageValidateShared(car map[string]any) error {
	allowedKeys := map[string]bool{
		"model": true, "preset": true, "name": true, "plate": true,
		"words": true, "rows": true, "label": true, "note": true,
	}
	for key := range car {
		if !allowedKeys[key] {
			return newErr("bad_value", "车辆文件包含非车辆字段")
		}
	}
	modelHash, err := garageHash(car["model"])
	if err != nil {
		return err
	}
	model := garageObj(ed.garageModels()[fmt.Sprintf("%d", modelHash)])
	if len(model) == 0 || modelHash == 0x5e2e6cb6 {
		return newErr("bad_value", "车辆文件中的车型不可使用")
	}
	preset := car["preset"]
	if preset == nil {
		preset = int64(0)
	}
	if _, err := garageHash(preset); err != nil {
		return err
	}
	plate, ok := car["plate"].(string)
	if !ok || len(plate) != 8 || !garageModulePlateRE.MatchString(plate) {
		return newErr("bad_value", "车辆文件的车牌无效")
	}
	wordsRaw, wordsOK := car["words"].([]any)
	rowsRaw, rowsOK := car["rows"].([]any)
	if !wordsOK || len(wordsRaw) == 0 || len(wordsRaw) > 1024 || !rowsOK || len(rowsRaw) > 256 {
		return newErr("bad_value", "导入车辆的配件数据无效")
	}
	parsed := make([]uint32, 0, len(wordsRaw))
	seenWords := map[uint32]bool{}
	for _, raw := range wordsRaw {
		word, err := garageHash(raw)
		if err != nil {
			return err
		}
		if seenWords[word] || word == 0 || word == 0xffffffff || garageTrackerParts[word] || word == 0x41c9fac3 {
			return newErr("bad_value", "导入车辆包含重复或禁止写入的配件")
		}
		seenWords[word] = true
		parsed = append(parsed, word)
	}
	knownWords := map[uint32]bool{}
	for word := range garagePlateWords {
		knownWords[word] = true
	}
	for _, entry := range ed.garageOrderedEntries("builds") {
		if list, ok := entry.value["parts"].([]any); ok {
			for _, raw := range list {
				if n, ok := garageInt(raw); ok {
					knownWords[toUint32(n)] = true
				}
			}
		}
	}
	for _, rawSlots := range ed.garageSlots() {
		for _, rawSlot := range garageObj(rawSlots) {
			if slot := garageObj(rawSlot); len(slot) > 0 {
				if list, ok := slot["options"].([]any); ok {
					for _, raw := range list {
						if n, ok := garageInt(raw); ok {
							knownWords[toUint32(n)] = true
						}
					}
				}
			}
		}
	}
	for _, word := range parsed {
		if !knownWords[word] {
			return newErr("bad_value", "导入车辆包含无法识别的配置部件")
		}
	}
	modelID := modelHash
	modelName := garageModelName(model)
	validItems := map[uint32]bool{
		0x1b0f3a0e: true, 0x7521f812: true, 0xf976a238: true,
		0xd43ad209: true, 0x9b13bceb: true, 0x7e417c7c: true,
		hashName("vehicle_trunk_storage_2"): true,
		hashName("vehicle_trunk_storage_4"): true,
		hashName("vehicle_trunk_storage_6"): true,
	}
	for _, raw := range ed.garageShopItems() {
		if n, ok := garageInt(raw); ok {
			validItems[toUint32(n)] = true
		}
	}
	validSlots := map[uint32]bool{
		hashName("slotid_trunk"):        true,
		hashName("slotid_registration"): true,
	}
	for _, suffix := range []string{"bodywork", "engine", "interior", "wheels", "tires"} {
		validSlots[hashName("slotid_vmod_"+modelName+"_base_wear_"+suffix)] = true
	}
	for suffix := range ed.garageSlotLabels() {
		validSlots[hashName("slotid_vmod_"+modelName+"_base_"+suffix)] = true
	}
	pairs := map[uint32]map[uint32]bool{}
	allow := func(slot, item uint32) {
		if pairs[slot] == nil {
			pairs[slot] = map[uint32]bool{}
		}
		pairs[slot][item] = true
	}
	for _, n := range []int64{2, 4, 6} {
		allow(hashName("slotid_trunk"), hashName("vehicle_trunk_storage_"+itoa64(n)))
	}
	allow(hashName("slotid_registration"), 0x1b0f3a0e)
	if edition := garageObj(ed.garageEditions()[fmt.Sprintf("%d", modelID)]); len(edition) > 0 {
		if kitSlot, ok := garageInt(edition["kit_slot"]); ok {
			slot := toUint32(kitSlot)
			validSlots[slot] = true
			if kit, ok := garageInt(edition["kit"]); ok {
				validItems[toUint32(kit)] = true
				allow(slot, toUint32(kit))
			}
		}
		if registration, ok := garageInt(edition["registration"]); ok {
			validItems[toUint32(registration)] = true
			allow(hashName("slotid_registration"), toUint32(registration))
		}
	}
	wear := map[string]uint32{
		"bodywork": 0x7521f812, "engine": 0xf976a238, "interior": 0xd43ad209,
		"wheels": 0x9b13bceb, "tires": 0x7e417c7c,
	}
	for suffix, item := range wear {
		allow(hashName("slotid_vmod_"+modelName+"_base_wear_"+suffix), item)
	}
	shop := ed.garageShopItems()
	for suffix, rawSpec := range garageObj(ed.garageSlots()[fmt.Sprintf("%d", modelID)]) {
		spec := garageObj(rawSpec)
		options, _ := spec["options"].([]any)
		for _, raw := range options {
			part, ok := garageInt(raw)
			if !ok {
				continue
			}
			if item, ok := garageInt(shop[fmt.Sprintf("%d", part)]); ok {
				allow(hashName("slotid_vmod_"+modelName+"_base_"+suffix), toUint32(item))
			}
		}
	}
	for _, entry := range ed.garageOrderedEntries("builds") {
		if toUint32(mustInt64(entry.value["model"])) != modelID {
			continue
		}
		if children, ok := entry.value["children"].([]any); ok {
			for _, raw := range children {
				row, ok := raw.([]any)
				if !ok || len(row) < 2 {
					continue
				}
				item, _ := garageInt(row[0])
				slot, _ := garageInt(row[1])
				altItem, _ := garageInt(row[0])
				altSlot, _ := garageInt(row[1])
				_ = altItem
				_ = altSlot
				allow(toUint32(slot), toUint32(item))
				validSlots[toUint32(slot)] = true
				validItems[toUint32(item)] = true
			}
		}
	}
	occupied := map[uint32]bool{}
	for _, raw := range rowsRaw {
		row, ok := raw.([]any)
		if !ok || len(row) != 4 {
			return newErr("bad_value", "车辆文件的车辆子项无效")
		}
		if _, ok := row[2].(bool); !ok {
			return newErr("bad_value", "车辆文件的车辆子项无效")
		}
		if n, ok := garageInt(row[3]); !ok || n != 1 {
			return newErr("bad_value", "车辆文件的车辆子项无效")
		}
		item, err := garageHash(row[0])
		if err != nil {
			return err
		}
		slot, err := garageHash(row[1])
		if err != nil {
			return err
		}
		if !validItems[item] || !validSlots[slot] || !pairs[slot][item] || occupied[slot] || garageTrackerItems[item] {
			return newErr("bad_value", "车辆文件包含物品、重复车位或非车辆配件")
		}
		occupied[slot] = true
	}
	namesRaw := car["name"]
	if namesRaw == nil {
		namesRaw = []any{int64(0), int64(0)}
	}
	names, ok := namesRaw.([]any)
	if !ok || len(names) != 2 {
		return newErr("bad_value", "车辆文件的车辆名称无效")
	}
	allowedNames := map[uint32]bool{0: true}
	for _, row := range ed.garageNameRows() {
		if n, ok := garageInt(row["hash"]); ok {
			allowedNames[toUint32(n)] = true
		}
	}
	for _, raw := range names {
		hash, err := garageHash(raw)
		if err != nil || !allowedNames[hash] {
			return newErr("bad_value", "车辆文件的车辆名称无效")
		}
	}
	car["name"] = names
	return nil
}

func (ed *editor) applyVehicleLegacy(v map[string]any, action string) (bool, error) {
	switch action {
	case "vehicle_add":
		// Fallback vehicle-add path for saves without the garage catalogue; the
		// bundled catalogue always uses the garage_add flow instead.
		return true, newErr("bad_request", "vehicle_add is replaced by garage_add")
	case "model":
		car, err := ed.garageCar(v)
		if err != nil {
			return true, err
		}
		modelID, err := garageIntField(v, "model", nil, nil)
		if err != nil {
			return true, err
		}
		model := garageObj(ed.garageModels()[fmt.Sprintf("%d", modelID)])
		if len(model) == 0 {
			return true, newErr("bad_request")
		}
		return true, ed.garageSet(car, itemCol, model["item"], false)
	case "plate":
		payloadRaw, err := garageIntField(v, "payload", nil, nil)
		if err != nil {
			return true, err
		}
		text, err := garagePlateText(toString(v["text"]))
		if err != nil {
			return true, err
		}
		rows, err := ed.garagePayloadRows()
		if err != nil {
			return true, err
		}
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			id, ok := garageJSONInt(row[garagePayloadIDKey])
			if !ok || toUint32(id) != toUint32(payloadRaw) {
				continue
			}
			values, err := column(row, garagePayloadDataKey)
			if err != nil {
				return true, err
			}
			rawBytes, err := garageRawBytes(values)
			if err != nil {
				return true, err
			}
			crcRaw, _ := garageJSONInt(row[garagePayloadCRCKey])
			crcValue := toUint32(crcRaw)
			record, err := garageRecordRead(rawBytes, &crcValue)
			if err != nil {
				return true, err
			}
			updated, err := record.withPlate(text)
			if err != nil {
				return true, err
			}
			if err := ed.garageWriteRecordPayload(row, updated); err != nil {
				return true, err
			}
			return true, nil
		}
		return true, newErr("selection_changed")
	}
	return false, nil
}

func (ed *editor) garageWriteRecordPayload(row map[string]any, value *garageRecord) error {
	oldRaw, ok := garageJSONInt(row[garagePayloadCRCKey])
	if !ok {
		return newErr("layout_changed")
	}
	crc := value.crc()
	newCRC := int64(crc)
	if oldRaw < 0 && crc > 0x7fffffff {
		newCRC = int64(crc) - 0x100000000
	}
	row[garagePayloadCRCKey] = newCRC
	bytesList := garageBytesToAny(value.bytes)
	if target, ok := row[garagePayloadDataKey].(map[string]any); ok {
		target["$data"] = bytesList
	} else {
		row[garagePayloadDataKey] = bytesList
	}
	return nil
}

// sortedMapKeys is a small deterministic helper used by tests and validation.
func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
