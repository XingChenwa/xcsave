package xcengine

import (
	"strconv"
	"strings"
)

// Update sections: bank, phone, missions, trophies, house, events, garages,
// vehiclebook, upgrades.
// Ported from legacy-src/lib/src/game_updates.dart.

const (
	updatesBankBlock        uint32 = 0x6296c122
	updatesPhoneBlock       uint32 = 0xd78473bf
	updatesMissionBlock     uint32 = 0x940e954d
	updatesEventBlock       uint32 = 0x557e6aef
	updatesHouseBlock       uint32 = 0xbb410330
	updatesInteractionBlock uint32 = 0xd7bab5ff
	updatesSeiBlock         uint32 = 0xa59a2a6d
	updatesCompletionBlock  uint32 = 0x5299e475
	updatesNewsBlock        uint32 = 0x94038a79
	updatesPhysiqueBlock    uint32 = 0x46f14889
	updatesGlobalsBlock     uint32 = 0xc5c89169
	updatesDiscoverBlock    uint32 = 0xdbf71c51
	updatesPayloadBlock     uint32 = 0x7e56d644
	updatesStatsBlock       uint32 = 0x0635cbd9
	updatesFlowBlockA       uint32 = 0x6df5d2cf
	updatesFlowBlockB       uint32 = 0x7f587594
	updatesFlowIDsColumn           = "$0xc17a88eb"
	updatesFlowStatesColumn        = "$0xd681b464"
	updatesCharBlock        uint32 = 0xe528fe31
)

// Sentinel errors mirroring Dart runtime failures in _updateRows:
//   - errUpdatesTypeError  ~ TypeError (caught by view() and turned into the
//     "different data layout" note; an internal_error for actions)
//   - errUpdatesStateError ~ StateError (e.g. .single on an empty list); never
//     caught by view(), so it surfaces as internal_error.
var (
	errUpdatesTypeError  = &EngineError{Code: "updates_type_error"}
	errUpdatesStateError = &EngineError{Code: "updates_state_error"}
)

func updatesTypeErrorNote() map[string]any {
	return map[string]any{
		"zh": "此槽的数据结构与已验证版本不同，已停止加载该分类。",
		"en": "This slot uses a different data layout.",
	}
}

func updatesInternalError(err error) error {
	if err == errUpdatesStateError {
		return newErr("internal_error", "bad state: unexpected save data")
	}
	return newErr("internal_error", "type error: unexpected save data")
}

// updatesAt mirrors Dart's at(): a missing key, index, container or null value
// raises layout_changed.
func updatesAt(value any, path ...any) (any, error) {
	current := value
	for _, part := range path {
		switch key := part.(type) {
		case string:
			container, ok := current.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			next, has := container[key]
			if !has || next == nil {
				return nil, newErr("layout_changed")
			}
			current = next
		case int:
			list, ok := current.([]any)
			if !ok || key < 0 || key >= len(list) || list[key] == nil {
				return nil, newErr("layout_changed")
			}
			current = list[key]
		default:
			return nil, newErr("layout_changed")
		}
	}
	return current, nil
}

func (ed *editor) updatesBlock(id uint32) (any, error) {
	return ed.tree.Block(id)
}

func (ed *editor) updatesPayload(id uint32) (any, error) {
	block, err := ed.updatesBlock(id)
	if err != nil {
		return nil, err
	}
	return updatesAt(block, "$0x7a47cb05", saveKey(id))
}

func (ed *editor) updatesInner(id uint32) (any, error) {
	block, err := ed.updatesBlock(id)
	if err != nil {
		return nil, err
	}
	return updatesAt(block, "$0x24d043f2", saveKey(id), "$0x45a134ec")
}

// updatesRefID mirrors _refId but reports Dart's FormatException as
// internal_error instead of layout_changed.
func updatesRefID(value any) (uint32, error) {
	switch v := value.(type) {
	case int64:
		return toUint32(v), nil
	case int:
		return toUint32(int64(v)), nil
	case uint64:
		return uint32(v), nil
	case map[string]any:
		return updatesRefID(v["$data"])
	case string:
		text := strings.TrimPrefix(v, "0x")
		n, err := strconv.ParseUint(text, 16, 64)
		if err != nil {
			return 0, newErr("internal_error", "FormatException: invalid hash")
		}
		return uint32(n), nil
	default:
		return 0, newErr("internal_error", "FormatException: invalid hash")
	}
}

