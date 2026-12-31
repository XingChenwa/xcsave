package xcengine

import (
	"sort"
	"strconv"
	"strings"
)

// Garage world model: spots/occupancy, tracking state, budget, inventory
// validation and the build-children table (game_garage.dart).

type garageSpot struct {
	Group    int64
	Parent   int64
	Property uint32
	Index    int
	Ambient  bool
}

func itoa64(value int64) string { return strconv.FormatInt(value, 10) }

func (s garageSpot) id() string {
	return itoa64(s.Group) + ":" + itoa64(s.Parent) + ":" + itoa(s.Index)
}

func (s garageSpot) slot() uint32 { return hashName("slotid_vehicle_" + itoa(s.Index)) }

type garageRecordKey struct {
	Group int64
	UID   int64
}

// garageCars mirrors _garageCars: every inventory row in the vehicle table
// (across all groups), in record order.
func (ed *editor) garageCars() ([]InvRecord, error) {
	records, err := ed.garageRecords()
	if err != nil {
		return nil, err
	}
	cars := make([]InvRecord, 0)
	for _, r := range records {
		if r.Table == inventoryTables[garageVehicleTableIdx] {
			cars = append(cars, r)
		}
	}
	return cars, nil
}

// garageVehicleParentUID mirrors _vehicleParentUid.
func (ed *editor) garageVehicleParentUID(record InvRecord) (int64, bool, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return 0, false, err
	}
	if record.Group < 0 || int(record.Group) >= len(groups) {
		return 0, false, newErr("layout_changed")
	}
	group, ok := groups[record.Group].(map[string]any)
	if !ok {
		return 0, false, newErr("layout_changed")
	}
	parents, err := column(group, parentList)
	if err != nil {
		return 0, false, err
	}
	if record.Parent < 0 || record.Parent >= int64(len(parents)) {
		return 0, false, nil
	}
	value := parents[record.Parent]
	if n, ok := garageJSONInt(value); ok {
		return n, true, nil
	}
	return 0, false, nil
}

// garageSpots mirrors _garageSpots: expand every garage_01/02/03 container row
// (slotid_garage) into its parking spaces, resolving the owning property via
// the parent chain.
func (ed *editor) garageSpots() ([]garageSpot, error) {
	records, err := ed.garageRecords()
	if err != nil {
		return nil, err
	}
	byID := make(map[garageRecordKey]InvRecord, len(records))
	for _, r := range records {
		byID[garageRecordKey{Group: r.Group, UID: r.UID}] = r
	}
	capacities := map[uint32]int{
		hashName("garage_01"): 1,
		hashName("garage_02"): 2,
		hashName("garage_03"): 3,
	}
	slotGarage := hashName("slotid_garage")
	slotAmbient := hashName("slotid_garage_container_ambient")
	slotProperty := hashName("slotid_property")
	result := make([]garageSpot, 0)
	for _, container := range records {
		capacity, ok := capacities[container.Item]
		if !ok || container.Slot != slotGarage {
			continue
		}
		parentUID, hasParent, err := ed.garageVehicleParentUID(container)
		if err != nil {
			return nil, err
		}
		var ancestor *InvRecord
		if hasParent {
			if found, ok := byID[garageRecordKey{Group: container.Group, UID: parentUID}]; ok {
				copied := found
				ancestor = &copied
			}
		}
		ambient := ancestor != nil && ancestor.Slot == slotAmbient
		visited := map[int64]bool{container.UID: true}
		for ancestor != nil && ancestor.Slot != slotProperty {
			if visited[ancestor.UID] {
				return nil, newErr("layout_changed")
			}
			visited[ancestor.UID] = true
			nextUID, has, err := ed.garageVehicleParentUID(*ancestor)
			if err != nil {
				return nil, err
			}
			if !has {
				ancestor = nil
				break
			}
			found, ok := byID[garageRecordKey{Group: ancestor.Group, UID: nextUID}]
			if !ok {
				ancestor = nil
				break
			}
			copied := found
			ancestor = &copied
		}
		if ancestor == nil {
			continue
		}
		for index := 0; index < capacity; index++ {
			result = append(result, garageSpot{
				Group:    container.Group,
				Parent:   container.UID,
				Property: ancestor.Item,
				Index:    index,
				Ambient:  ambient,
			})
		}
	}
	return result, nil
}

