package xcengine

import "sort"

const (
	invBlock  uint32 = 0xd3f59a5e
	mainTable        = "$0xfc8f2620"

	guidCol     = "$0xb4bfeab1"
	parentCol   = "$0xc5730137"
	itemCol     = "$0xbe8e255c"
	slotCol     = "$0x12ae4287"
	quantityCol = "$0xe3fead7a"
	flagCol     = "$0x63b44f39"
	parentList  = "$0xd558e4da"
	rowOrder    = "$0xabb1e011"
	ownerCol    = "$0x3e226822"

	awardListCol = "$0x767f4a33"
	awardIDCol   = "$0x1234eb01"
	awardFlagCol = "$0x1085b437"
)

var (
	invRoot         = []any{"$0x7a47cb05", "$0xd3f59a5e", "$0x789bdd41"}
	inventoryTables = []string{mainTable, "$0x6ebbccb1", "$0xc500ddf4", "$0x9098d12e", "$0x1085013f"}
)

// InvRecord is one inventory row (see game_inventory.dart InventoryRecord).
type InvRecord struct {
	Group  int64
	Table  string
	Index  int
	UID    int64
	Parent int64
	Item   uint32
	Slot   uint32
	Amount int64
}

type MoneyBox struct {
	Item     uint32
	UID      int64
	MoneyUID *int64
	Amount   int64
	Capacity *int64
}

type MoneyAccount struct {
	Group int64
	Owner int64
	Kind  string
	Root  int64
	Boxes []MoneyBox
}

func (a MoneyAccount) Total() int64 {
	var total int64
	for _, b := range a.Boxes {
		total += b.Amount
	}
	return total
}

func (a MoneyAccount) Capacity() int64 {
	var total int64
	for _, b := range a.Boxes {
		if b.MoneyUID != nil || a.Kind == "wallet" {
			if b.Capacity != nil {
				total += *b.Capacity
			} else {
				total += b.Amount
			}
		}
	}
	return total
}

func (a MoneyAccount) Character() int64 {
	return int64(uint32(a.Owner)) - 0xc0000001
}

type Inventory struct {
	tree *Tree
	data *Data
}

func NewInventory(tree *Tree, data *Data) *Inventory {
	return &Inventory{tree: tree, data: data}
}

