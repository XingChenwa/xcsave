package xcengine

import "math"

// applyUpdates handles every action defined by legacy game_updates.dart's
// _updatesApply. Unknown actions return (false, nil) so later handlers run.

func (ed *editor) applyUpdates(v map[string]any, action string) (bool, error) {
	var err error
	switch action {
	case "repair_unlock_preset":
		err = ed.updatesRepairUnlockPreset()
	case "preset_unlock_all":
		err = ed.applyUnlock("unlock_all", v)
	case "clothing_unlock_all":
		err = ed.updatesUnlockClothing()
	case "wear_vest":
		var char int64
		if char, err = intField(v, "char", nil, nil); err == nil {
			err = ed.updatesWearVest(toUint32(char))
		}
	case "rainy_fund":
		err = ed.updatesRainyFund(v)
	case "phone_replace", "phone_delete":
		err = ed.updatesPhoneApply(v, action)
	case "bank_label", "bank_trim", "bank_amount", "bank_add":
		err = ed.updatesApplyLedger(v, action)
	case "event_reoffer":
		err = ed.updatesEventReoffer()
	case "garage_grant":
		var id int64
		if id, err = intField(v, "id", nil, nil); err == nil {
			err = ed.updatesGrantGarage(id)
		}
	case "house_complete":
		err = ed.updatesCompleteHouse()
	case "mission_state":
		var id int64
		if id, err = intField(v, "id", nil, nil); err == nil {
			err = ed.updatesMissionState(id, dartInterp(v["value"]))
		}
	case "mission_import":
		err = ed.updatesMissionImport(v)
	case "mission_flow":
		var id, state int64
		if id, err = intField(v, "id", nil, nil); err == nil {
			if state, err = intField(v, "value", nil, nil); err == nil {
				if state != 0 && state != 2 && state != 6 && state != 15 {
					err = newErr("bad_value")
				} else {
					err = ed.updatesFlowState(id, state, nil)
				}
			}
		}
	case "vehicle_discover":
		var model *string
		if raw, has := v["model"]; has && raw != nil {
			text, ok := raw.(string)
			if !ok {
				err = newErr("internal_error", "type error: model is not a string")
			} else {
				model = &text
			}
		}
		if err == nil {
			err = ed.updatesDiscoverVehicles(model, nil)
		}
	case "trophy_progress":
		err = ed.updatesTrophyProgress(v)
	case "vehicle_upgrade":
		var group, uid int64
		if group, err = intField(v, "group", nil, nil); err == nil {
			if uid, err = intField(v, "uid", nil, nil); err == nil {
				err = ed.updatesAddVehicleUpgrades(group, uid, dartInterp(v["key"]))
			}
		}
	default:
		return false, nil
	}
	if err == errUpdatesTypeError || err == errUpdatesStateError {
		return true, updatesInternalError(err)
	}
	return true, err
}

// ---------- phone ----------

func (ed *editor) updatesMessages() ([]any, error) {
	inner, err := ed.updatesInner(updatesPhoneBlock)
	if err != nil {
		return nil, err
	}
	return updatesListField(inner, "$0x2c453141")
}

func (ed *editor) updatesPhoneApply(v map[string]any, action string) error {
	rows, err := ed.updatesMessages()
	if err != nil {
		return err
	}
	index, err := intField(v, "index", nil, nil)
	if err != nil {
		return err
	}
	if index < 0 || index >= int64(len(rows)) {
		return newErr("selection_changed")
	}
	entry, ok := rows[index].(map[string]any)
	if !ok {
		return errUpdatesStateError
	}
	current, err := updatesOptionalRefID(entry, "$0x9525e813")
	if err != nil {
		return err
	}
	if current == 0 {
		return newErr("selection_changed")
	}
	if action == "phone_delete" {
		entry["$0x9525e813"] = int64(0)
		entry["$0x943db143"] = int64(0)
		return nil
	}
	value, err := intField(v, "value", nil, nil)
	if err != nil {
		return err
	}
	texts := ed.data.Map("phone_text_data", "TEXT")
	if _, known := texts[dartInterp(value)]; !known {
		return newErr("bad_value")
	}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		existing, err := updatesOptionalRefID(row, "$0x9525e813")
		if err != nil {
			return err
		}
		if int64(existing) == value {
			return newErr("bad_value")
		}
	}
	stored := value
	if value >= 0x80000000 {
		stored = value - 0x100000000
	}
	entry["$0x9525e813"] = stored
	return nil
}

// ---------- bank ledger ----------

func updatesContainsInt(list []any, value int64) bool {
	for _, raw := range list {
		if n, ok := updatesStrictInt(raw); ok && n == value {
			return true
		}
	}
	return false
}

