package xcengine

import (
	"strconv"
	"strings"
)

func (ed *editor) viewInventory() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	records, err := ed.inv.records()
	if err != nil {
		return nil, nil, err
	}
	rows := make([]map[string]any, 0, len(records))
	currencyCash := hashName("currency_cash")
	for _, r := range records {
		actions := []map[string]any{}
		if r.Table == mainTable && r.Item != currencyCash {
			children, err := ed.inv.children(r.Group, r.UID)
			if err != nil {
				return nil, nil, err
			}
			if len(children) == 0 {
				actions = append(actions, ed.quantityAction(r, ed.inv.maximum(r)))
			}
		}
		kind := d.itemKindZh(r.Item)
		slot := d.slotNameZh(d.Name(r.Slot))
		prefix := ""
		if kind != "" {
			prefix = kind + " · "
		}
		subtitle := prefix + strconv.FormatInt(r.Amount, 10) + " · " + slot + " · " + strconv.FormatInt(r.UID, 10)
		groupText := strconv.FormatInt(r.Group, 10)
		rows = append(rows, d.row(d.itemTitle(r.Item), subtitle, rowOptions{
			actions:     actions,
			category:    groupText,
			hasCategory: true,
			id:          groupText + ":" + strconv.FormatInt(r.UID, 10),
			hasID:       true,
		}))
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) viewItemsSection(section string) ([]map[string]any, []map[string]any, error) {
	d := ed.data
	kind := section
	if section == "tools" {
		kind = "tool"
	}
	key := map[string]string{"pocket": "POCKET", "tool": "TOOLS", "storage": "STORAGE"}[kind]
	if key == "" {
		return nil, nil, newErr("bad_request")
	}
	places, err := ed.inv.places(kind)
	if err != nil {
		return nil, nil, err
	}
	slots := d.Map("item_add", "SLOTS")
	slotRaw, _ := asInt(slots[kind])
	slotHash := toUint32(slotRaw)
	rows := []map[string]any{}
	for _, rawSpec := range d.List("item_data", key) {
		spec, ok := rawSpec.([]any)
		if !ok || len(spec) < 3 {
			continue
		}
		itemRaw, _ := asInt(spec[0])
		item := toUint32(itemRaw)
		name := toString(spec[1])
		capRaw, _ := asInt(spec[2])
		capacity := capRaw
		if capacity < 0 {
			capacity = 999
		}
		held := make([]string, 0, len(places))
		for _, p := range places {
			children, err := ed.inv.children(p.Group, p.Root)
			if err != nil {
				return nil, nil, err
			}
			var qty int64
			for _, child := range children {
				if child.Item == item && child.Slot == slotHash {
					qty += child.Amount
				}
			}
			held = append(held, p.Label+": "+strconv.FormatInt(qty, 10))
		}
		category := d.itemCategoryZh(kind, item, name)
		heldText := strings.Join(held, ", ")
		subtitle := heldText
		if category != "" && category != "其他" {
			subtitle = category + " · " + heldText
		}
		choices := []any{map[string]any{"value": int64(-1), "label": d.translated("全部", "All")}}
		if kind != "storage" {
			for _, p := range places {
				choices = append(choices, map[string]any{"value": p.Group, "label": p.Label})
			}
		}
		fields := []map[string]any{
			d.editField("value", d.translated("数量", "Amount"), int64(1), withRange(int64(1), maxInt64Of(capacity, 1))),
			d.editField("group", d.translated("给予对象", "Recipient"), int64(-1), d.withChoices(choices)),
		}
		actions := []map[string]any{
			d.action("item_give_to", d.translated("保存", "Save"), map[string]any{
				"kind": kind,
				"item": int64(item),
			}, fields, true),
		}
		rows = append(rows, d.row(d.gameNameWithEnglishLabel(name), subtitle, rowOptions{actions: actions}))
	}
	if len(places) == 0 {
		ed.pendingNote = d.translated("此存档中没有对应的角色或储物容器。", "No matching character or storage container exists in this save.")
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) applyItemGiveTo(v map[string]any) error {
	d := ed.data
	kind := toString(v["kind"])
	key := map[string]string{"pocket": "POCKET", "tool": "TOOLS", "storage": "STORAGE"}[kind]
	if key == "" {
		return newErr("bad_request")
	}
	item, err := intField(v, "item", nil, nil)
	if err != nil {
		return err
	}
	var spec []any
	for _, raw := range d.List("item_data", key) {
		row, ok := raw.([]any)
		if !ok || len(row) < 3 {
			continue
		}
		if id, _ := asInt(row[0]); id == item {
			spec = row
			break
		}
	}
	if spec == nil {
		return newErr("bad_request")
	}
	capRaw, _ := asInt(spec[2])
	if capRaw < 0 {
		capRaw = 999
	}
	minAmount := int64(1)
	amount, err := intField(v, "value", &minAmount, &capRaw)
	if err != nil {
		return err
	}
	group, err := intField(v, "group", nil, nil)
	if err != nil {
		return err
	}
	places, err := ed.inv.places(kind)
	if err != nil {
		return err
	}
	filtered := make([]place, 0, len(places))
	for _, p := range places {
		if group < 0 || p.Group == group {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		return newErr("layout_changed")
	}
	slotRaw, _ := asInt(d.Map("item_add", "SLOTS")[kind])
	slotHash := toUint32(slotRaw)
	itemHash := toUint32(item)
	for _, p := range filtered {
		children, err := ed.inv.children(p.Group, p.Root)
		if err != nil {
			return err
		}
		var found []InvRecord
		for _, child := range children {
			if child.Table == mainTable && child.Item == itemHash && child.Slot == slotHash {
				found = append(found, child)
			}
		}
		if len(found) > 1 {
			return newErr("layout_changed")
		}
		if len(found) == 1 {
			if err := ed.inv.setAmount(found[0], amount); err != nil {
				return err
			}
			continue
		}
		if err := ed.inv.insert(p.Group, p.Root, []map[string]any{{
			"table": mainTable,
			"item":  item,
			"slot":  int64(slotHash),
			"qty":   amount,
			"flag":  false,
		}}); err != nil {
			return err
		}
	}
	return nil
}