// garageOccupant mirrors _garageOccupant: a vehicle either sits in the spot's
// parent/space, or claims the spot through its property/park fields while being
// stored elsewhere (e.g. edition vehicles).
func (ed *editor) garageOccupant(spot garageSpot, cars []InvRecord, spots []garageSpot) (InvRecord, bool, error) {
	for _, car := range cars {
		parentUID, hasParent, err := ed.garageVehicleParentUID(car)
		if err != nil {
			return InvRecord{}, false, err
		}
		if car.Group == spot.Group && hasParent && parentUID == spot.Parent && car.Slot == spot.slot() {
			return car, true, nil
		}
		property, err := ed.garageValue(car, garageGVProperty)
		if err != nil {
			return InvRecord{}, false, err
		}
		if property != spot.Property {
			continue
		}
		park, err := ed.garageValue(car, garageGVPark)
		if err != nil {
			return InvRecord{}, false, err
		}
		if park != spot.slot() {
			continue
		}
		if hasParent && parentUID == spot.Parent {
			continue
		}
		if hasParent {
			hasSpotParent := false
			for _, other := range spots {
				if other.Group == car.Group && other.Parent == parentUID {
					hasSpotParent = true
					break
				}
			}
			if hasSpotParent {
				continue
			}
		}
		return car, true, nil
	}
	return InvRecord{}, false, nil
}

// garageSpotOf mirrors _garageSpotOf: the spot a vehicle physically occupies.
func (ed *editor) garageSpotOf(car InvRecord, spots []garageSpot) (garageSpot, bool, error) {
	parentUID, hasParent, err := ed.garageVehicleParentUID(car)
	if err != nil {
		return garageSpot{}, false, err
	}
	if !hasParent {
		return garageSpot{}, false, nil
	}
	slot := car.Slot
	for _, spot := range spots {
		if spot.Group == car.Group && spot.Parent == parentUID && spot.slot() == slot {
			return spot, true, nil
		}
	}
	return garageSpot{}, false, nil
}

// garageTarget mirrors _garageTarget: choose the explicitly requested spot or
// the first free eligible one (non-ambient spaces first unless experimental).
func (ed *editor) garageTarget(v map[string]any, group *int64, spots []garageSpot, cars []InvRecord) (garageSpot, error) {
	requested := toString(v["spot"])
	experimental := garageBoolField(v, "experimental")
	eligible := make([]garageSpot, 0, len(spots))
	for _, spot := range spots {
		if group != nil && spot.Group != *group {
			continue
		}
		if !experimental && spot.Ambient {
			continue
		}
		eligible = append(eligible, spot)
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		if eligible[i].Ambient == eligible[j].Ambient {
			return false
		}
		return !eligible[i].Ambient
	})
	found := false
	var target garageSpot
	for _, spot := range eligible {
		if requested == "" {
			_, occupied, err := ed.garageOccupant(spot, cars, spots)
			if err != nil {
				return garageSpot{}, err
			}
			if occupied {
				continue
			}
			target = spot
			found = true
			break
		}
		if spot.id() == requested {
			target = spot
			found = true
			break
		}
	}
	if !found {
		return garageSpot{}, newErr("bad_value", "没有可用车位，请先取得车库或移走车辆")
	}
	if _, occupied, err := ed.garageOccupant(target, cars, spots); err != nil {
		return garageSpot{}, err
	} else if occupied {
		return garageSpot{}, newErr("bad_value", "所选车位已被占用，请刷新后重选")
	}
	return target, nil
}

