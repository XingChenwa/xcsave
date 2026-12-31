package xcengine

import (
	"fmt"
	"strings"
)

func (ed *editor) updatesGarageCatalogue() map[string]any {
	catalogue, _ := ed.data.JSON["garageCatalogue"].(map[string]any)
	return catalogue
}

func updatesGarageLabel(ed *editor, properties map[string]any, id int64) string {
	spec, _ := properties[idKey(toUint32(id))].(map[string]any)
	if spec != nil {
		raw, has := spec["label"]
		if has && raw != nil {
			text := dartInterp(raw)
			if text != "" {
				return text
			}
		}
	}
	return ed.data.itemDisplayEnglish(toUint32(id))
}

type updatesGarageSpot struct {
	Group    int64
	Parent   int64
	Property uint32
	Index    int
	Ambient  bool
	Slot     uint32
}

func updatesParentUID(record InvRecord, groups []any) (int64, bool, error) {
	group, ok := groups[record.Group].(map[string]any)
	if !ok {
		return 0, false, errUpdatesStateError
	}
	parents, _, err := updatesColumnSlot(group, parentList, false)
	if err != nil {
		return 0, false, err
	}
	if record.Parent < 0 || record.Parent >= int64(len(parents)) {
		return 0, false, nil
	}
	value, ok := asInt(parents[record.Parent])
	if !ok {
		return 0, false, nil
	}
	return value, true, nil
}

type updatesGarageIndex struct {
	groups    []any
	records   []InvRecord
	byID      map[[2]int64]InvRecord
	cars      []InvRecord
	spots     []updatesGarageSpot
	spotByKey map[[2]int64]bool // (group, parent container uid) -> true
}

func (ed *editor) updatesGarageIndex() (*updatesGarageIndex, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	index := &updatesGarageIndex{
		groups:    groups,
		records:   records,
		byID:      map[[2]int64]InvRecord{},
		spotByKey: map[[2]int64]bool{},
	}
	for _, record := range records {
		index.byID[[2]int64{record.Group, record.UID}] = record
		if record.Table == inventoryTables[1] {
			index.cars = append(index.cars, record)
		}
	}
	capacities := map[uint32]int{
		hashName("garage_01"): 1,
		hashName("garage_02"): 2,
		hashName("garage_03"): 3,
	}
	garageSlot := hashName("slotid_garage")
	propertySlot := hashName("slotid_property")
	ambientSlot := hashName("slotid_garage_container_ambient")
	for _, container := range records {
		capacity, ok := capacities[container.Item]
		if !ok || container.Slot != garageSlot {
			continue
		}
		parentUID, hasParent, err := updatesParentUID(container, groups)
		if err != nil {
			return nil, err
		}
		var ancestor *InvRecord
		if hasParent {
			if record, ok := index.byID[[2]int64{container.Group, parentUID}]; ok {
				ancestor = &record
			}
		}
		ambient := ancestor != nil && ancestor.Slot == ambientSlot
		visited := map[int64]bool{container.UID: true}
		for ancestor != nil && ancestor.Slot != propertySlot {
			if visited[ancestor.UID] {
				return nil, newErr("layout_changed")
			}
			visited[ancestor.UID] = true
			nextUID, hasNext, err := updatesParentUID(*ancestor, groups)
			if err != nil {
				return nil, err
			}
			if !hasNext {
				ancestor = nil
				break
			}
			record, ok := index.byID[[2]int64{ancestor.Group, nextUID}]
			if !ok {
				ancestor = nil
				break
			}
			ancestor = &record
		}
		if ancestor == nil {
			continue
		}
		for i := 0; i < capacity; i++ {
			index.spots = append(index.spots, updatesGarageSpot{
				Group:    container.Group,
				Parent:   container.UID,
				Property: ancestor.Item,
				Index:    i,
				Ambient:  ambient,
				Slot:     hashName(fmt.Sprintf("slotid_vehicle_%d", i)),
			})
		}
		index.spotByKey[[2]int64{container.Group, container.UID}] = true
	}
	return index, nil
}

// updatesGarageValue ports _garageValue: the unsigned value of a vehicle-table
// column at the record's row index (0 when the column does not exist).
func (index *updatesGarageIndex) garageValue(record InvRecord, key string) (uint32, error) {
	if record.Group < 0 || int(record.Group) >= len(index.groups) {
		return 0, errUpdatesStateError
	}
	group, ok := index.groups[record.Group].(map[string]any)
	if !ok {
		return 0, errUpdatesTypeError
	}
	table, ok := group[record.Table].(map[string]any)
	if !ok {
		return 0, errUpdatesTypeError
	}
	if _, has := table[key]; !has {
		return 0, nil
	}
	values, _, err := updatesColumnSlot(table, key, false)
	if err != nil {
		return 0, err
	}
	if record.Index >= len(values) {
		return 0, newErr("layout_changed")
	}
	value, ok := updatesStrictInt(values[record.Index])
	if !ok {
		return 0, newErr("layout_changed")
	}
	return toUint32(value), nil
}