func (inv *Inventory) groups() ([]any, error) {
	block, err := inv.tree.Block(invBlock)
	if err != nil {
		return nil, err
	}
	value, err := at(block, invRoot...)
	if err != nil {
		return nil, err
	}
	list, ok := value.([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return list, nil
}

func intColumn(container any, key string) ([]int64, error) {
	col, err := column(container, key)
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(col))
	for i, v := range col {
		n, ok := asInt(v)
		if !ok {
			return nil, newErr("layout_changed")
		}
		out[i] = n
	}
	return out, nil
}

// records reads every inventory row across all groups and the five tables.
func (inv *Inventory) records() ([]InvRecord, error) {
	groups, err := inv.groups()
	if err != nil {
		return nil, err
	}
	var result []InvRecord
	for g := 0; g < len(groups); g++ {
		group, ok := groups[g].(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		for _, table := range inventoryTables {
			rawTable, has := group[table]
			if !has {
				continue
			}
			t, ok := rawTable.(map[string]any)
			if !ok {
				continue
			}
			if _, hasGUID := t[guidCol]; !hasGUID {
				continue
			}
			keys := []string{guidCol, parentCol, itemCol, slotCol, quantityCol}
			cols := make([][]int64, len(keys))
			for i, key := range keys {
				cols[i], err = intColumn(t, key)
				if err != nil {
					return nil, err
				}
				if len(cols[i]) != len(cols[0]) {
					return nil, newErr("layout_changed", "Inventory columns differ")
				}
			}
			for i := range cols[0] {
				result = append(result, InvRecord{
					Group:  int64(g),
					Table:  table,
					Index:  i,
					UID:    cols[0][i],
					Parent: cols[1][i],
					Item:   toUint32(cols[2][i]),
					Slot:   toUint32(cols[3][i]),
					Amount: cols[4][i],
				})
			}
		}
	}
	return result, nil
}

func (inv *Inventory) record(group, uid int64) (InvRecord, error) {
	records, err := inv.records()
	if err != nil {
		return InvRecord{}, err
	}
	var matches []InvRecord
	for _, r := range records {
		if r.Group == group && r.UID == uid {
			matches = append(matches, r)
		}
	}
	if len(matches) != 1 {
		return InvRecord{}, newErr("selection_changed")
	}
	return matches[0], nil
}

func (inv *Inventory) children(group, uid int64) ([]InvRecord, error) {
	groups, err := inv.groups()
	if err != nil {
		return nil, err
	}
	if int(group) < 0 || int(group) >= len(groups) {
		return nil, newErr("layout_changed")
	}
	parents, err := intColumn(groups[group], parentList)
	if err != nil {
		return nil, err
	}
	records, err := inv.records()
	if err != nil {
		return nil, err
	}
	var out []InvRecord
	for _, r := range records {
		if r.Group == group && r.Parent >= 0 && int(r.Parent) < len(parents) &&
			parents[r.Parent] == uid && r.UID != uid {
			out = append(out, r)
		}
	}
	return out, nil
}

func (inv *Inventory) setAmount(row InvRecord, value int64) error {
	groups, err := inv.groups()
	if err != nil {
		return err
	}
	group := groups[row.Group].(map[string]any)
	col, err := column(group[row.Table], quantityCol)
	if err != nil {
		return err
	}
	if row.Index < 0 || row.Index >= len(col) {
		return newErr("layout_changed")
	}
	col[row.Index] = value
	return nil
}

func (inv *Inventory) characterRoot(group int64) (int64, bool, error) {
	records, err := inv.records()
	if err != nil {
		return 0, false, err
	}
	character := hashName("character")
	for _, r := range records {
		if r.Group == group && r.Table == inventoryTables[4] && r.Item == character {
			return r.UID, true, nil
		}
	}
	return 0, false, nil
}

type place struct {
	Group int64
	Root  int64
	Label string
}

func characterName(owner int64) (string, bool) {
	switch int64(uint32(owner)) - 0xc0000001 {
	case 1:
		return "Lucia", true
	case 2:
		return "Jason", true
	}
	return "", false
}

func (inv *Inventory) places(kind string) ([]place, error) {
	records, err := inv.records()
	if err != nil {
		return nil, err
	}
	if kind == "storage" {
		idSet := map[uint32]bool{}
		for _, raw := range inv.data.List("item_data", "STORAGE_CONTAINERS") {
			if id, ok := asInt(raw); ok {
				idSet[toUint32(id)] = true
			}
		}
		var out []place
		for _, row := range records {
			if row.Table == mainTable && idSet[row.Item] {
				out = append(out, place{Group: row.Group, Root: row.UID, Label: "Safehouse " + itoa(int(row.Group))})
			}
		}
		return out, nil
	}
	groups, err := inv.groups()
	if err != nil {
		return nil, err
	}
	var out []place
	for g := 0; g < len(groups); g++ {
		root, found, err := inv.characterRoot(int64(g))
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		group, _ := groups[g].(map[string]any)
		owner, ok := asInt(group[ownerCol])
		if !ok {
			continue
		}
		name, ok := characterName(owner)
		if !ok {
			continue
		}
		out = append(out, place{Group: int64(g), Root: root, Label: name})
	}
	return out, nil
}

func (inv *Inventory) maximum(row InvRecord) int64 {
	limitsRaw := inv.data.Map("item_data", "LIMITS")[idKey(row.Item)]
	limits, _ := limitsRaw.([]any)
	var pair []any
	for _, raw := range limits {
		p, ok := raw.([]any)
		if ok && len(p) >= 2 {
			if slot, _ := asInt(p[0]); toUint32(slot) == row.Slot {
				pair = p
				break
			}
		}
	}
	if pair == nil {
		for _, raw := range limits {
			p, ok := raw.([]any)
			if ok && len(p) >= 2 {
				if slot, _ := asInt(p[0]); toUint32(slot) == 0xd7e2d44a {
					pair = p
					break
				}
			}
		}
	}
	cap := int64(99)
	if pair != nil {
		limit, _ := asInt(pair[1])
		if limit < 0 {
			cap = 999
		} else {
			cap = maxInt64Of(limit, 1)
		}
	}
	return maxInt64Of(cap, row.Amount)
}

// ---------- accounts / money ----------

func (inv *Inventory) accounts() ([]MoneyAccount, error) {
	all, err := inv.records()
	if err != nil {
		return nil, err
	}
	groups, err := inv.groups()
	if err != nil {
		return nil, err
	}
	slots := inv.data.Map("money_data", "CASH_SLOTS")
	boxesSpec := inv.data.Map("money_data", "BOXES")
	checkingHash := hashName("bank_checking")
	savingsHash := hashName("bank_savings")
	cashHash := hashName("currency_cash")
	boxSlotHash := hashName("slotid_currency_cash_container")
	var out []MoneyAccount
	for g := 0; g < len(groups); g++ {
		group, _ := groups[g].(map[string]any)
		owner, _ := asInt(group[ownerCol])
		for _, root := range all {
			if root.Group != int64(g) || root.Table != mainTable {
				continue
			}
			var kind string
			switch root.Item {
			case 0xed7f9a66:
				kind = "wallet"
			case checkingHash:
				kind = "checking"
			case savingsHash:
				kind = "savings"
			default:
				continue
			}
			var boxRows []InvRecord
			if kind == "wallet" {
				boxRows = []InvRecord{root}
			} else {
				children, err := inv.children(int64(g), root.UID)
				if err != nil {
					return nil, err
				}
				for _, r := range children {
					if r.Table == mainTable && r.Slot == boxSlotHash {
						boxRows = append(boxRows, r)
					}
				}
			}
			var boxes []MoneyBox
			for _, box := range boxRows {
				children, err := inv.children(int64(g), box.UID)
				if err != nil {
					return nil, err
				}
				var cashRows []InvRecord
				for _, r := range children {
					if r.Table == mainTable && r.Item == cashHash {
						cashRows = append(cashRows, r)
					}
				}
				if len(cashRows) == 0 {
					var capPtr *int64
					if raw, ok := boxesSpec[idKey(box.Item)].([]any); ok && len(raw) == 1 {
						if inner, ok := raw[0].([]any); ok && len(inner) >= 2 {
							if cap, ok := asInt(inner[1]); ok && cap > 0 {
								capPtr = &cap
							}
						}
					}
					boxes = append(boxes, MoneyBox{Item: box.Item, UID: box.UID, Capacity: capPtr})
				} else {
					for _, row := range cashRows {
						var capPtr *int64
						if raw, ok := slots[idKey(row.Slot)]; ok {
							if cap, ok := asInt(raw); ok && cap > 0 {
								capPtr = &cap
							}
						}
						uid := row.UID
						boxes = append(boxes, MoneyBox{Item: box.Item, UID: box.UID, MoneyUID: &uid, Amount: row.Amount, Capacity: capPtr})
					}
				}
			}
			out = append(out, MoneyAccount{Group: int64(g), Owner: owner, Kind: kind, Root: root.UID, Boxes: boxes})
		}
	}
	return out, nil
}

func (inv *Inventory) moneyLimits(a MoneyAccount, boxes, big, extended bool) (int64, int64, error) {
	all, err := inv.accounts()
	if err != nil {
		return 0, 0, err
	}
	var checking int64
	for _, other := range all {
		if other.Kind == "checking" {
			checking = other.Total()
			break
		}
	}
	maximum := a.Capacity()
	if extended {
		maximum = 0x7fffffff
	}
	if boxes && a.Kind != "wallet" && !extended {
		for _, raw := range inv.data.List("money", "CAPACITY_BOXES") {
			row, ok := raw.([]any)
			if !ok || len(row) < 3 {
				continue
			}
			item, _ := asInt(row[0])
			cap, _ := asInt(row[2])
			exists := false
			for _, b := range a.Boxes {
				if b.Item == toUint32(item) && b.MoneyUID != nil {
					exists = true
					break
				}
			}
			if !exists {
				maximum += cap
			}
		}
	}
	if a.Kind == "checking" {
		var wallet int64
		for _, other := range all {
			if other.Kind == "wallet" {
				wallet = maxInt64Of(wallet, other.Total())
			}
		}
		limit := maximum
		if big {
			limit = 0x7fffffff
		}
		maximum = minInt64Of(limit, 0x7fffffff-wallet)
	} else if a.Kind == "wallet" {
		maximum = minInt64Of(maximum, 0x7fffffff-checking)
	}
	var min int64
	for _, b := range a.Boxes {
		if b.MoneyUID != nil && b.Amount > 0 {
			min++
		}
	}
	return minInt64Of(min, maximum), maximum, nil
}

func (inv *Inventory) cashNode(slot uint32, amount int64) map[string]any {
	return map[string]any{
		"table": mainTable,
		"item":  int64(hashName("currency_cash")),
		"slot":  int64(slot),
		"qty":   amount,
		"flag":  false,
	}
}

func (inv *Inventory) money(group int64, kind string, target int64, boxes, big, extended bool) error {
	all, err := inv.accounts()
	if err != nil {
		return err
	}
	var matches []MoneyAccount
	for _, a := range all {
		if a.Group == group && a.Kind == kind {
			matches = append(matches, a)
		}
	}
	if len(matches) != 1 || target < 0 || target > 0x7fffffff {
		return newErr("bad_value")
	}
	a := matches[0]
	old := a.Total()
	limitsMin, limitsMax, err := inv.moneyLimits(a, boxes, big, extended)
	if err != nil {
		return err
	}
	if target > limitsMax || (target != 0 && target < limitsMin) {
		return newErr("bad_value")
	}
	if old == target {
		return nil
	}
	left := target
	var filled []MoneyBox
	for _, b := range a.Boxes {
		if b.MoneyUID != nil {
			filled = append(filled, b)
		}
	}
	var reserve int64
	for _, b := range filled {
		if b.Amount > 0 {
			reserve++
		}
	}
	for _, b := range filled {
		var minimum int64
		if kind == "checking" && target == 0 {
			minimum = 0
		} else if b.Amount > 0 {
			minimum = 1
		}
		if b.Amount > 0 {
			reserve--
		}
		var capAmount int64
		if b.Capacity != nil {
			capAmount = *b.Capacity
		} else {
			capAmount = b.Amount
		}
		if extended && !big && b.Capacity != nil {
			capAmount = 0x7fffffff
		}
		amount := maxInt64Of(minimum, minInt64Of(capAmount, left-reserve))
		if target == 0 && kind == "checking" {
			amount = 0
		}
		row, err := inv.record(group, *b.MoneyUID)
		if err != nil {
			return err
		}
		if err := inv.setAmount(row, amount); err != nil {
			return err
		}
		left -= amount
	}
	if left > 0 && kind == "wallet" && len(filled) == 0 && len(a.Boxes) > 0 {
		if !extended && left > 20000 {
			return newErr("bad_value")
		}
		if err := inv.insert(group, a.Boxes[0].UID, []map[string]any{inv.cashNode(0xf8248dc6, left)}); err != nil {
			return err
		}
		left = 0
	}
	if left > 0 && (boxes || big) {
		for _, raw := range inv.data.List("money", "CAPACITY_BOXES") {
			if left <= 0 {
				break
			}
			row, ok := raw.([]any)
			if !ok || len(row) < 3 {
				continue
			}
			itemRaw, _ := asInt(row[0])
			slotRaw, _ := asInt(row[1])
			cap, _ := asInt(row[2])
			item := toUint32(itemRaw)
			alreadyFilled := false
			for _, b := range a.Boxes {
				if b.Item == item && b.MoneyUID != nil {
					alreadyFilled = true
					break
				}
			}
			if alreadyFilled {
				continue
			}
			amount := minInt64Of(left, cap)
			var emptyBox *int64
			for _, b := range a.Boxes {
				if b.Item == item {
					uid := b.UID
					emptyBox = &uid
					break
				}
			}
			containerSlot := hashName("slotid_currency_cash_container")
			if emptyBox != nil {
				if err := inv.insert(group, *emptyBox, []map[string]any{inv.cashNode(toUint32(slotRaw), amount)}); err != nil {
					return err
				}
			} else {
				if err := inv.insert(group, a.Root, []map[string]any{{
					"table": mainTable,
					"item":  int64(item),
					"slot":  int64(containerSlot),
					"qty":   int64(1),
					"children": []any{
						inv.cashNode(toUint32(slotRaw), amount),
					},
				}}); err != nil {
					return err
				}
			}
			left -= amount
		}
	}
	if left > 0 && big && kind == "checking" {
		var nodes []map[string]any
		for left > 0 {
			amount := minInt64Of(left, 1500000)
			nodes = append(nodes, inv.cashNode(0x33aff5cf, amount))
			left -= amount
		}
		children, err := inv.children(group, a.Root)
		if err != nil {
			return err
		}
		var box *int64
		for _, r := range children {
			if r.Item == 0xdb44180c {
				uid := r.UID
				box = &uid
				break
			}
		}
		if box == nil {
			if err := inv.insert(group, a.Root, []map[string]any{{
				"table": mainTable,
				"item":  int64(0xdb44180c),
				"slot":  int64(hashName("slotid_currency_cash_container")),
				"qty":   int64(1),
				"children": func() []any {
					out := make([]any, len(nodes))
					for i, n := range nodes {
						out[i] = n
					}
					return out
				}(),
			}}); err != nil {
				return err
			}
		} else {
			if err := inv.insert(group, *box, nodes); err != nil {
				return err
			}
		}
	}
	if left != 0 {
		return newErr("bad_value", "Amount exceeds supported account capacity")
	}
	after, err := inv.accounts()
	if err != nil {
		return err
	}
	verified := false
	for _, other := range after {
		if other.Group == group && other.Kind == kind {
			verified = other.Total() == target
			break
		}
	}
	if !verified {
		return newErr("bad_value", "Amount exceeds supported account capacity")
	}
	return inv.moneyMirrors(a, old, target)
}

func signedLike(values []any, value int64) (int64, error) {
	signed, unsigned := false, false
	for _, v := range values {
		if n, ok := asInt(v); ok {
			if n < 0 {
				signed = true
			}
			if n > 0x7fffffff {
				unsigned = true
			}
		}
	}
	if signed && unsigned {
		return 0, newErr("layout_changed", "Mixed signed/unsigned column")
	}
	if signed && value > 0x7fffffff && value <= 0xffffffff {
		return value - 0x100000000, nil
	}
	return value, nil
}

func nextInventoryIdentifier(used map[int64]bool) (int64, error) {
	var maxUsed int64
	for value := range used {
		if value > maxUsed && value < 0x7fffffffffffffff {
			maxUsed = value
		}
	}
	candidate := maxUsed + 1
	if candidate > 0 && candidate < 0x7fffffffffffffff && !used[candidate] {
		return candidate, nil
	}
	for value := int64(1); value < 0x7fffffff; value++ {
		if !used[value] {
			return value, nil
		}
	}
	return 0, newErr("layout_changed", "Inventory identifiers exhausted")
}

type tableEntry struct {
	table string
	index int
}

func (inv *Inventory) walk(group map[string]any) ([]tableEntry, error) {
	order, err := column(group, rowOrder)
	if err != nil {
		return nil, err
	}
	var out []tableEntry
	for _, codeRaw := range order {
		code, ok := asInt(codeRaw)
		if !ok {
			continue
		}
		low := code & 15
		if low >= 1 && low <= 5 {
			out = append(out, tableEntry{table: inventoryTables[low-1], index: int(code >> 4)})
		}
	}
	return out, nil
}

func (inv *Inventory) uidAt(group map[string]any, entry tableEntry) (int64, error) {
	col, err := intColumn(group[entry.table], guidCol)
	if err != nil {
		return 0, err
	}
	if entry.index < 0 || entry.index >= len(col) {
		return 0, newErr("layout_changed")
	}
	return col[entry.index], nil
}

func (inv *Inventory) parentOf(group map[string]any, entry tableEntry) (int64, bool, error) {
	col, err := intColumn(group[entry.table], parentCol)
	if err != nil {
		return 0, false, err
	}
	if entry.index < 0 || entry.index >= len(col) {
		return 0, false, newErr("layout_changed")
	}
	parents, err := column(group, parentList)
	if err != nil {
		return 0, false, err
	}
	p := col[entry.index]
	if p < 0 || int(p) >= len(parents) {
		return 0, false, nil
	}
	uid, ok := asInt(parents[p])
	if !ok {
		return 0, false, newErr("layout_changed")
	}
	return uid, true, nil
}

func (inv *Inventory) subtreeEnd(group map[string]any, seq []tableEntry, parent int64) (int, error) {
	start := -1
	for i, entry := range seq {
		uid, err := inv.uidAt(group, entry)
		if err != nil {
			return 0, err
		}
		if uid == parent {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, newErr("layout_changed", "Inventory parent missing")
	}
	inside := map[int64]bool{parent: true}
	end := start + 1
	for end < len(seq) {
		uid, err := inv.uidAt(group, seq[end])
		if err != nil {
			return 0, err
		}
		parentUID, has, err := inv.parentOf(group, seq[end])
		if err != nil {
			return 0, err
		}
		if !has || !inside[parentUID] {
			break
		}
		inside[uid] = true
		end++
	}
	return end, nil
}

func (inv *Inventory) relayout(group map[string]any, seq []tableEntry) error {
	mapping := map[string]map[int]int{}
	for _, table := range inventoryTables {
		raw, has := group[table]
		if !has {
			continue
		}
		tableMap, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		var order []int
		for _, entry := range seq {
			if entry.table == table {
				order = append(order, entry.index)
			}
		}
		guidCols, err := column(tableMap, guidCol)
		if err != nil {
			return err
		}
		count := len(guidCols)
		seen := map[int]bool{}
		valid := len(order) == count
		for _, index := range order {
			if index < 0 || index >= count || seen[index] {
				valid = false
				break
			}
			seen[index] = true
		}
		if !valid {
			return newErr("layout_changed", "Inventory walk does not cover every row")
		}
		for key, value := range tableMap {
			if _, isMap := value.(map[string]any); !isMap {
				if _, isList := value.([]any); !isList {
					continue
				}
			}
			col, err := column(tableMap, key)
			if err != nil {
				return err
			}
			if len(col) != count {
				return newErr("layout_changed", "Unequal inventory column")
			}
			reordered := make([]any, len(order))
			for i, index := range order {
				reordered[i] = col[index]
			}
			copy(col, reordered)
		}
		m := map[int]int{}
		for i, index := range order {
			m[index] = i
		}
		mapping[table] = m
	}
	tableIndex := map[string]int{}
	for i, name := range inventoryTables {
		tableIndex[name] = i
	}
	newOrder := make([]any, 0, len(seq))
	for _, entry := range seq {
		newOrder = append(newOrder, int64((mapping[entry.table][entry.index]<<4)|(tableIndex[entry.table]+1)))
	}
	if wrapper, ok := group[rowOrder].(map[string]any); ok {
		wrapper["$data"] = newOrder
	} else {
		group[rowOrder] = newOrder
	}
	return nil
}

func (inv *Inventory) insert(groupIndex int64, parent int64, nodes []map[string]any) error {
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
	atIndex, err := inv.subtreeEnd(group, seq, parent)
	if err != nil {
		return err
	}
	records, err := inv.records()
	if err != nil {
		return err
	}
	used := map[int64]bool{}
	for _, r := range records {
		used[r.UID] = true
	}
	for _, g := range groups {
		gm, ok := g.(map[string]any)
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
	var added []int64
	var newEntries []tableEntry
	for _, node := range nodes {
		if err := inv.insertNode(group, node, parent, used, &added, &newEntries); err != nil {
			return err
		}
	}
	newSeq := make([]tableEntry, 0, len(seq)+len(newEntries))
	newSeq = append(newSeq, seq[:atIndex]...)
	newSeq = append(newSeq, newEntries...)
	newSeq = append(newSeq, seq[atIndex:]...)
	return inv.relayout(group, newSeq)
}

// insertNode implements the Dart `place` closure: append one inventory row to
// every column of its table, then recurse into children.
func (inv *Inventory) insertNode(group map[string]any, node map[string]any, parentUID int64, used map[int64]bool, added *[]int64, newEntries *[]tableEntry) error {
	tableName, _ := node["table"].(string)
	tableRaw, ok := group[tableName]
	if !ok {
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
	parentIndex := -1
	for i, p := range parents {
		if n, ok := asInt(p); ok && n == parentUID {
			parentIndex = i
			break
		}
	}
	if parentIndex < 0 {
		parents = append(parents, parentUID)
		if wrapper, ok := group[parentList].(map[string]any); ok {
			wrapper["$data"] = parents
		} else {
			group[parentList] = parents
		}
		parentIndex = len(parents) - 1
	}
	item, _ := asInt(node["item"])
	slot, _ := asInt(node["slot"])
	qty := int64(1)
	if q, ok := asInt(node["qty"]); ok {
		qty = q
	}
	flag := false
	if f, ok := node["flag"].(bool); ok {
		flag = f
	}
	values := map[string]any{
		guidCol:     guid,
		parentCol:   int64(parentIndex),
		itemCol:     item,
		slotCol:     slot,
		quantityCol: qty,
		flagCol:     flag,
	}
	if extra, ok := node["extra"].(map[string]any); ok {
		for k, v := range extra {
			values[k] = v
		}
	}
	var colKeys []string
	for key, value := range tableMap {
		if _, isMap := value.(map[string]any); isMap {
			colKeys = append(colKeys, key)
		} else if _, isList := value.([]any); isList {
			colKeys = append(colKeys, key)
		}
	}
	sort.Strings(colKeys)
	for _, key := range colKeys {
		if _, has := values[key]; !has {
			return newErr("layout_changed", "Unknown inventory column; nothing inserted")
		}
	}
	guidCols, err := column(tableMap, guidCol)
	if err != nil {
		return err
	}
	count := len(guidCols)
	for _, key := range colKeys {
		col, err := column(tableMap, key)
		if err != nil {
			return err
		}
		if len(col) != count {
			return newErr("layout_changed")
		}
		toAppend := values[key]
		if n, ok := asInt(values[key]); ok && key != guidCol && key != parentCol && key != quantityCol {
			signed, err := signedLike(col, n)
			if err != nil {
				return err
			}
			toAppend = signed
		}
		if wrapper, ok := tableMap[key].(map[string]any); ok {
			wrapper["$data"] = append(col, toAppend)
		} else {
			tableMap[key] = append(col, toAppend)
		}
	}
	*newEntries = append(*newEntries, tableEntry{table: tableName, index: count})
	*added = append(*added, guid)
	if children, ok := node["children"].([]any); ok {
		for _, child := range children {
			cm, ok := child.(map[string]any)
			if !ok {
				return newErr("layout_changed")
			}
			if err := inv.insertNode(group, cm, guid, used, added, newEntries); err != nil {
				return err
			}
		}
	}
	return nil
}

func (inv *Inventory) moneyMirrors(account MoneyAccount, old, value int64) error {
	if inv.tree.Has(0x0635cbd9) {
		block, err := inv.tree.Block(0x0635cbd9)
		if err != nil {
			return err
		}
		payload, err := at(block, "$0x7a47cb05", saveKey(0x0635cbd9))
		if err == nil {
			if table, ok := func() (any, error) { return at(payload, "$0x97232209") }(); ok == nil {
				_ = table
			}
			tableValue, terr := at(payload, "$0x97232209")
			if terr == nil {
				if table, ok := tableValue.(map[string]any); ok {
					ids, err := column(table, "$0x92f37a48")
					if err != nil {
						return err
					}
					chars, err := column(table, "$0x46be9d78")
					if err != nil {
						return err
					}
					values, err := column(table, "$0x450ce2f0")
					if err != nil {
						return err
					}
					if len(ids) != len(chars) || len(ids) != len(values) {
						return newErr("layout_changed")
					}
					stat := int64(265)
					if account.Kind == "checking" {
						stat = 262
					} else if account.Kind == "savings" {
						stat = 275
					}
					for i := range ids {
						id, _ := asInt(ids[i])
						char, _ := asInt(chars[i])
						val, _ := asInt(values[i])
						if id != stat || val != old || (account.Kind == "wallet" && char != account.Character()) {
							continue
						}
						values[i] = value
						if stat == 262 || stat == 265 {
							for j := range ids {
								idJ, _ := asInt(ids[j])
								charJ, _ := asInt(chars[j])
								if idJ == 274 && charJ == char {
									cur, _ := asInt(values[j])
									next := cur + value - old
									if next > 0x7fffffff || next < -0x80000000 {
										return newErr("bad_value", "Cash + checking exceeds 32-bit statistics")
									}
									values[j] = next
								}
							}
						}
					}
				}
			}
		}
	}
	if account.Kind != "wallet" && inv.tree.Has(0x6296c122) {
		block, err := inv.tree.Block(0x6296c122)
		if err != nil {
			return err
		}
		parent, err := at(block, "$0x24d043f2", "$0x6296c122", "$0x45a134ec")
		if err != nil {
			return err
		}
		parentMap, ok := parent.(map[string]any)
		if !ok {
			return nil
		}
		ledgerKey := "$0xf4a14422"
		if account.Kind == "checking" {
			ledgerKey = "$0x1e1e8a08"
		}
		ledger, ok := parentMap[ledgerKey].([]any)
		if !ok || len(ledger) == 0 {
			return nil
		}
		var last map[string]any
		var lastTS int64
		for i, raw := range ledger {
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			ts, _ := asInt(entry["$0x9d8e7980"])
			if i == 0 || ts > lastTS {
				last = entry
				lastTS = ts
			}
		}
		if last == nil {
			return nil
		}
		lastBefore, _ := asInt(last["$0x818f6f6d"])
		if lastBefore == old {
			delta, _ := asInt(last["$0xa662d8be"])
			next := delta + value - old
			if next < -0x80000000 || next > 0x7fffffff {
				return newErr("bad_value")
			}
			last["$0xa662d8be"] = next
			last["$0x818f6f6d"] = value
		}
	}
	return nil
}