// updatesMapField returns the map at key, reporting a Dart TypeError when the
// value is missing or has a different type (used for `as Map`/`as List`).
func updatesMapField(container any, key string) (map[string]any, error) {
	m, ok := container.(map[string]any)
	if !ok {
		return nil, errUpdatesStateError
	}
	value, has := m[key]
	if !has || value == nil {
		return nil, errUpdatesTypeError
	}
	out, ok := value.(map[string]any)
	if !ok {
		return nil, errUpdatesTypeError
	}
	return out, nil
}

// updatesListField ports `x[key] as List`.
func updatesListField(container any, key string) ([]any, error) {
	m, ok := container.(map[string]any)
	if !ok {
		return nil, errUpdatesStateError
	}
	value, has := m[key]
	if !has || value == nil {
		return nil, errUpdatesTypeError
	}
	out, ok := value.([]any)
	if !ok {
		return nil, errUpdatesTypeError
	}
	return out, nil
}

// updatesColumnSlot ports Dart's column(): it returns the list stored at key
// (directly or under {"$data": [...]}) together with a setter that writes an
// updated list back into the same wrapper. Missing keys and non-list values
// raise layout_changed; a non-list $data raises TypeError.
func updatesColumnSlot(container any, key string, create bool) ([]any, func([]any), error) {
	m, ok := container.(map[string]any)
	if !ok {
		return nil, nil, errUpdatesStateError
	}
	value, has := m[key]
	if !has || value == nil {
		return nil, nil, newErr("layout_changed")
	}
	if list, ok := value.([]any); ok {
		return list, func(next []any) { m[key] = next }, nil
	}
	if wrapper, ok := value.(map[string]any); ok {
		data, hasData := wrapper["$data"]
		if hasData && data != nil {
			list, ok := data.([]any)
			if !ok {
				return nil, nil, errUpdatesTypeError
			}
			return list, func(next []any) { wrapper["$data"] = next }, nil
		}
		if create {
			list := []any{}
			wrapper["$data"] = list
			return list, func(next []any) { wrapper["$data"] = next }, nil
		}
		return []any{}, func([]any) {}, nil
	}
	return nil, nil, newErr("layout_changed")
}

// updatesOptionalRefID ports `_refId(x[key] ?? 0)`.
func updatesOptionalRefID(container any, key string) (uint32, error) {
	m, ok := container.(map[string]any)
	if !ok {
		return 0, errUpdatesStateError
	}
	value, has := m[key]
	if !has || value == nil {
		return 0, nil
	}
	return updatesRefID(value)
}

// updatesRefIDAt ports `_refId(x[key])` without a null fallback.
func updatesRefIDAt(container any, key string) (uint32, error) {
	m, ok := container.(map[string]any)
	if !ok {
		return 0, errUpdatesStateError
	}
	value, has := m[key]
	if !has {
		value = nil
	}
	return updatesRefID(value)
}