// updatesGarageOccupant ports _garageOccupant.
func (index *updatesGarageIndex) garageOccupant(spot updatesGarageSpot) (bool, error) {
	for _, car := range index.cars {
		parentUID, hasParent, err := updatesParentUID(car, index.groups)
		if err != nil {
			return false, err
		}
		if car.Group == spot.Group && hasParent && parentUID == spot.Parent && car.Slot == spot.Slot {
			return true, nil
		}
		property, err := index.garageValue(car, "$0xb4ca9f4d")
		if err != nil {
			return false, err
		}
		if property != spot.Property {
			continue
		}
		park, err := index.garageValue(car, "$0xc63eb2eb")
		if err != nil {
			return false, err
		}
		if park != spot.Slot {
			continue
		}
		if hasParent && parentUID == spot.Parent {
			continue
		}
		if hasParent && index.spotByKey[[2]int64{car.Group, parentUID}] {
			continue
		}
		return true, nil
	}
	return false, nil
}

// updatesViewGarages ports the garages branch of _updateRows: with a loaded
// garage catalogue it renders _garagePropertyRows; otherwise it lists the
// property_grants table.
func (ed *editor) updatesViewGarages() ([]map[string]any, error) {
	d := ed.data
	catalogue := ed.updatesGarageCatalogue()
	if len(catalogue) > 0 {
		return ed.updatesGaragePropertyRows(catalogue)
	}
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	owned := map[uint32]bool{}
	for _, record := range records {
		if record.Slot == hashName("slotid_property") {
			owned[record.Item] = true
		}
	}
	grants := d.Map("property_grants", "GARAGES")
	rows := []map[string]any{}
	for _, key := range ed.updatesOrderedMapKeys("game_data.json.gz", []string{"constants", "property_grants", "GARAGES"}, grants) {
		spec, ok := grants[key].([]any)
		if !ok || len(spec) == 0 {
			continue
		}
		id, err := updatesStringInt(key)
		if err != nil {
			return nil, newErr("internal_error", "FormatException: invalid property id")
		}
		subtitle := d.translated("未拥有", "Not owned")
		var actions []map[string]any
		if owned[toUint32(id)] {
			subtitle = d.translated("已拥有", "Owned")
		} else {
			actions = []map[string]any{
				d.action("garage_grant", d.translated("取得车库产权", "Grant garage"), map[string]any{"id": id}, nil, true),
			}
		}
		rows = append(rows, d.row(spec[0], subtitle, rowOptions{actions: actions}))
	}
	return rows, nil
}

func (ed *editor) updatesGaragePropertyRows(catalogue map[string]any) ([]map[string]any, error) {
	d := ed.data
	properties, _ := catalogue["properties"].(map[string]any)
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	owned := map[uint32]bool{}
	for _, record := range records {
		if record.Table == mainTable && record.Slot == hashName("slotid_property") {
			owned[record.Item] = true
		}
	}
	index, err := ed.updatesGarageIndex()
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, key := range ed.updatesOrderedMapKeys("garage_catalogue.json.gz", []string{"properties"}, properties) {
		spec, _ := properties[key].(map[string]any)
		if spec == nil {
			spec = map[string]any{}
		}
		rawID, hasID := spec["id"]
		id, ok := updatesStrictInt(rawID)
		if !hasID || !ok {
			return nil, errUpdatesTypeError
		}
		kind := dartInterp(spec["kind"])
		free := 0
		for _, spot := range index.spots {
			if spot.Property != toUint32(id) || spot.Ambient {
				continue
			}
			occupied, occErr := index.garageOccupant(spot)
			if occErr != nil {
				return nil, occErr
			}
			if !occupied {
				free++
			}
		}
		ownedFlag := owned[toUint32(id)]
		ownedZh, ownedEn := "未拥有", "Not owned"
		if ownedFlag {
			ownedZh, ownedEn = "已拥有", "Owned"
		}
		row := map[string]any{
			"title":    d.EditorLabel(updatesGarageLabel(ed, properties, id)),
			"subtitle": d.translated(ownedZh+" · "+kind+" · "+itoa(free)+" 个室内空车位", ownedEn+" · "+kind),
		}
		if ownedFlag {
			row["actions"] = []map[string]any{
				d.jump("vehicles", d.translated("查看这里的车辆", "View parked vehicles"), map[string]any{"property": id}),
			}
		} else {
			row["actions"] = []map[string]any{
				updatesGarageAction(
					"garage_property",
					d.translated("取得此车库 / 房产", "Grant property"),
					map[string]any{"id": id},
					[]map[string]any{
						d.editField("ledger", d.translated("在银行流水登记零金额房产记录", "Add a zero-cost property ledger entry"), false),
					},
					true,
				),
			}
		}
		row["category"] = kind
		row["id"] = "property:" + itoa(int(id))
		rows = append(rows, row)
	}
	return rows, nil
}