// garageCar mirrors _garageCar: look up a vehicle by group/uid and require the
// vehicle table.
func (ed *editor) garageCar(v map[string]any) (InvRecord, error) {
	group, err := garageIntField(v, "group", nil, nil)
	if err != nil {
		return InvRecord{}, err
	}
	uid, err := garageIntField(v, "uid", nil, nil)
	if err != nil {
		return InvRecord{}, err
	}
	car, err := ed.garageRecord(group, uid)
	if err != nil {
		return InvRecord{}, err
	}
	if car.Table != inventoryTables[garageVehicleTableIdx] {
		return InvRecord{}, newErr("bad_request")
	}
	return car, nil
}

// garageUnique mirrors _garageUnique.
func (ed *editor) garageUnique(car InvRecord, requireRecord, requireParked bool) error {
	if requireParked {
		spots, err := ed.garageSpots()
		if err != nil {
			return err
		}
		if _, ok, err := ed.garageSpotOf(car, spots); err != nil {
			return err
		} else if !ok {
			return newErr("bad_value", "请先把车辆移入车库车位")
		}
	}
	key, err := ed.garageValue(car, garagePayloadRefKey)
	if err != nil {
		return err
	}
	if requireRecord {
		record, err := ed.garageRecordOf(car)
		if err != nil {
			return err
		}
		if record == nil {
			return newErr("bad_value", "此车缺少配置记录，请先重建")
		}
		if !record.garageForm() {
			return newErr("bad_value", "此车不是标准车库配置，请先重建")
		}
	}
	if key != 0 {
		cars, err := ed.garageCars()
		if err != nil {
			return err
		}
		shared := 0
		for _, other := range cars {
			ref, err := ed.garageValue(other, garagePayloadRefKey)
			if err != nil {
				return err
			}
			if ref == key {
				shared++
			}
		}
		if shared > 1 {
			return newErr("bad_value", "多辆车共用配置记录，请先在游戏中分别保存")
		}
	}
	return nil
}

// garageTracking mirrors _garageTracking: the tracking block payload, or nil
// when the save has no tracking section.
func (ed *editor) garageTracking() (any, error) {
	if !ed.tree.Has(0x39f9d084) {
		return nil, nil
	}
	block, err := ed.tree.Block(0x39f9d084)
	if err != nil {
		return nil, err
	}
	return garageAt(block, "$0x24d043f2", "$0x39f9d084", "$0x45a134ec")
}

// garageTrackedSerials mirrors _garageTrackedSerials.
func (ed *editor) garageTrackedSerials() (map[uint32]bool, error) {
	serials := map[uint32]bool{}
	tracking, err := ed.garageTracking()
	if err != nil {
		return nil, err
	}
	var collect func(value any)
	collect = func(value any) {
		switch x := value.(type) {
		case map[string]any:
			if n, ok := garageJSONInt(x["$0xfc9de891"]); ok {
				serials[toUint32(n)] = true
			}
			for _, child := range x {
				collect(child)
			}
		case []any:
			for _, child := range x {
				collect(child)
			}
		}
	}
	collect(tracking)
	return serials, nil
}

// garageActive mirrors _garageActive: whether the save's tracking lists contain
// this vehicle's serial.
func (ed *editor) garageActive(car InvRecord) (bool, error) {
	serial, err := ed.garageValue(car, garageGVSerial)
	if err != nil {
		return false, err
	}
	if serial == 0 {
		return false, nil
	}
	tracking, err := ed.garageTracking()
	if err != nil {
		return false, err
	}
	var contains func(value any) bool
	contains = func(value any) bool {
		switch x := value.(type) {
		case map[string]any:
			if n, ok := garageJSONInt(x["$0xfc9de891"]); ok && toUint32(n) == serial {
				return true
			}
			for _, child := range x {
				if contains(child) {
					return true
				}
			}
		case []any:
			for _, child := range x {
				if contains(child) {
					return true
				}
			}
		}
		return false
	}
	return contains(tracking), nil
}