// dartInterp formats a value like Dart string interpolation.
func dartInterp(value any) string {
	switch x := value.(type) {
	case nil:
		return "null"
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return formatDartDouble(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return toString(value)
	}
}

// updatesTextLabel ports _textLabel.
func (ed *editor) updatesTextLabel(id uint32) string {
	if text, ok := ed.data.Map("names", "GAME_TEXT")[idKey(id)].(string); ok {
		return text
	}
	for _, key := range []string{"BANK_LEDGER", "LABELS", "TEXT"} {
		if labels, ok := ed.data.Value("text_labels_data", key).(map[string]any); ok {
			if text, ok := labels[idKey(id)].(string); ok {
				return text
			}
		}
	}
	return ed.data.Name(id)
}

func updatesLedgerKey(kind string) string {
	if kind == "checking" {
		return "$0x1e1e8a08"
	}
	return "$0xf4a14422"
}

// updatesLedger returns the inner ledger list for kind. Dart does
// `_inner(0x6296c122)[key] as List`, so a missing key or non-list value is a
// TypeError.
func (ed *editor) updatesLedger(kind string) ([]any, error) {
	inner, err := ed.updatesInner(updatesBankBlock)
	if err != nil {
		return nil, err
	}
	return updatesListField(inner, updatesLedgerKey(kind))
}

// updatesBankLedgerEntries returns the nonzero-timestamp entries sorted by
// timestamp descending.
func updatesBankLedgerEntries(rows []any) ([]any, error) {
	type entry struct {
		row any
		ts  int64
	}
	var entries []entry
	for _, raw := range rows {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		rawTS, has := m["$0x9d8e7980"]
		ts, isInt := updatesStrictInt(rawTS)
		if !has || !isInt || ts == 0 {
			continue
		}
		entries = append(entries, entry{row: raw, ts: ts})
	}
	sortEntries := func(list []entry) {
		// Stable insertion sort keeps equal timestamps in file order.
		for i := 1; i < len(list); i++ {
			for j := i; j > 0 && list[j].ts > list[j-1].ts; j-- {
				list[j], list[j-1] = list[j-1], list[j]
			}
		}
	}
	sortEntries(entries)
	sorted := make([]any, len(entries))
	for i, e := range entries {
		sorted[i] = e.row
	}
	return sorted, nil
}

func (ed *editor) updatesBankRows() ([]map[string]any, error) {
	d := ed.data
	rows := []map[string]any{}
	labels := d.List("text_labels_data", "BANK_LEDGER")
	choices := make([]any, 0, len(labels))
	for _, raw := range labels {
		id, ok := asInt(raw)
		if !ok {
			return nil, errUpdatesStateError
		}
		choices = append(choices, map[string]any{
			"value": id,
			"label": ed.updatesTextLabel(toUint32(id)),
		})
	}
	defaultLabel := any(int64(0))
	if len(labels) > 0 {
		defaultLabel = labels[0]
	}
	for _, kind := range []string{"checking", "savings"} {
		ledger, err := ed.updatesLedger(kind)
		if err != nil {
			return nil, err
		}
		entries, err := updatesBankLedgerEntries(ledger)
		if err != nil {
			return nil, err
		}
		title := d.translated("活期账户", "checking")
		if kind != "checking" {
			title = d.translated("储蓄账户", "savings")
		}
		trimValue := int64(len(entries))
		if trimValue > 100 {
			trimValue = 100
		}
		trimMax := int64(len(entries))
		if trimMax < 1 {
			trimMax = 1
		}
		rows = append(rows, d.row(title,
			d.translated("新增流水会同步实际余额", "New entries also update the account balance"),
			rowOptions{
				category:    kind,
				hasCategory: true,
				actions: []map[string]any{
					d.action("bank_add", d.translated("新增流水", "Add transaction"), map[string]any{"kind": kind},
						[]map[string]any{
							d.editField("label", d.translated("摘要", "Memo"), defaultLabel, d.withChoices(choices)),
							d.editField("value", d.translated("金额，支出填负数", "Amount; negative for withdrawal"), int64(1),
								withRange(int64(-0x80000000), int64(0x7fffffff))),
						}, true),
					d.action("bank_trim", d.translated("保留最新流水", "Keep recent entries"), map[string]any{"kind": kind},
						[]map[string]any{
							d.editField("value", d.translated("条数", "Entries"), trimValue,
								withRange(int64(1), trimMax)),
						}, true),
				},
			}))
		for _, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				return nil, errUpdatesStateError
			}
			first, err := updatesOptionalRefID(entry, "$0xd876c338")
			if err != nil {
				return nil, err
			}
			label := first
			if label == 0 {
				label, err = updatesOptionalRefID(entry, "$0x37f7ebed")
				if err != nil {
					return nil, err
				}
			}
			amount := entry["$0xa662d8be"]
			balance := entry["$0x818f6f6d"]
			timestamp := entry["$0x9d8e7980"]
			actions := []map[string]any{
				d.action("bank_amount", d.translated("调整流水金额", "Edit amount"),
					map[string]any{"kind": kind, "entry": timestamp},
					[]map[string]any{
						d.editField("value", d.translated("金额", "Amount"), amount,
							withRange(int64(-0x80000000), int64(0x7fffffff))),
					}, true),
			}
			if label != 0 {
				actions = append(actions, d.action("bank_label", d.translated("修改摘要", "Edit memo"),
					map[string]any{"kind": kind, "entry": timestamp},
					[]map[string]any{
						d.editField("value", d.translated("摘要", "Memo"), int64(label), d.withChoices(choices)),
					}, true))
			}
			rows = append(rows, d.row(ed.updatesTextLabel(label),
				dartInterp(amount)+" · 余额 "+dartInterp(balance),
				rowOptions{category: kind, hasCategory: true, actions: actions}))
		}
	}
	return rows, nil
}

