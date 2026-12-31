package xcengine

import "strconv"

func (ed *editor) quantityAction(row InvRecord, maximum int64) map[string]any {
	d := ed.data
	min := int64(1)
	if row.Item == hashName("currency_cash") {
		min = 0
	}
	return d.action("quantity", d.translated("保存", "Save"), map[string]any{
		"group": row.Group,
		"uid":   row.UID,
	}, []map[string]any{
		d.editField("value", d.translated("数量", "Amount"), row.Amount, withRange(min, maximum)),
	}, false)
}

func (ed *editor) viewMoney() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	rows := []map[string]any{}
	accounts, err := ed.inv.accounts()
	if err != nil {
		return nil, nil, err
	}
	for _, a := range accounts {
		total := a.Total()
		limitsMin, limitsMax, err := ed.inv.moneyLimits(a, false, false, false)
		if err != nil {
			return nil, nil, err
		}
		minValue := limitsMin
		if a.Kind == "checking" {
			minValue = 0
		}
		actions := []map[string]any{
			d.action("money_set", d.translated("保存金额", "Save amount"), map[string]any{
				"group": a.Group,
				"kind":  a.Kind,
			}, []map[string]any{
				d.editField("value", d.translated("金额", "Amount"), total, withRange(minValue, limitsMax)),
				d.scopeField(),
			}, false),
			d.action("money_set", d.translated("补到上限", "Fill to limit"), map[string]any{
				"group": a.Group,
				"kind":  a.Kind,
				"value": limitsMax,
			}, nil, false),
		}
		if a.Kind != "wallet" {
			_, boxesMax, err := ed.inv.moneyLimits(a, true, false, false)
			if err != nil {
				return nil, nil, err
			}
			actions = append(actions, d.action("money_set", d.translated("扩容银行", "Expand bank"), map[string]any{
				"group": a.Group,
				"kind":  a.Kind,
				"boxes": true,
			}, []map[string]any{
				d.editField("value", d.translated("金额", "Amount"), total, withRange(minValue, boxesMax)),
			}, true))
		}
		if a.Kind == "checking" {
			_, bigMax, err := ed.inv.moneyLimits(a, true, true, false)
			if err != nil {
				return nil, nil, err
			}
			actions = append(actions, d.action("money_set", d.translated("大额银行", "Big bank"), map[string]any{
				"group": a.Group,
				"kind":  a.Kind,
				"big":   true,
				"boxes": true,
			}, []map[string]any{
				d.editField("value", d.translated("金额", "Amount"), total, withRange(int64(0), bigMax)),
			}, true))
		}
		rows = append(rows, d.row(
			a.Kind+" · "+ed.characterLabel(a.Owner),
			strconv.FormatInt(total, 10)+" / "+strconv.FormatInt(a.Capacity(), 10),
			rowOptions{actions: actions},
		))
	}
	records, err := ed.inv.records()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range records {
		if r.Item == 0x0662f5f3 && r.Slot == 0xce548cf5 {
			rows = append(rows, d.row("DaCity Coin", strconv.FormatInt(r.Amount, 10), rowOptions{
				actions: []map[string]any{ed.quantityAction(r, 0x7fffffff)},
			}))
		}
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) applyQuantity(group, uid int64, v map[string]any) error {
	d := ed.data
	r, err := ed.inv.record(group, uid)
	if err != nil {
		return err
	}
	if r.Table != mainTable || r.Item == hashName("currency_cash") {
		return newErr("bad_request")
	}
	children, err := ed.inv.children(r.Group, r.UID)
	if err != nil {
		return err
	}
	if len(children) > 0 {
		return newErr("bad_request")
	}
	max := ed.inv.maximum(r)
	var ammo []any
	if raw, ok := d.Map("research", "AMMO")[idKey(r.Item)].([]any); ok {
		ammo = raw
	}
	if ammo != nil && len(ammo) > 1 {
		if specCap, ok := asInt(ammo[1]); ok {
			max = maxInt64Of(specCap, r.Amount)
		}
	}
	minBound := int64(0)
	if ammo == nil {
		minBound = 1
	}
	maxBound := max
	if r.Item == 0x0662f5f3 {
		maxBound = 0x7fffffff
	}
	value, err := intField(v, "value", &minBound, &maxBound)
	if err != nil {
		return err
	}
	return ed.inv.setAmount(r, value)
}