func (ed *editor) updatesApplyLedger(v map[string]any, action string) error {
	kind := dartInterp(v["kind"])
	if kind != "checking" && kind != "savings" {
		return newErr("bad_request")
	}
	inner, err := ed.updatesInner(updatesBankBlock)
	if err != nil {
		return err
	}
	rows, storeRows, err := updatesColumnSlot(inner, updatesLedgerKey(kind), false)
	if err != nil {
		return err
	}
	entries, err := updatesBankLedgerEntries(rows)
	if err != nil {
		return err
	}
	rawEntries := make([]any, 0, len(entries))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if ts, ok := updatesStrictInt(row["$0x9d8e7980"]); ok && ts != 0 {
			rawEntries = append(rawEntries, raw)
		}
	}
	labels := ed.data.List("text_labels_data", "BANK_LEDGER")
	if action == "bank_trim" {
		keep, err := intField(v, "value", nil, nil)
		if err != nil {
			return err
		}
		if keep < 1 {
			return newErr("bad_value")
		}
		// Sort descending by timestamp; insertion sort keeps equal timestamps
		// in their original order.
		sorted := append([]any{}, entries...)
		for i := 1; i < len(sorted); i++ {
			for j := i; j > 0; j-- {
				a, _ := updatesStrictInt(sorted[j].(map[string]any)["$0x9d8e7980"])
				b, _ := updatesStrictInt(sorted[j-1].(map[string]any)["$0x9d8e7980"])
				if a <= b {
					break
				}
				sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
			}
		}
		ids := map[int64]bool{}
		for i, raw := range sorted {
			if int64(i) >= keep {
				break
			}
			ts, _ := updatesStrictInt(raw.(map[string]any)["$0x9d8e7980"])
			ids[ts] = true
		}
		kept := make([]any, 0, len(rows))
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			remove := false
			if rawTS, has := row["$0x9d8e7980"]; has {
				if ts, ok := updatesStrictInt(rawTS); ok {
					remove = ts != 0 && !ids[ts]
				} else if n, ok := updatesNumberValue(rawTS); ok {
					remove = n != 0
				} else {
					remove = true
				}
			} else {
				remove = true
			}
			if !remove {
				kept = append(kept, raw)
			}
		}
		storeRows(kept)
		return nil
	}
	if action == "bank_label" {
		label, err := intField(v, "value", nil, nil)
		if err != nil {
			return err
		}
		if !updatesContainsInt(labels, label) {
			return newErr("bad_value")
		}
		entryID, err := intField(v, "entry", nil, nil)
		if err != nil {
			return err
		}
		var match map[string]any
		for _, raw := range rows {
			entry, ok := raw.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			if ts, ok := updatesStrictInt(entry["$0x9d8e7980"]); ok && ts == entryID {
				if match != nil {
					return errUpdatesStateError
				}
				match = entry
			}
		}
		if match == nil {
			return errUpdatesStateError
		}
		first, err := updatesOptionalRefID(match, "$0xd876c338")
		if err != nil {
			return err
		}
		var key string
		if first != 0 {
			key = "$0xd876c338"
		} else {
			second, err := updatesOptionalRefID(match, "$0x37f7ebed")
			if err != nil {
				return err
			}
			if second != 0 {
				key = "$0x37f7ebed"
			}
		}
		if key == "" {
			return newErr("bad_value")
		}
		match[key] = hashRef(toUint32(label))
		return nil
	}
	value, err := intField(v, "value", nil, nil)
	if err != nil {
		return err
	}
	if value < -0x80000000 || value > 0x7fffffff {
		return newErr("bad_value")
	}
	accounts, err := ed.inv.accounts()
	if err != nil {
		return err
	}
	var matching []MoneyAccount
	for _, account := range accounts {
		if account.Kind == kind {
			matching = append(matching, account)
		}
	}
	if len(matching) != 1 {
		return newErr("layout_changed")
	}
	account := matching[0]
	original := make([]any, len(rows))
	for i, raw := range rows {
		original[i] = cloneValue(raw)
	}
	checking := kind == "checking"
	if action == "bank_add" {
		label, err := intField(v, "label", nil, nil)
		if err != nil {
			return err
		}
		if value == 0 || !updatesContainsInt(labels, label) {
			return newErr("bad_value")
		}
		total := account.Total() + value
		if err := ed.inv.money(account.Group, kind, total, checking, checking, false); err != nil {
			return err
		}
		sorted := append([]any{}, rawEntries...)
		for i := 1; i < len(sorted); i++ {
			for j := i; j > 0; j-- {
				a, _ := updatesStrictInt(sorted[j].(map[string]any)["$0x9d8e7980"])
				b, _ := updatesStrictInt(sorted[j-1].(map[string]any)["$0x9d8e7980"])
				if a >= b {
					break
				}
				sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
			}
		}
		var entry map[string]any
		if len(sorted) == 0 {
			if len(original) == 0 {
				entry = map[string]any{}
			} else {
				copied, ok := cloneValue(original[0]).(map[string]any)
				if !ok {
					return errUpdatesStateError
				}
				entry = copied
			}
		} else {
			last := sorted[len(sorted)-1].(map[string]any)
			copied, ok := cloneValue(last).(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			entry = copied
		}
		timestamp := int64(1)
		if len(sorted) > 0 {
			lastTS, _ := updatesStrictInt(sorted[len(sorted)-1].(map[string]any)["$0x9d8e7980"])
			timestamp = lastTS + 1
		}
		owner, hasOwner := entry["$0x6d0bd92f"]
		if !hasOwner || owner == nil {
			owner = int64(0xc0000002)
		}
		entry["$0x9d8e7980"] = timestamp
		entry["$0x6d0bd92f"] = owner
		entry["$0xf0e40798"] = hashRef(0)
		entry["$0xd876c338"] = hashRef(0)
		entry["$0x37f7ebed"] = hashRef(toUint32(label))
		entry["$0xcfcdc72c"] = int64(0)
		entry["$0x706a1287"] = int64(0)
		entry["$0xa662d8be"] = value
		entry["$0x818f6f6d"] = total
		kept := make([]any, 0, len(original)+1)
		for _, raw := range original {
			row, ok := raw.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			if ts, ok := updatesNumberValue(row["$0x9d8e7980"]); ok && ts == 0 {
				continue
			}
			kept = append(kept, raw)
		}
		kept = append(kept, entry)
		if checking && len(kept) > 100 {
			for i := 1; i < len(kept); i++ {
				for j := i; j > 0; j-- {
					a, okA := updatesStrictInt(kept[j].(map[string]any)["$0x9d8e7980"])
					b, okB := updatesStrictInt(kept[j-1].(map[string]any)["$0x9d8e7980"])
					if !okA || !okB {
						return errUpdatesTypeError
					}
					if a >= b {
						break
					}
					kept[j], kept[j-1] = kept[j-1], kept[j]
				}
			}
			kept = kept[len(kept)-100:]
		}
		storeRows(kept)
		return nil
	}
	// bank_amount
	entryID, err := intField(v, "entry", nil, nil)
	if err != nil {
		return err
	}
	var match map[string]any
	for _, raw := range original {
		entry, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		if ts, ok := updatesStrictInt(entry["$0x9d8e7980"]); ok && ts == entryID {
			if match != nil {
				return errUpdatesStateError
			}
			match = entry
		}
	}
	if match == nil {
		return errUpdatesStateError
	}
	amount, ok := updatesStrictInt(match["$0xa662d8be"])
	if !ok {
		return newErr("layout_changed")
	}
	diff := value - amount
	match["$0xa662d8be"] = value
	for _, raw := range original {
		entry, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ts, ok := updatesStrictInt(entry["$0x9d8e7980"])
		if !ok {
			return errUpdatesTypeError
		}
		if ts < entryID {
			continue
		}
		balance, ok := updatesStrictInt(entry["$0x818f6f6d"])
		if !ok {
			continue
		}
		next := balance + diff
		if next < 0 || next > 0x7fffffff {
			return newErr("bad_value")
		}
		entry["$0x818f6f6d"] = next
	}
	if err := ed.inv.money(account.Group, kind, account.Total()+diff, checking, checking, false); err != nil {
		return err
	}
	storeRows(original)
	return nil
}