func (ed *editor) updatesPhoneTexts() (map[string]any, []string) {
	texts := ed.data.Map("phone_text_data", "TEXT")
	keys, ok := ed.updatesOrderedKeys("game_data.json.gz", "constants", "phone_text_data", "TEXT")
	if !ok {
		return texts, sortedKeys(texts)
	}
	return texts, keys
}

func (ed *editor) updatesPhoneChoices() ([]any, error) {
	texts, keys := ed.updatesPhoneTexts()
	choices := make([]any, 0, len(keys))
	for _, key := range keys {
		value, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return nil, newErr("internal_error", "FormatException: invalid phone text id")
		}
		label := texts[key]
		if label == nil {
			continue
		}
		choices = append(choices, map[string]any{"value": value, "label": label})
	}
	return choices, nil
}

func (ed *editor) updatesPhoneRows() ([]map[string]any, error) {
	d := ed.data
	inner, err := ed.updatesInner(updatesPhoneBlock)
	if err != nil {
		return nil, err
	}
	table, err := updatesListField(inner, "$0x2c453141")
	if err != nil {
		return nil, err
	}
	texts, _ := ed.updatesPhoneTexts()
	choices, err := ed.updatesPhoneChoices()
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for i, raw := range table {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		id, err := updatesOptionalRefID(entry, "$0x9525e813")
		if err != nil {
			return nil, err
		}
		if id == 0 {
			continue
		}
		var title any
		if text, ok := texts[idKey(id)].(string); ok {
			title = text
		} else {
			title = d.Name(id)
		}
		subtitle := "ID " + saveKey(id) + " · " + dartInterp(entry["$0x943db143"])
		rows = append(rows, d.row(title, subtitle, rowOptions{
			literal: true,
			actions: []map[string]any{
				d.action("phone_replace", d.translated("替换短信", "Replace message"), map[string]any{"index": int64(i)},
					[]map[string]any{
						d.editField("value", d.translated("游戏已有短信", "Known message"), int64(id), d.withChoices(choices)),
					}, true),
				d.action("phone_delete", d.translated("删除这条短信", "Delete message"), map[string]any{"index": int64(i)}, nil, true),
			},
		}))
	}
	return rows, nil
}

func updatesMissionStatus(status string) string {
	switch status {
	case "done":
		return "已完成"
	case "active":
		return "进行中"
	case "known":
		return "已登记"
	case "not_started":
		return "未开始"
	}
	return status
}

type updatesMissionState struct {
	ID     int64
	Status string
}

// updatesMissionStates ports _missionStates: one entry per mission in data
// order plus the lookup map used by mission_import.
func (ed *editor) updatesMissionStates() ([]updatesMissionState, map[int64]string, error) {
	tracker, err := ed.updatesPayload(updatesMissionBlock)
	if err != nil {
		return nil, nil, err
	}
	trackerMap, ok := tracker.(map[string]any)
	if !ok {
		return nil, nil, errUpdatesStateError
	}
	records, err := updatesListField(trackerMap, "$0xe7c7e525")
	if err != nil {
		return nil, nil, err
	}
	knownList, err := updatesListField(trackerMap, "$0x78807d00")
	if err != nil {
		return nil, nil, err
	}
	activeList, err := updatesListField(trackerMap, "$0x84a65919")
	if err != nil {
		return nil, nil, err
	}
	known := map[uint32]bool{}
	for _, raw := range knownList {
		id, err := updatesRefID(raw)
		if err != nil {
			return nil, nil, err
		}
		known[id] = true
	}
	active := map[uint32]bool{}
	for _, raw := range activeList {
		id, err := updatesRefID(raw)
		if err != nil {
			return nil, nil, err
		}
		active[id] = true
	}
	var order []updatesMissionState
	lookup := map[int64]string{}
	for _, rawSpec := range ed.data.List("mission_list_data", "MISSIONS") {
		spec, ok := rawSpec.([]any)
		if !ok || len(spec) < 4 {
			return nil, nil, errUpdatesStateError
		}
		id, ok := asInt(spec[3])
		if !ok {
			return nil, nil, errUpdatesStateError
		}
		var matches []map[string]any
		for _, rawRecord := range records {
			record, ok := rawRecord.(map[string]any)
			if !ok {
				return nil, nil, errUpdatesStateError
			}
			ref, err := updatesRefIDAt(record, "$0xacec22be")
			if err != nil {
				return nil, nil, err
			}
			if int64(ref) == id {
				matches = append(matches, record)
			}
		}
		if len(matches) > 1 {
			return nil, nil, newErr("layout_changed")
		}
		bits := int64(0)
		if len(matches) == 1 {
			if rawBits, has := matches[0]["$0x56df0684"]; has && rawBits != nil {
				parsed, ok := updatesStrictInt(rawBits)
				if !ok {
					return nil, nil, errUpdatesTypeError
				}
				bits = parsed
			}
		}
		var status string
		switch {
		case bits&0x80 != 0:
			status = "done"
		case active[toUint32(id)]:
			status = "active"
		case known[toUint32(id)] || len(matches) > 0:
			status = "known"
		default:
			status = "not_started"
		}
		order = append(order, updatesMissionState{ID: id, Status: status})
		lookup[id] = status
	}
	return order, lookup, nil
}