// garageFresh mirrors _garageFresh: allocate a serial above the used ones.
func garageFresh(source []uint32) uint32 {
	used := map[uint32]bool{}
	for _, value := range source {
		used[value] = true
	}
	var maxUsed uint32
	for value := range used {
		if value > 0 && value < 0x7ffffffe && value > maxUsed {
			maxUsed = value
		}
	}
	candidate := int64(maxUsed) + 1
	for candidate == 0 || candidate == 0xffffffff || used[uint32(candidate)] {
		candidate = (candidate + 1) & 0xffffffff
	}
	return uint32(candidate)
}

// garageBudget mirrors _garageBudget: vehicle count <= 40 and inventory headroom
// (5492 rows, or +300 over the request-start baseline, whichever is larger).
func (ed *editor) garageBudget() error {
	cars, err := ed.garageCars()
	if err != nil {
		return err
	}
	if len(cars) > 40 {
		return newErr("bad_value", "车辆总数不能超过 40 辆（含扣押和存放车辆）")
	}
	records, err := ed.garageRecords()
	if err != nil {
		return err
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	counts := make([]int64, len(groups))
	for _, record := range records {
		if record.Group >= 0 && int(record.Group) < len(counts) {
			counts[record.Group]++
		}
	}
	for group := 0; group < len(groups); group++ {
		count := counts[group]
		threshold := int64(5492)
		if count > threshold {
			before, err := ed.garageBaselineCount(int64(group))
			if err != nil {
				return err
			}
			if before+300 > threshold {
				threshold = before + 300
			}
		}
		if count > threshold {
			return newErr("bad_value", "库存空间不足，无法加入这些车辆配件")
		}
	}
	return nil
}

// garageBaselineCount counts one group's inventory rows in the slot's bytes at
// the start of the apply request (Dart creates a read-only GameInventory from
// slot.bytes inside _garageBudget).
func (ed *editor) garageBaselineCount(group int64) (int64, error) {
	if ed.slot == nil {
		return 0, nil
	}
	tree, err := NewTree(ed.slot.Bytes, true)
	if err != nil {
		return 0, err
	}
	inv := NewInventory(tree, ed.data)
	records, err := inv.records()
	if err != nil {
		return 0, err
	}
	var count int64
	for _, record := range records {
		if record.Group == group {
			count++
		}
	}
	return count, nil
}

// garageValidateInventory mirrors _garageValidateInventory: unique (group, uid)
// identities, equal column lengths, valid parent indexes and a complete
// row-order permutation.
func (ed *editor) garageValidateInventory() error {
	records, err := ed.garageRecords()
	if err != nil {
		return err
	}
	identities := make(map[garageRecordKey]bool, len(records))
	for _, record := range records {
		identities[garageRecordKey{Group: record.Group, UID: record.UID}] = true
	}
	if len(identities) != len(records) {
		return newErr("layout_changed", "库存中存在重复的车辆或物品身份")
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	for _, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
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
			guidCols, err := column(table, guidCol)
			if err != nil {
				return err
			}
			count := len(guidCols)
			for key, rawValue := range table {
				if _, isMap := rawValue.(map[string]any); !isMap {
					if _, isList := rawValue.([]any); !isList {
						continue
					}
				}
				col, err := column(table, key)
				if err != nil {
					return err
				}
				if len(col) != count {
					return newErr("layout_changed", "库存字段长度不一致")
				}
			}
			parentIndexes, err := column(table, parentCol)
			if err != nil {
				return err
			}
			for _, rawIndex := range parentIndexes {
				index, ok := garageJSONInt(rawIndex)
				if !ok || index < 0 || index >= int64(len(parents)) {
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
		for _, raw := range order {
			value, ok := garageJSONInt(raw)
			if !ok || !expected[value] || seen[value] {
				return newErr("layout_changed", "库存物品顺序损坏")
			}
			seen[value] = true
		}
	}
	return nil
}

// garageBuildChildren mirrors _garageBuildChildren: build the child inventory
// rows (parts, trunk storage, wear items) for a new vehicle. Duplicate slots
// keep the original insertion position and take the later row's value, matching
// Dart's LinkedHashMap.
func (ed *editor) garageBuildChildren(model, build map[string]any, parts []uint32) []map[string]any {
	order := make([]uint32, 0)
	bySlot := map[uint32]map[string]any{}
	add := func(item, slot uint32, equipped bool, quantity int64) {
		if garageTrackerItems[item] {
			return
		}
		if _, exists := bySlot[slot]; !exists {
			order = append(order, slot)
		}
		bySlot[slot] = map[string]any{
			"table": mainTable,
			"item":  int64(item),
			"slot":  int64(slot),
			"qty":   quantity,
			"flag":  equipped,
		}
	}
	if children, ok := build["children"].([]any); ok {
		for _, raw := range children {
			row, ok := raw.([]any)
			if !ok || len(row) < 2 {
				continue
			}
			item, _ := garageJSONInt(row[0])
			slot, _ := garageJSONInt(row[1])
			equipped := false
			if len(row) > 2 {
				if b, ok := row[2].(bool); ok {
					equipped = b
				}
			}
			quantity := int64(1)
			if len(row) > 3 {
				if q, ok := garageJSONInt(row[3]); ok {
					quantity = q
				}
			}
			add(toUint32(item), toUint32(slot), equipped, quantity)
		}
	}
	modelID, _ := garageModelID(model)
	modelName := garageModelName(model)
	items := ed.garageShopItems()
	partSet := map[uint32]bool{}
	for _, part := range parts {
		partSet[part] = true
	}
	for _, entry := range ed.garageSlotEntries(modelID) {
		choicesRaw, ok := entry.value["options"].([]any)
		if !ok {
			continue
		}
		var selected uint32
		found := false
		for _, raw := range choicesRaw {
			choice, ok := garageJSONInt(raw)
			if !ok {
				continue
			}
			if partSet[toUint32(choice)] {
				selected = toUint32(choice)
				found = true
			}
		}
		if !found {
			continue
		}
		if shop, ok := garageJSONInt(items[idKey(selected)]); ok {
			add(toUint32(shop), hashName("slotid_vmod_"+modelName+"_base_"+entry.key), false, 1)
		}
	}
	if trunk, ok := garageJSONInt(model["trunk"]); ok && (trunk == 2 || trunk == 4 || trunk == 6) {
		add(hashName("vehicle_trunk_storage_"+itoa64(trunk)), hashName("slotid_trunk"), false, 1)
	}
	switch toString(model["category"]) {
	case "Coupes", "Muscle Cars", "Pickups", "SUVs", "Sedans", "Sports", "Supercars", "Vans", "Off-Road Vehicles":
		wear := []struct {
			key  string
			item uint32
		}{
			{"bodywork", 0x7521f812},
			{"engine", 0xf976a238},
			{"interior", 0xd43ad209},
			{"wheels", 0x9b13bceb},
			{"tires", 0x7e417c7c},
		}
		for _, entry := range wear {
			add(entry.item, hashName("slotid_vmod_"+modelName+"_base_wear_"+entry.key), false, 1)
		}
	}
	children := make([]map[string]any, 0, len(order))
	for _, slot := range order {
		children = append(children, bySlot[slot])
	}
	return children
}

// garageModelStamp builds the "slotid_vmod_<name>_base_<suffix>" hash.
func garageVmodSlot(modelName, suffix string) uint32 {
	return hashName("slotid_vmod_" + modelName + "_base_" + suffix)
}

func garageSlotNameList(parts []uint32) string {
	names := make([]string, len(parts))
	for i, part := range parts {
		names[i] = hashHex(part)
	}
	return strings.Join(names, ",")
}