// ---------- events / house / missions ----------

func (ed *editor) updatesEventReoffer() error {
	inner, err := ed.updatesInner(updatesEventBlock)
	if err != nil {
		return err
	}
	records, err := updatesListField(inner, "$0x480afae2")
	if err != nil {
		return err
	}
	var hits []map[string]any
	for _, raw := range records {
		record, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ref, err := updatesOptionalRefID(record, "$0x08a36043")
		if err != nil {
			return err
		}
		if ref == 0x5f5eeb7e {
			hits = append(hits, record)
		}
	}
	if len(hits) != 1 {
		return newErr("layout_changed")
	}
	state, ok := updatesStrictInt(hits[0]["$0x56350faf"])
	if !ok {
		return newErr("layout_changed")
	}
	if state == 0 {
		hits[0]["$0x56350faf"] = int64(1)
	}
	return nil
}

func updatesAppendInteractionIDs(list []any, ids []int64) ([]any, error) {
	out := append([]any{}, list...)
	if len(list) == 1 {
		only, ok := list[0].(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		ref, err := updatesRefIDAt(only, "$0xe30a73b2")
		if err != nil {
			return nil, err
		}
		if ref == 0 {
			out = out[:0]
		}
	}
	have := map[uint32]bool{}
	for _, raw := range out {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		ref, err := updatesRefIDAt(entry, "$0xe30a73b2")
		if err != nil {
			return nil, err
		}
		have[ref] = true
	}
	for _, id := range ids {
		if have[toUint32(id)] {
			continue
		}
		out = append(out, map[string]any{"$0xe30a73b2": hashRef(toUint32(id))})
	}
	return out, nil
}

func updatesSignedHash(hash uint32) int64 {
	if hash >= 0x80000000 {
		return int64(hash) - 0x100000000
	}
	return int64(hash)
}

func (ed *editor) updatesCompleteHouse() error {
	inner, err := ed.updatesInner(updatesHouseBlock)
	if err != nil {
		return err
	}
	rows, err := updatesListField(inner, "$0x17c865dc")
	if err != nil {
		return err
	}
	expected := map[uint32]bool{}
	for _, raw := range ed.data.List("house_repairs", "TASKS") {
		task, ok := raw.([]any)
		if !ok || len(task) == 0 {
			continue
		}
		if id, ok := asInt(task[0]); ok {
			expected[toUint32(id)] = true
		}
	}
	rowIDs := map[uint32]bool{}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		id, err := updatesRefIDAt(row, "$0x4fadc447")
		if err != nil {
			return err
		}
		rowIDs[id] = true
	}
	valid := len(rows) == len(expected)
	if valid {
		for id := range rowIDs {
			if !expected[id] {
				valid = false
				break
			}
		}
	}
	if !valid {
		return newErr("layout_changed")
	}
	doneCount := 0
	for _, raw := range rows {
		row := raw.(map[string]any)
		if done, _ := row["$0x6b5e08c1"].(bool); done {
			doneCount++
		}
	}
	if doneCount == len(rows) {
		return nil
	}
	if doneCount > 0 {
		return newErr("layout_changed")
	}
	interactions, err := ed.updatesInner(updatesInteractionBlock)
	if err != nil {
		return err
	}
	doneList, storeDone, err := updatesColumnSlot(interactions, "$0x047f70c2", false)
	if err != nil {
		return err
	}
	blockedList, storeBlocked, err := updatesColumnSlot(interactions, "$0x8bd0696d", false)
	if err != nil {
		return err
	}
	keep := make([]any, 0, len(blockedList))
	for _, raw := range blockedList {
		entry, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ref, err := updatesRefIDAt(entry, "$0xe30a73b2")
		if err != nil {
			return err
		}
		if ref != 0xbc48fc28 {
			keep = append(keep, raw)
		}
	}
	if len(keep) == 0 {
		return newErr("layout_changed")
	}
	sei, err := ed.updatesInner(updatesSeiBlock)
	if err != nil {
		return err
	}
	seiList, storeSei, err := updatesColumnSlot(sei, "$0x5e202b2a", false)
	if err != nil {
		return err
	}
	completion, err := ed.updatesInner(updatesCompletionBlock)
	if err != nil {
		return err
	}
	completionList, storeCompletion, err := updatesColumnSlot(completion, "$0x7ed0c5af", false)
	if err != nil {
		return err
	}
	news, err := ed.updatesInner(updatesNewsBlock)
	if err != nil {
		return err
	}
	newsList, storeNews, err := updatesColumnSlot(news, "$0xfd98f03c", false)
	if err != nil {
		return err
	}
	physique, err := ed.updatesInner(updatesPhysiqueBlock)
	if err != nil {
		return err
	}
	var timer int64
	if physiqueMap, ok := physique.(map[string]any); ok {
		if holder, ok := physiqueMap["$0x6e3c5198"].(map[string]any); ok {
			if raw, has := holder["$0x119dc4e7"]; has {
				if n, ok := updatesStrictInt(raw); ok {
					timer = n
				} else {
					return newErr("layout_changed")
				}
			} else {
				return newErr("layout_changed")
			}
		} else {
			return errUpdatesStateError
		}
	} else {
		return errUpdatesStateError
	}
	globals, err := ed.updatesInner(updatesGlobalsBlock)
	if err != nil {
		return err
	}
	globalsList, storeGlobals, err := updatesColumnSlot(globals, "$0x0924889d", false)
	if err != nil {
		return err
	}

	// Validation is complete; apply the mutations in the Dart order.
	for _, raw := range rows {
		raw.(map[string]any)["$0x6b5e08c1"] = true
	}
	doneIDs := make([]int64, 0, len(ed.data.List("house_repairs", "DONE_INTERACTIONS")))
	for _, raw := range ed.data.List("house_repairs", "DONE_INTERACTIONS") {
		n, ok := updatesStrictInt(raw)
		if !ok {
			return errUpdatesTypeError
		}
		doneIDs = append(doneIDs, n)
	}
	nextDone, err := updatesAppendInteractionIDs(doneList, doneIDs)
	if err != nil {
		return err
	}
	storeDone(nextDone)
	storeBlocked(keep)
	nextSei, err := updatesAppendInteractionIDs(seiList, []int64{0x3c7fa243})
	if err != nil {
		return err
	}
	storeSei(nextSei)
	hasCompletion := false
	for _, raw := range completionList {
		entry, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ref, err := updatesRefIDAt(entry, "$0xea0ddfb4")
		if err != nil {
			return err
		}
		if ref == 0x449725be {
			hasCompletion = true
			break
		}
	}
	if !hasCompletion {
		position := 0
		for _, raw := range completionList {
			entry, ok := raw.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			ref, err := updatesRefIDAt(entry, "$0xea0ddfb4")
			if err != nil {
				return err
			}
			if updatesSignedHash(ref) < updatesSignedHash(0x449725be) {
				position++
			}
		}
		inserted := map[string]any{"$0xea0ddfb4": hashRef(0x449725be), "$0x56a4ee91": int64(2)}
		next := make([]any, 0, len(completionList)+1)
		next = append(next, completionList[:position]...)
		next = append(next, inserted)
		next = append(next, completionList[position:]...)
		storeCompletion(next)
	}
	hasNews := false
	for _, raw := range newsList {
		entry, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ref, err := updatesRefIDAt(entry, "$0x4e58752b")
		if err != nil {
			return err
		}
		if ref == 0x00f84f36 {
			hasNews = true
			break
		}
	}
	if !hasNews {
		next := append(append([]any{}, newsList...), map[string]any{
			"$0x4e58752b": hashRef(0x00f84f36),
			"$0x6fe7bcc4": int64(0),
		})
		storeNews(next)
	}
	hasGlobal := false
	for _, raw := range globalsList {
		entry, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ref, err := updatesRefIDAt(entry, "$0x6098a50e")
		if err != nil {
			return err
		}
		if ref == 0x1067fb72 {
			hasGlobal = true
			break
		}
	}
	if !hasGlobal {
		next := append(append([]any{}, globalsList...), map[string]any{
			"$0x6098a50e": hashRef(0x1067fb72),
			"$0xf4e53011": timer,
		})
		storeGlobals(next)
	}
	return nil
}