func (ed *editor) updatesViewMissionRows() ([]map[string]any, error) {
	d := ed.data
	tracker, err := ed.updatesPayload(updatesMissionBlock)
	if err != nil {
		return nil, err
	}
	trackerMap, ok := tracker.(map[string]any)
	if !ok {
		return nil, errUpdatesStateError
	}
	records, err := updatesListField(trackerMap, "$0xe7c7e525")
	if err != nil {
		return nil, err
	}
	knownList, err := updatesListField(trackerMap, "$0x78807d00")
	if err != nil {
		return nil, err
	}
	activeList, err := updatesListField(trackerMap, "$0x84a65919")
	if err != nil {
		return nil, err
	}
	known := map[uint32]bool{}
	for _, raw := range knownList {
		id, err := updatesRefID(raw)
		if err != nil {
			return nil, err
		}
		known[id] = true
	}
	active := map[uint32]bool{}
	for _, raw := range activeList {
		id, err := updatesRefID(raw)
		if err != nil {
			return nil, err
		}
		active[id] = true
	}
	rows := []map[string]any{}
	if len(ed.session.Slots) > 1 {
		var sources []any
		var firstSource string
		for _, slot := range ed.session.Slots {
			if slot.Name == ed.slot.Name {
				continue
			}
			if firstSource == "" {
				firstSource = slot.Name
			}
			sources = append(sources, map[string]any{"value": slot.Name, "label": SafeLeaf(slot.Name)})
		}
		rows = append(rows, d.row(
			d.translated("跨槽任务导入", "Import mission progress"),
			d.translated("默认只补入当前存档尚未开始的任务", "By default, only fills missions not started in this slot"),
			rowOptions{actions: []map[string]any{
				d.action("mission_import", d.translated("暂存任务导入", "Stage mission import"), nil,
					[]map[string]any{
						d.editField("source", d.translated("来源槽位", "Source slot"), firstSource, d.withChoices(sources)),
						d.editField("replace", d.translated("覆盖已有任务状态", "Replace existing mission states"), false),
					}, true),
			}},
		))
	}
	for _, rawSpec := range d.List("mission_list_data", "MISSIONS") {
		spec, ok := rawSpec.([]any)
		if !ok || len(spec) < 4 {
			return nil, errUpdatesStateError
		}
		id, ok := asInt(spec[3])
		if !ok {
			return nil, errUpdatesStateError
		}
		var rec map[string]any
		for _, rawRecord := range records {
			record, ok := rawRecord.(map[string]any)
			if !ok {
				return nil, errUpdatesStateError
			}
			ref, err := updatesRefIDAt(record, "$0xacec22be")
			if err != nil {
				return nil, err
			}
			if int64(ref) == id {
				rec = record
				break
			}
		}
		bits := int64(0)
		if rec != nil {
			if rawBits, has := rec["$0x56df0684"]; has && rawBits != nil {
				parsed, ok := updatesStrictInt(rawBits)
				if !ok {
					return nil, errUpdatesTypeError
				}
				bits = parsed
			}
		}
		status := "not_started"
		switch {
		case bits&0x80 != 0:
			status = "done"
		case active[toUint32(id)]:
			status = "active"
		case known[toUint32(id)]:
			status = "known"
		}
		fieldValue := "active"
		if status == "done" {
			fieldValue = "done"
		}
		rows = append(rows, d.row(spec[2], d.translated(
			"第 "+dartInterp(spec[0])+" 章 · "+updatesMissionStatus(status),
			"Chapter "+dartInterp(spec[0])+" · "+status,
		), rowOptions{
			category:    dartInterp(spec[0]),
			hasCategory: true,
			actions: []map[string]any{
				d.action("mission_state", d.translated("调整任务状态", "Set mission state"), map[string]any{"id": id},
					[]map[string]any{
						d.editField("value", d.translated("状态", "State"), fieldValue, d.withChoices([]any{
							map[string]any{"value": "done", "label": d.translated("已完成", "Done")},
							map[string]any{"value": "active", "label": d.translated("进行中", "Active")},
						})),
					}, true),
			},
		}))
	}
	flows := d.Map("mission_list_data", "FLOW_UNLOCKS")
	flowKeys := ed.updatesOrderedMapKeys("game_data.json.gz", []string{"constants", "mission_list_data", "FLOW_UNLOCKS"}, flows)
	for _, key := range flowKeys {
		h, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			return nil, newErr("internal_error", "FormatException: invalid flow id")
		}
		flowName := flows[key]
		for _, block := range []uint32{updatesFlowBlockA, updatesFlowBlockB} {
			root, err := ed.updatesPayload(block)
			if err != nil {
				return nil, err
			}
			ids, err := column(root, updatesFlowIDsColumn)
			if err != nil {
				return nil, err
			}
			states, err := column(root, updatesFlowStatesColumn)
			if err != nil {
				return nil, err
			}
			index := -1
			for i, raw := range ids {
				ref, refErr := updatesRefID(raw)
				if refErr != nil {
					return nil, refErr
				}
				if int64(ref) == h {
					index = i
					break
				}
			}
			if index < 0 {
				continue
			}
			if index >= len(states) {
				return nil, errUpdatesStateError
			}
			state := states[index]
			rows = append(rows, d.row(flowName, dartInterp(state), rowOptions{
				category:    "任务流程",
				hasCategory: true,
				actions: []map[string]any{
					d.action("mission_flow", d.translated("设置流程状态", "Set flow state"), map[string]any{"id": h},
						[]map[string]any{
							d.editField("value", d.translated("状态", "State"), state, d.withChoices([]any{
								map[string]any{"value": int64(0), "label": "0"},
								map[string]any{"value": int64(2), "label": "2"},
								map[string]any{"value": int64(6), "label": "6"},
								map[string]any{"value": int64(15), "label": "15"},
							})),
						}, true),
				},
			}))
		}
	}
	return rows, nil
}