// updatesGarageAction ports _garageAction: experimental actions carry an
// `experimental` flag in the body too, and non-empty fields imply
// submitDefaults.
func updatesGarageAction(id string, label any, body map[string]any, fields []map[string]any, experimental bool) map[string]any {
	if body == nil {
		body = map[string]any{}
	}
	copied := make(map[string]any, len(body)+1)
	for k, v := range body {
		copied[k] = v
	}
	out := map[string]any{
		"action":         id,
		"label":          label,
		"body":           copied,
		"fields":         fields,
		"submitDefaults": len(fields) > 0,
	}
	if experimental {
		copied["experimental"] = true
		out["experimental"] = true
	}
	if out["submitDefaults"] == false {
		delete(out, "submitDefaults")
	}
	return out
}

// updatesFlowState ports _flowState (optionally limited to one block).
func (ed *editor) updatesFlowState(id int64, state int64, block *int64) error {
	blocks := []uint32{updatesFlowBlockA, updatesFlowBlockB}
	if block != nil {
		blocks = []uint32{toUint32(*block)}
	}
	for _, blockID := range blocks {
		root, err := ed.updatesPayload(blockID)
		if err != nil {
			return err
		}
		ids, _, err := updatesColumnSlot(root, updatesFlowIDsColumn, false)
		if err != nil {
			return err
		}
		states, storeStates, err := updatesColumnSlot(root, updatesFlowStatesColumn, false)
		if err != nil {
			return err
		}
		if len(ids) != len(states) {
			return newErr("layout_changed")
		}
		var hits []int
		for i, raw := range ids {
			ref, refErr := updatesRefID(raw)
			if refErr != nil {
				return refErr
			}
			if int64(ref) == id {
				hits = append(hits, i)
			}
		}
		if len(hits) > 1 {
			return newErr("layout_changed")
		}
		if len(hits) == 1 {
			next := append([]any{}, states...)
			next[hits[0]] = state
			storeStates(next)
			return nil
		}
	}
	return newErr("selection_changed")
}

// updatesGrantGarage ports _grantGarage.
func (ed *editor) updatesGrantGarage(id int64) error {
	d := ed.data
	specRaw, has := d.Map("property_grants", "GARAGES")[idKey(toUint32(id))]
	if !has {
		return newErr("bad_request")
	}
	spec, ok := specRaw.([]any)
	if !ok || len(spec) < 4 {
		return newErr("bad_request")
	}
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	propertySlot := hashName("slotid_property")
	for _, record := range records {
		if record.Item == toUint32(id) && record.Slot == propertySlot {
			return nil
		}
	}
	storageItem := hashName("property_storage")
	var stores []InvRecord
	for _, record := range records {
		if record.Item == storageItem && record.Table == mainTable {
			stores = append(stores, record)
		}
	}
	var withProperties []InvRecord
	for _, store := range stores {
		children, err := ed.inv.children(store.Group, store.UID)
		if err != nil {
			return err
		}
		for _, child := range children {
			if child.Slot == propertySlot {
				withProperties = append(withProperties, store)
				break
			}
		}
	}
	candidates := stores
	if len(withProperties) > 0 {
		candidates = withProperties
	}
	if len(candidates) != 1 {
		return newErr("layout_changed")
	}
	store := candidates[0]
	block, ok := asInt(spec[1])
	if !ok {
		return errUpdatesStateError
	}
	state, ok := asInt(spec[2])
	if !ok {
		return errUpdatesStateError
	}
	if err := ed.updatesFlowState(id, state, &block); err != nil {
		return err
	}
	containers, ok := spec[3].([]any)
	if !ok {
		return errUpdatesStateError
	}
	children := make([]any, 0, len(containers))
	for _, rawContainer := range containers {
		container, ok := rawContainer.([]any)
		if !ok || len(container) < 3 {
			return errUpdatesStateError
		}
		item, ok1 := asInt(container[0])
		slot, ok2 := asInt(container[1])
		garageItem, ok3 := asInt(container[2])
		if !ok1 || !ok2 || !ok3 {
			return errUpdatesStateError
		}
		children = append(children, map[string]any{
			"table": mainTable,
			"item":  item,
			"slot":  slot,
			"qty":   int64(1),
			"flag":  false,
			"children": []any{
				map[string]any{
					"table": mainTable,
					"item":  garageItem,
					"slot":  int64(hashName("slotid_garage")),
					"qty":   int64(1),
					"flag":  false,
				},
			},
		})
	}
	node := map[string]any{
		"table":    mainTable,
		"item":     id,
		"slot":     int64(propertySlot),
		"qty":      int64(1),
		"flag":     false,
		"children": children,
	}
	if err := ed.inv.insert(store.Group, store.UID, []map[string]any{node}); err != nil {
		return err
	}
	stats, err := ed.statistics()
	if err != nil {
		return err
	}
	for _, row := range stats {
		if strings.ToLower(toString(row["stat"])) != "propertiesowned" {
			continue
		}
		if strings.ToLower(toString(row["scope"])) != "story000" {
			continue
		}
		item := toString(row["item"])
		if item != "" {
			continue
		}
		value, ok := updatesStrictInt(row["value"])
		if !ok {
			continue
		}
		index, _ := asInt(row["index"])
		if err := ed.setStat(toString(row["table"]), int(index), value+1); err != nil {
			return err
		}
		break
	}
	return nil
}