type updatesFlowEntry struct {
	ID    int64
	State int64
}

func (ed *editor) updatesMissionFlows() ([]updatesFlowEntry, map[int64]int64, error) {
	known := ed.data.Map("mission_list_data", "FLOW_UNLOCKS")
	var order []updatesFlowEntry
	values := map[int64]int64{}
	for _, block := range []uint32{updatesFlowBlockA, updatesFlowBlockB} {
		root, err := ed.updatesPayload(block)
		if err != nil {
			return nil, nil, err
		}
		ids, _, err := updatesColumnSlot(root, updatesFlowIDsColumn, false)
		if err != nil {
			return nil, nil, err
		}
		states, _, err := updatesColumnSlot(root, updatesFlowStatesColumn, false)
		if err != nil {
			return nil, nil, err
		}
		if len(ids) != len(states) {
			return nil, nil, newErr("layout_changed")
		}
		for i := range ids {
			id, err := updatesRefID(ids[i])
			if err != nil {
				return nil, nil, err
			}
			if _, ok := known[idKey(id)]; !ok {
				continue
			}
			state, ok := updatesStrictInt(states[i])
			if !ok {
				return nil, nil, errUpdatesTypeError
			}
			if index, exists := values[int64(id)]; exists {
				_ = index
				values[int64(id)] = state
				for j := range order {
					if order[j].ID == int64(id) {
						order[j].State = state
						break
					}
				}
				continue
			}
			values[int64(id)] = state
			order = append(order, updatesFlowEntry{ID: int64(id), State: state})
		}
	}
	return order, values, nil
}