func (ed *editor) updatesViewTrophies() ([]map[string]any, error) {
	d := ed.data
	report, err := ed.updatesCompletionReport()
	if err != nil {
		return nil, err
	}
	completion := map[string]map[string]any{}
	for _, row := range report {
		completion[toString(row["key"])] = row
	}
	rows := []map[string]any{}
	for _, raw := range d.List("trophies", "TROPHIES") {
		spec, ok := raw.([]any)
		if !ok || len(spec) < 4 {
			return nil, errUpdatesStateError
		}
		var how []any
		if len(spec) > 4 {
			if list, ok := spec[4].([]any); ok {
				how = list
			} else if spec[4] != nil {
				return nil, errUpdatesTypeError
			}
		}
		var progress map[string]any
		if len(how) > 0 && how[0] == "line" && len(how) > 1 {
			progress = completion[dartInterp(how[1])]
		}
		subtitle := dartInterp(spec[3])
		if progress != nil {
			target := any(nil)
			if len(how) > 2 {
				target = how[2]
			}
			if target == nil {
				target = progress["target"]
			}
			subtitle += " · " + dartInterp(progress["value"]) + " / " + dartInterp(target)
		}
		var actions []map[string]any
		if how != nil {
			actions = []map[string]any{
				d.action("trophy_progress", d.translated("补齐存档内进度", "Complete save progress"),
					map[string]any{"key": spec[0]}, nil, true),
			}
		}
		rows = append(rows, d.row(spec[1], subtitle, rowOptions{
			category:    dartInterp(spec[2]),
			hasCategory: true,
			actions:     actions,
		}))
	}
	info := d.row(
		d.translated("奖杯说明", "Trophy information"),
		d.translated("这里只修改存档中的对应进度；PSN 奖杯仍由主机与游戏判定。",
			"Only save progress is edited; the game and console determine PSN trophies."),
		rowOptions{},
	)
	return append([]map[string]any{info}, rows...), nil
}

func (ed *editor) updatesViewEvents() ([]map[string]any, error) {
	d := ed.data
	inner, err := ed.updatesInner(updatesEventBlock)
	if err != nil {
		return nil, err
	}
	records, err := updatesListField(inner, "$0x480afae2")
	if err != nil {
		return nil, err
	}
	var hit map[string]any
	for _, raw := range records {
		record, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		ref, err := updatesOptionalRefID(record, "$0x08a36043")
		if err != nil {
			return nil, err
		}
		if ref == 0x5f5eeb7e {
			hit = record
			break
		}
	}
	var subtitle any
	var actions []map[string]any
	if hit == nil {
		subtitle = d.translated("此存档尚未登记活动", "Event not registered")
	} else {
		subtitle = d.translated("公告状态："+dartInterp(hit["$0x56350faf"]), "Post state: "+dartInterp(hit["$0x56350faf"]))
		actions = []map[string]any{
			d.action("event_reoffer", d.translated("重新提供活动", "Re-offer event"), nil, nil, true),
		}
	}
	return []map[string]any{
		d.row("1010 × Grotti 联名活动", subtitle, rowOptions{actions: actions}),
	}, nil
}

func (ed *editor) updatesViewHouse() ([]map[string]any, error) {
	d := ed.data
	inner, err := ed.updatesInner(updatesHouseBlock)
	if err != nil {
		return nil, err
	}
	entries, err := updatesListField(inner, "$0x17c865dc")
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, raw := range entries {
		entry, ok := raw.(map[string]any)
		if !ok {
			return nil, errUpdatesStateError
		}
		id, err := updatesRefIDAt(entry, "$0x4fadc447")
		if err != nil {
			return nil, err
		}
		done, _ := entry["$0x6b5e08c1"].(bool)
		subtitle := d.translated("未完成", "Not completed")
		if done {
			subtitle = d.translated("已完成", "Done")
		}
		rows = append(rows, d.row(ed.updatesTextLabel(id), subtitle, rowOptions{}))
	}
	rows = append(rows, d.row(
		d.translated("房屋修缮预设", "House repair preset"),
		d.translated("同步修缮任务、互动、新闻与任务记录", "Synchronize repair tasks, interactions, news and records"),
		rowOptions{actions: []map[string]any{
			d.action("house_complete", d.translated("完成全部修缮", "Complete repairs"), nil, nil, true),
		}},
	))
	return rows, nil
}

func (ed *editor) viewUpdates(section string, query map[string]string) ([]map[string]any, []map[string]any, error) {
	var rows []map[string]any
	var err error
	switch section {
	case "bank":
		rows, err = ed.updatesBankRows()
	case "phone":
		rows, err = ed.updatesPhoneRows()
	case "missions":
		rows, err = ed.updatesViewMissionRows()
	case "trophies":
		rows, err = ed.updatesViewTrophies()
	case "house":
		rows, err = ed.updatesViewHouse()
	case "events":
		rows, err = ed.updatesViewEvents()
	case "garages":
		rows, err = ed.updatesViewGarages()
	case "vehiclebook":
		rows, err = ed.updatesViewVehicleBook()
	case "upgrades":
		rows, err = ed.updatesViewUpgrades()
	default:
		return nil, nil, newErr("bad_request")
	}
	if err == errUpdatesTypeError {
		ed.pendingNote = updatesTypeErrorNote()
		return []map[string]any{}, []map[string]any{}, nil
	}
	if err == errUpdatesStateError {
		return nil, nil, updatesInternalError(err)
	}
	if err != nil {
		return nil, nil, err
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	return rows, []map[string]any{}, nil
}