func updatesMissionSpec(ed *editor, id int64) ([]any, error) {
	var matches [][]any
	for _, raw := range ed.data.List("mission_list_data", "MISSIONS") {
		spec, ok := raw.([]any)
		if !ok || len(spec) < 4 {
			continue
		}
		specID, ok := asInt(spec[3])
		if ok && specID == id {
			matches = append(matches, spec)
		}
	}
	if len(matches) != 1 {
		return nil, errUpdatesStateError
	}
	return matches[0], nil
}

func (ed *editor) updatesMissionState(id int64, state string) error {
	if state != "done" && state != "active" {
		return newErr("bad_value")
	}
	spec, err := updatesMissionSpec(ed, id)
	if err != nil {
		return err
	}
	tracker, err := ed.updatesPayload(updatesMissionBlock)
	if err != nil {
		return err
	}
	records, storeRecords, err := updatesColumnSlot(tracker, "$0xe7c7e525", false)
	if err != nil {
		return err
	}
	knownList, storeKnown, err := updatesColumnSlot(tracker, "$0x78807d00", false)
	if err != nil {
		return err
	}
	activeList, storeActive, err := updatesColumnSlot(tracker, "$0x84a65919", false)
	if err != nil {
		return err
	}
	var matches []map[string]any
	for _, raw := range records {
		record, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		ref, err := updatesRefIDAt(record, "$0xacec22be")
		if err != nil {
			return err
		}
		if int64(ref) == id {
			matches = append(matches, record)
		}
	}
	if len(matches) > 1 || len(records) == 0 {
		return newErr("layout_changed")
	}
	var rec map[string]any
	created := false
	if len(matches) == 0 {
		copied, ok := cloneValue(records[0]).(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		rec = copied
		created = true
	} else {
		rec = matches[0]
	}
	optional := false
	if rawKind, ok := spec[1].(string); ok && rawKind == "O" {
		optional = true
	}
	base := int64(0x140)
	if optional {
		base = 0x40
	}
	bits := int64(0)
	if rawBits, has := rec["$0x56df0684"]; has && rawBits != nil {
		parsed, ok := updatesStrictInt(rawBits)
		if !ok {
			return errUpdatesTypeError
		}
		bits = parsed
	}
	beforeDone := bits&0x80 != 0 && len(matches) > 0
	if created {
		rec["$0xacec22be"] = hashRef(toUint32(id))
		rec["$0x56df0684"] = base
		storeRecords(append(append([]any{}, records...), rec))
	}
	knownFound := false
	for _, raw := range knownList {
		ref, err := updatesRefID(raw)
		if err != nil {
			return err
		}
		if int64(ref) == id {
			knownFound = true
			break
		}
	}
	if !knownFound {
		storeKnown(append(append([]any{}, knownList...), hashRef(toUint32(id))))
	}
	activeFound := false
	for _, raw := range activeList {
		ref, err := updatesRefID(raw)
		if err != nil {
			return err
		}
		if int64(ref) == id {
			activeFound = true
			break
		}
	}
	if state == "done" {
		nextBits := bits
		if nextBits == 0 {
			nextBits = base
		}
		rec["$0x56df0684"] = nextBits | 0x80 | (base & 0x100)
		if activeFound {
			kept := make([]any, 0, len(activeList))
			for _, raw := range activeList {
				ref, err := updatesRefID(raw)
				if err != nil {
					return err
				}
				if int64(ref) != id {
					kept = append(kept, raw)
				}
			}
			storeActive(kept)
		}
	} else {
		rec["$0x56df0684"] = (bits & ^int64(0x80)) | base
		if !activeFound {
			storeActive(append(append([]any{}, activeList...), hashRef(toUint32(id))))
		}
	}
	completion, err := ed.updatesInner(updatesCompletionBlock)
	if err != nil {
		return err
	}
	completionList, storeCompletion, err := updatesColumnSlot(completion, "$0x7ed0c5af", false)
	if err != nil {
		return err
	}
	if state == "done" {
		found := false
		for _, raw := range completionList {
			entry, ok := raw.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			ref, err := updatesRefIDAt(entry, "$0xea0ddfb4")
			if err != nil {
				return err
			}
			if int64(ref) == id {
				found = true
				break
			}
		}
		if !found {
			position := 0
			for _, raw := range completionList {
				entry, ok := raw.(map[string]any)
				if !ok {
					return errUpdatesStateError
				}
				ref, err := updatesRefIDAt(entry, "$0xea0ddfb4")
				if err != nil {
					return err
				}
				if updatesSignedHash(ref) < updatesSignedHash(toUint32(id)) {
					position++
				}
			}
			kind := int64(1)
			if optional {
				kind = 2
			}
			inserted := map[string]any{"$0xea0ddfb4": hashRef(toUint32(id)), "$0x56a4ee91": kind}
			next := make([]any, 0, len(completionList)+1)
			next = append(next, completionList[:position]...)
			next = append(next, inserted)
			next = append(next, completionList[position:]...)
			storeCompletion(next)
		}
	} else {
		kept := make([]any, 0, len(completionList))
		changed := false
		for _, raw := range completionList {
			entry, ok := raw.(map[string]any)
			if !ok {
				return errUpdatesStateError
			}
			ref, err := updatesRefIDAt(entry, "$0xea0ddfb4")
			if err != nil {
				return err
			}
			if int64(ref) == id {
				changed = true
				continue
			}
			kept = append(kept, raw)
		}
		if changed {
			storeCompletion(kept)
		}
	}
	if beforeDone != (state == "done") && ed.tree.Has(updatesStatsBlock) {
		entries, err := ed.updatesStatEntries()
		if err != nil {
			return err
		}
		item := "story"
		if optional {
			item = "optionaltasks"
		}
		row, ok := ed.updatesStatAt(entries, "totalprogressmade", item, "story000")
		if ok {
			if value, isDouble := updatesStrictDouble(row["value"]); isDouble {
				next := (math.Round(value/0.99) + map[bool]float64{true: 1, false: -1}[state == "done"]) * 0.99
				if next < 0 {
					next = 0
				} else if next > 100 {
					next = 100
				}
				index, _ := asInt(row["index"])
				if err := ed.setStat(toString(row["table"]), int(index), float32Round(next)); err != nil {
					return err
				}
				overallEntries, err := ed.updatesStatEntries()
				if err != nil {
					return err
				}
				if overall, ok := ed.updatesStatAt(overallEntries, "totalprogressmade", 0, "story000"); ok {
					report, err := ed.updatesCompletionReport()
					if err != nil {
						return err
					}
					total := updatesProjected(report)
					overallIndex, _ := asInt(overall["index"])
					if err := ed.setStat(toString(overall["table"]), int(overallIndex), float32Round(total)); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (ed *editor) updatesMissionImport(v map[string]any) error {
	sourceName := ""
	rawSource, hasSource := v["source"]
	if hasSource && rawSource != nil {
		text, ok := rawSource.(string)
		if !ok {
			return newErr("internal_error", "type error: source is not a string")
		}
		sourceName = text
	}
	var source *Slot
	if sourceName == "" {
		if len(ed.session.Slots) == 0 {
			return newErr("no_slot")
		}
		source = ed.session.Slots[0]
	} else {
		for _, slot := range ed.session.Slots {
			if slot.Name == sourceName {
				source = slot
				break
			}
		}
		if source == nil {
			return newErr("no_slot")
		}
	}
	if source.Name == ed.slot.Name {
		return newErr("bad_request")
	}
	otherTree, err := NewTree(source.Bytes, true)
	if err != nil {
		return err
	}
	other := &editor{engine: ed.engine, data: ed.data, session: ed.session, slot: source, tree: otherTree, inv: NewInventory(otherTree, ed.data)}
	mineOrder, mine, err := ed.updatesMissionStates()
	if err != nil {
		return err
	}
	_ = mineOrder
	theirsOrder, _, err := other.updatesMissionStates()
	if err != nil {
		return err
	}
	replace := false
	if rawReplace, ok := v["replace"].(bool); ok {
		replace = rawReplace
	}
	for _, m := range theirsOrder {
		before, exists := mine[m.ID]
		if !exists {
			continue
		}
		if !replace && (before != "not_started" || m.Status == "not_started") {
			continue
		}
		if replace && m.Status == "not_started" && before != "done" {
			continue
		}
		next := "active"
		if m.Status == "done" {
			next = "done"
		}
		if err := ed.updatesMissionState(m.ID, next); err != nil {
			return err
		}
	}
	myFlowOrder, myFlow, err := ed.updatesMissionFlows()
	if err != nil {
		return err
	}
	_ = myFlowOrder
	otherFlowOrder, _, err := other.updatesMissionFlows()
	if err != nil {
		return err
	}
	for _, flow := range otherFlowOrder {
		current, exists := myFlow[flow.ID]
		if !exists || current == flow.State {
			continue
		}
		if !(replace || current == 0) {
			continue
		}
		if flow.State != 0 && flow.State != 2 && flow.State != 6 && flow.State != 15 {
			continue
		}
		if err := ed.updatesFlowState(flow.ID, flow.State, nil); err != nil {
			return err
		}
	}
	return nil
}

// ---------- trophies / unlocks / housekeeping ----------

func (ed *editor) updatesTrophyProgress(v map[string]any) error {
	d := ed.data
	key := dartInterp(v["key"])
	specRaw, has := d.Map("trophies", "BY_KEY")[key]
	if !has || specRaw == nil {
		return newErr("bad_request")
	}
	spec, ok := specRaw.([]any)
	if !ok {
		return errUpdatesTypeError
	}
	var how []any
	if len(spec) > 4 {
		if list, ok := spec[4].([]any); ok {
			how = list
		} else if spec[4] != nil {
			return errUpdatesTypeError
		}
	}
	if how == nil {
		return newErr("bad_request")
	}
	if len(how) == 0 {
		return errUpdatesStateError
	}
	switch dartInterp(how[0]) {
	case "fog":
		return ed.applyReveal(v, true)
	case "strength":
		for _, name := range []string{"Jason", "Lucia"} {
			if err := ed.setCondition(name, "strength_level", 4, true, false); err != nil {
				return err
			}
		}
		return nil
	case "line":
		if len(how) < 2 {
			return errUpdatesStateError
		}
		report, err := ed.updatesCompletionReport()
		if err != nil {
			return err
		}
		wantKey := dartInterp(how[1])
		var row map[string]any
		count := 0
		for _, candidate := range report {
			if toString(candidate["key"]) == wantKey {
				row = candidate
				count++
			}
		}
		if count != 1 {
			return errUpdatesStateError
		}
		target := any(nil)
		if len(how) > 2 {
			target = how[2]
		}
		if target == nil {
			target = row["target"]
		}
		if value, ok := updatesNumberValue(row["value"]); ok {
			if targetNum, ok := updatesNumberValue(target); ok && value >= targetNum {
				return nil
			}
		}
		return ed.updatesSetProgress(wantKey, target)
	default:
		return nil
	}
}

type updatesUnlockFix struct {
	block   uint32
	changes map[int]int64
}

func (ed *editor) updatesLegacyUnlockFixes() ([]updatesUnlockFix, error) {
	if ed.slot == nil || ed.slot.Original == nil {
		return nil, nil
	}
	original, err := NewTree(ed.slot.Original, true)
	if err != nil {
		return nil, newErr("layout_changed")
	}
	known := map[uint32]bool{}
	for _, name := range append(append([]any{}, ed.data.List("catalog_data", "UNLOCKS")...), ed.data.List("catalog_data", "GARAGES")...) {
		if text, ok := name.(string); ok {
			known[hashName(text)] = true
		}
	}
	var fixes []updatesUnlockFix
	for _, block := range []uint32{updatesFlowBlockA, updatesFlowBlockB} {
		if !ed.tree.Has(block) || !original.Has(block) {
			return nil, nil
		}
		before, err := original.Payload(block)
		if err != nil {
			return nil, err
		}
		after, err := ed.updatesPayload(block)
		if err != nil {
			return nil, err
		}
		oldIDs, _, err := updatesColumnSlot(before, updatesFlowIDsColumn, false)
		if err != nil {
			return nil, err
		}
		newIDs, _, err := updatesColumnSlot(after, updatesFlowIDsColumn, false)
		if err != nil {
			return nil, err
		}
		oldStates, _, err := updatesColumnSlot(before, updatesFlowStatesColumn, false)
		if err != nil {
			return nil, err
		}
		newStates, _, err := updatesColumnSlot(after, updatesFlowStatesColumn, false)
		if err != nil {
			return nil, err
		}
		if len(oldIDs) != len(newIDs) || len(oldIDs) != len(oldStates) || len(newIDs) != len(newStates) {
			return nil, nil
		}
		changes := map[int]int64{}
		for i := range oldIDs {
			if !pythonEqual(oldIDs[i], newIDs[i]) {
				return nil, nil
			}
			idValue, ok := updatesStrictInt(oldIDs[i])
			if !ok {
				return nil, errUpdatesTypeError
			}
			if known[toUint32(idValue)] {
				continue
			}
			oldState, okOld := updatesStrictInt(oldStates[i])
			newState, okNew := updatesStrictInt(newStates[i])
			if !okOld || !okNew || newState != (oldState|2) {
				return nil, nil
			}
			if oldState != newState {
				changes[i] = oldState
			}
		}
		if len(changes) > 0 {
			fixes = append(fixes, updatesUnlockFix{block: block, changes: changes})
		}
	}
	return fixes, nil
}

func (ed *editor) updatesRepairUnlockPreset() error {
	fixes, err := ed.updatesLegacyUnlockFixes()
	if err != nil {
		return err
	}
	if len(fixes) == 0 {
		return newErr("no_changes")
	}
	for _, fix := range fixes {
		root, err := ed.updatesPayload(fix.block)
		if err != nil {
			return err
		}
		states, store, err := updatesColumnSlot(root, updatesFlowStatesColumn, false)
		if err != nil {
			return err
		}
		next := append([]any{}, states...)
		for index, value := range fix.changes {
			if index < 0 || index >= len(next) {
				return newErr("layout_changed")
			}
			next[index] = value
		}
		store(next)
	}
	return nil
}

func (ed *editor) updatesUnlockClothing() error {
	d := ed.data
	names := d.Map("outfits", "CHARACTERS")
	garments := d.Map("garment_unlock_data", "GARMENTS")
	available := false
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	for groupIndex := range groups {
		group, ok := groups[groupIndex].(map[string]any)
		if !ok {
			return errUpdatesTypeError
		}
		owner, ok := updatesStrictInt(group[ownerCol])
		if !ok {
			return errUpdatesTypeError
		}
		who, ok := characterName(owner)
		if !ok {
			continue
		}
		rawGarments, has := garments[who]
		if !has {
			continue
		}
		garmentList, ok := rawGarments.([]any)
		if !ok {
			continue
		}
		records, err := ed.inv.records()
		if err != nil {
			return err
		}
		var groupRecords []InvRecord
		for _, record := range records {
			if record.Group == int64(groupIndex) {
				groupRecords = append(groupRecords, record)
			}
		}
		var wardrobes []InvRecord
		owned := map[uint32]bool{}
		for _, record := range groupRecords {
			owned[record.Item] = true
			if record.Item == hashName("wardrobe") {
				wardrobes = append(wardrobes, record)
			}
		}
		if len(wardrobes) != 1 {
			continue
		}
		available = true
		var missing [][]any
		for _, raw := range garmentList {
			pair, ok := raw.([]any)
			if !ok || len(pair) < 2 {
				return errUpdatesTypeError
			}
			item, ok := asInt(pair[0])
			if !ok {
				return errUpdatesTypeError
			}
			if !owned[toUint32(item)] {
				missing = append(missing, pair)
			}
		}
		if len(groupRecords)+len(missing) > 4095 {
			return newErr("bad_value", "衣柜空间不足 / Wardrobe capacity exceeded")
		}
		if len(missing) == 0 {
			continue
		}
		nodes := make([]map[string]any, 0, len(missing))
		for _, pair := range missing {
			item, ok1 := asInt(pair[0])
			slot, ok2 := asInt(pair[1])
			if !ok1 || !ok2 {
				return errUpdatesTypeError
			}
			nodes = append(nodes, map[string]any{
				"table": inventoryTables[3],
				"item":  item,
				"slot":  slot,
				"qty":   int64(1),
				"flag":  false,
				"extra": map[string]any{"$0x9dac6294": int64(0)},
			})
		}
		if err := ed.inv.insert(int64(groupIndex), wardrobes[0].UID, nodes); err != nil {
			return err
		}
	}
	if !available || len(names) == 0 {
		return newErr("layout_changed")
	}
	return nil
}

func (ed *editor) updatesWearVest(char uint32) error {
	d := ed.data
	who, _ := d.Map("outfits", "CHARACTERS")[idKey(char)].(string)
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	var candidates []InvRecord
	for _, record := range records {
		if record.Table != inventoryTables[3] || record.Slot != hashName("slotid_wardrobe_armor_torso") {
			continue
		}
		group, ok := groups[record.Group].(map[string]any)
		if !ok {
			return errUpdatesTypeError
		}
		owner, ok := updatesStrictInt(group[ownerCol])
		if !ok {
			return errUpdatesTypeError
		}
		name, ok := characterName(owner)
		if ok && name == who {
			candidates = append(candidates, record)
		}
	}
	if len(candidates) != 1 {
		return newErr("layout_changed")
	}
	vest := candidates[0]
	ownerEntry, err := ed.wardrobeCharacter(char)
	if err != nil {
		return err
	}
	wornRaw, has := ownerEntry["$0x6a7e136d"]
	wornMap, ok := wornRaw.(map[string]any)
	if !has || !ok {
		return newErr("layout_changed")
	}
	oid, err := updatesRefID(wornMap)
	if err != nil {
		return err
	}
	outfit, err := ed.outfit(char, oid)
	if err != nil {
		return err
	}
	pieces, err := updatesListField(outfit, piecesColumn)
	if err != nil {
		return err
	}
	vestGroup, ok := groups[vest.Group].(map[string]any)
	if !ok {
		return errUpdatesTypeError
	}
	flags, _, err := updatesColumnSlot(vestGroup[vest.Table], flagCol, false)
	if err != nil {
		return err
	}
	if vest.Index < 0 || vest.Index >= len(flags) {
		return newErr("layout_changed")
	}
	flags[vest.Index] = true
	hasVest := false
	ids := make([]uint32, 0, len(pieces)+1)
	types := map[uint32]uint32{}
	for _, raw := range pieces {
		piece, ok := raw.(map[string]any)
		if !ok {
			return errUpdatesStateError
		}
		item, err := updatesRefIDAt(piece, pieceItemColumn)
		if err != nil {
			return err
		}
		kind, err := updatesRefIDAt(piece, pieceTypeColumn)
		if err != nil {
			return err
		}
		ids = append(ids, item)
		types[item] = kind
		if item == vest.Item {
			hasVest = true
		}
	}
	if !hasVest {
		ids = append(ids, vest.Item)
		types[vest.Item] = 0x44e21c90
		if err := ed.setOutfit(char, oid, ids, types); err != nil {
			return err
		}
	}
	fields, err := ed.conditionFields()
	if err != nil {
		return err
	}
	for _, field := range fields {
		if field.Character != who || field.Key != "armor" {
			continue
		}
		value, ok := updatesNumberValue(field.Value)
		if !ok || value != 0 {
			break
		}
		max, ok := updatesNumberValue(field.Max)
		if !ok {
			break
		}
		limit := math.Min(max, 150)
		// Dart passes a double here; setCondition rejects it when the stored
		// armor value is an int, exactly like the legacy sidecar.
		if err := ed.setCondition(who, "armor", limit, false, false); err != nil {
			return err
		}
		break
	}
	return nil
}

func (ed *editor) updatesRainyCash() ([]InvRecord, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	cashItem := hashName("currency_cash")
	boxItem := uint32(0x809f0363)
	storageItem := hashName("property_storage")
	var result []InvRecord
	for _, record := range records {
		if record.Item != cashItem {
			continue
		}
		parents, _, err := updatesColumnSlot(groups[record.Group], parentList, false)
		if err != nil {
			return nil, err
		}
		if record.Parent < 0 || record.Parent >= int64(len(parents)) {
			continue
		}
		parentUID, ok := asInt(parents[record.Parent])
		if !ok {
			continue
		}
		var boxes []InvRecord
		for _, p := range records {
			if p.Group == record.Group && p.UID == parentUID && p.Item == boxItem {
				boxes = append(boxes, p)
			}
		}
		if len(boxes) != 1 {
			continue
		}
		box := boxes[0]
		if box.Parent < 0 || box.Parent >= int64(len(parents)) {
			continue
		}
		boxParentUID, ok := asInt(parents[box.Parent])
		if !ok {
			continue
		}
		found := false
		for _, p := range records {
			if p.Group == record.Group && p.UID == boxParentUID && p.Item == storageItem {
				found = true
				break
			}
		}
		if found {
			result = append(result, record)
		}
	}
	return result, nil
}

func (ed *editor) updatesRainyFund(v map[string]any) error {
	candidates, err := ed.updatesRainyCash()
	if err != nil {
		return err
	}
	if len(candidates) != 1 {
		return errUpdatesStateError
	}
	value, err := intField(v, "value", nil, nil)
	if err != nil {
		return err
	}
	if value < 0 || value > 1000000 {
		return newErr("bad_value")
	}
	return ed.inv.setAmount(candidates[0], value)
}
