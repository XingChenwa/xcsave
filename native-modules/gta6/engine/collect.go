package xcengine

import (
	"sort"
	"strconv"
	"strings"
)

const (
	collectiblesBlock    uint32 = 0xe4fcc5fa
	uniqueCollectTable          = "$0xbc515b02"
	infiniteCollectTable        = "$0xa474d047"
	collectIDsColumn            = "$0x2c99b768"
	collectDatesColumn          = "$0xa7cc5745"
	collectStatesColumn         = "$0xcab27d5f"
	collectKindsColumn          = "$0x69e24cfe"
)

type collectibleRow struct {
	Table    string
	Index    int
	ID       uint32
	Label    string
	Category string
	Position any
	Found    bool
	When     int64
}

func (ed *editor) collectibleRows() ([]collectibleRow, error) {
	d := ed.data
	names := d.Map("collectible_data", "COLLECTIBLES")
	root, err := ed.tree.Payload(collectiblesBlock)
	if err != nil {
		return nil, err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	var result []collectibleRow
	for _, tableKey := range []string{uniqueCollectTable, infiniteCollectTable} {
		rawTable, has := rootMap[tableKey]
		if !has {
			return nil, newErr("layout_changed")
		}
		ids, err := column(rawTable, collectIDsColumn)
		if err != nil {
			return nil, err
		}
		states, err := column(rawTable, collectStatesColumn)
		if err != nil {
			return nil, err
		}
		dates, err := column(rawTable, collectDatesColumn)
		if err != nil {
			return nil, err
		}
		if len(ids) != len(states) || len(ids) != len(dates) {
			return nil, newErr("layout_changed")
		}
		for i := range ids {
			idRaw, ok := asInt(ids[i])
			if !ok {
				return nil, newErr("layout_changed")
			}
			id := toUint32(idRaw)
			label := d.Name(id)
			category := "Other"
			var position any
			if spec, ok := names[idKey(id)].([]any); ok {
				if len(spec) > 0 && spec[0] != nil {
					label = toString(spec[0])
				}
				if len(spec) > 1 && spec[1] != nil {
					category = toString(spec[1])
				}
				if len(spec) > 3 {
					position = spec[3]
				}
			}
			state, _ := asInt(states[i])
			when, _ := asInt(dates[i])
			result = append(result, collectibleRow{
				Table:    tableKey,
				Index:    i,
				ID:       id,
				Label:    label,
				Category: category,
				Position: position,
				Found:    state == 5,
				When:     when,
			})
		}
	}
	return result, nil
}

func (ed *editor) viewCollectibles() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	entries, err := ed.collectibleRows()
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	for _, r := range entries {
		actions := []map[string]any{}
		if !r.Found {
			actions = append(actions, d.action("collect_one", d.translated("标记找到", "Mark found"), map[string]any{
				"table": r.Table,
				"index": r.Index,
				"id":    int64(r.ID),
			}, nil, true))
		}
		if _, isList := r.Position.([]any); isList {
			actions = append(actions, d.action("collectible_position", d.translated("前往坐标", "Go to position"), map[string]any{
				"id": int64(r.ID),
			}, nil, false))
		}
		rows = append(rows, d.row(
			r.Label,
			strconv.FormatBool(r.Found)+" · "+strconv.FormatInt(r.When, 10),
			rowOptions{category: r.Category, hasCategory: true, actions: actions},
		))
	}
	tools := []map[string]any{
		d.action("collect_all", d.translated("标记全部支持的收集品", "Mark supported collectibles found"), nil, nil, true),
	}
	return rows, tools, nil
}

func collectMatches(v map[string]any, row collectibleRow) bool {
	table, _ := v["table"].(string)
	index, _ := toInt64(v["index"])
	id, _ := toInt64(v["id"])
	return table == row.Table && int(index) == row.Index && toUint32(id) == row.ID
}

// collectRows marks matching collectibles found (port of GameEditor._collect).
func (ed *editor) collectRows(all bool, match func(collectibleRow) bool) error {
	d := ed.data
	definitions := d.Map("collectible_data", "COLLECTIBLES")
	hoops := d.Map("collectibles", "HOOPS")
	unresolved := map[uint32]bool{}
	for _, raw := range d.List("collectibles", "UNRESOLVED_SECONDARY") {
		if n, ok := asInt(raw); ok {
			unresolved[toUint32(n)] = true
		}
	}
	rows, err := ed.collectibleRows()
	if err != nil {
		return err
	}
	payload, err := ed.tree.Payload(collectiblesBlock)
	if err != nil {
		return err
	}
	payloadMap, ok := payload.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	dateDefault := int64(1)
	if block, err := ed.tree.Block(0xec2a7ce9); err == nil {
		path := append(append([]any{}, playerB...), "$0xebeb1c7f")
		if raw, err := at(block, path...); err == nil {
			if n, ok := asInt(raw); ok {
				dateDefault = n
			}
		}
	}
	for _, row := range rows {
		if !all && !match(row) {
			continue
		}
		rawTable, has := payloadMap[row.Table]
		if !has {
			return newErr("layout_changed")
		}
		table, ok := rawTable.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		states, err := column(table, collectStatesColumn)
		if err != nil {
			return err
		}
		dates, err := column(table, collectDatesColumn)
		if err != nil {
			return err
		}
		index := row.Index
		id := row.ID
		if index < 0 || index >= len(states) || index >= len(dates) {
			return newErr("layout_changed")
		}
		state, _ := asInt(states[index])
		if state != 0 {
			continue
		}
		if _, isHoop := hoops[idKey(id)]; isHoop {
			continue
		}
		if row.Table == infiniteCollectTable {
			kinds, err := column(table, collectKindsColumn)
			if err != nil {
				return err
			}
			if len(kinds) != len(states) {
				return newErr("layout_changed")
			}
			kind, _ := asInt(kinds[index])
			if kind == 0 {
				spec, ok := definitions[idKey(id)].([]any)
				if !ok || len(spec) < 3 || toString(spec[2]) != "cards" || unresolved[id] {
					continue
				}
				value := int64(1)
				switch id {
				case 0x398596a0, 0x4753323b, 0x62d8e946:
					value = 3
				}
				kinds[index] = value
			}
		}
		date, _ := asInt(dates[index])
		if date == 0 {
			dates[index] = dateDefault
		}
		states[index] = int64(5)
	}
	return nil
}

func (ed *editor) applyCollect(action string, v map[string]any) error {
	all := action == "collect_all"
	return ed.collectRows(all, func(row collectibleRow) bool { return collectMatches(v, row) })
}

// ---------- card sets ----------

type cardTable struct {
	table  map[string]any
	ids    []any
	states []any
	dates  []any
	kinds  []any
}

func (ed *editor) cardTable() (*cardTable, error) {
	if !ed.tree.Has(collectiblesBlock) {
		return nil, newErr("layout_changed")
	}
	payload, err := ed.tree.Payload(collectiblesBlock)
	if err != nil {
		return nil, err
	}
	rootMap, ok := payload.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	rawTable, has := rootMap[infiniteCollectTable]
	if !has {
		return nil, newErr("layout_changed")
	}
	table, ok := rawTable.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	ids, err := column(table, collectIDsColumn)
	if err != nil {
		return nil, err
	}
	states, err := column(table, collectStatesColumn)
	if err != nil {
		return nil, err
	}
	dates, err := column(table, collectDatesColumn)
	if err != nil {
		return nil, err
	}
	if len(ids) != len(states) || len(ids) != len(dates) {
		return nil, newErr("layout_changed")
	}
	ct := &cardTable{table: table, ids: ids, states: states, dates: dates}
	if kinds, err := column(table, collectKindsColumn); err == nil && len(kinds) == len(states) {
		ct.kinds = kinds
	}
	return ct, nil
}

func (ct *cardTable) indexOf(key uint32) int {
	for i, raw := range ct.ids {
		if ref, err := refID(raw); err == nil && ref == key {
			return i
		}
	}
	return -1
}

func cardEntries(ed *editor) []map[string]any {
	list := ed.data.ExtrasList("cardSetEntries")
	out := make([]map[string]any, 0, len(list))
	for _, raw := range list {
		entry, ok := raw.([]any)
		if !ok || len(entry) < 5 {
			continue
		}
		out = append(out, map[string]any{
			"key":   toString(entry[0]),
			"item":  toString(entry[1]),
			"team":  toString(entry[2]),
			"label": toString(entry[4]),
		})
	}
	return out
}

func parseHexID(text string) uint32 {
	n, _ := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 32)
	return uint32(n)
}

func (ed *editor) cardSetCounts(ct *cardTable, team string) (int, int, int) {
	found, turned, total := 0, 0, 0
	for _, entry := range cardEntries(ed) {
		if entry["team"] != team {
			continue
		}
		total++
		key := parseHexID(entry["key"].(string))
		index := ct.indexOf(key)
		if index < 0 {
			continue
		}
		state, _ := asInt(ct.states[index])
		if state >= 5 {
			found++
		}
		if state == 7 {
			turned++
		}
	}
	return found, turned, total
}

func (ed *editor) viewCardSets(query map[string]string) ([]map[string]any, []map[string]any, error) {
	d := ed.data
	teamNames := d.ExtrasMap("cardTeamNames")
	shownNames := d.ExtrasMap("cardShownNames")
	ct, err := ed.cardTable()
	if err != nil {
		return nil, nil, err
	}
	if team, has := query["team"]; has {
		if _, ok := teamNames[team]; !ok {
			return nil, nil, newErr("bad_request")
		}
		rows := []map[string]any{}
		for _, entry := range cardEntries(ed) {
			if entry["team"] != team {
				continue
			}
			key := parseHexID(entry["key"].(string))
			index := ct.indexOf(key)
			state := int64(0)
			if index >= 0 {
				state, _ = asInt(ct.states[index])
			}
			label := entry["label"]
			if shown, ok := shownNames[entry["key"].(string)]; ok {
				label = shown
			}
			subtitle := "未发现"
			switch state {
			case 7:
				subtitle = "已上交"
			case 5:
				subtitle = "已发现"
			}
			var act map[string]any
			if state < 5 {
				act = d.action("card_found", d.translated("标记已发现", "Mark found"), map[string]any{"id": int64(key)}, nil, true)
			} else {
				act = d.action("card_reset", d.translated("重置为未发现", "Reset to not found"), map[string]any{"id": int64(key)}, nil, true)
			}
			rows = append(rows, d.row(label, subtitle, rowOptions{actions: []map[string]any{act}}))
		}
		tools := []map[string]any{
			d.jump("cardsets", d.translated("返回全部套组", "Back to all sets"), nil),
			d.action("cardset_all", d.translated("标记本套已发现", "Mark set found"), map[string]any{"team": team}, nil, true),
			d.action("cardset_reset", d.translated("重置本套", "Reset set"), map[string]any{"team": team}, nil, true),
		}
		return rows, tools, nil
	}
	rows := []map[string]any{}
	for _, team := range sortedKeys(teamNames) {
		label := teamNames[team]
		found, turned, total := ed.cardSetCounts(ct, team)
		rows = append(rows, d.row(label, "已发现 "+strconv.Itoa(found)+" / "+strconv.Itoa(total)+" · 已上交 "+strconv.Itoa(turned), rowOptions{
			actions: []map[string]any{
				d.jump("cardsets", d.translated("查看卡牌", "View cards"), map[string]any{"team": team}),
				d.action("cardset_all", d.translated("标记本套已发现", "Mark set found"), map[string]any{"team": team}, nil, true),
				d.action("cardset_reset", d.translated("重置本套", "Reset set"), map[string]any{"team": team}, nil, true),
			},
		}))
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) applyCardSet(action string, v map[string]any) error {
	ct, err := ed.cardTable()
	if err != nil {
		return err
	}
	markFound := func(key uint32) error {
		index := ct.indexOf(key)
		if index < 0 {
			return nil
		}
		state, _ := asInt(ct.states[index])
		if state != 0 {
			return nil
		}
		return ed.collectRows(false, func(row collectibleRow) bool {
			return row.Table == infiniteCollectTable && row.Index == index && row.ID == key
		})
	}
	reset := func(key uint32) {
		index := ct.indexOf(key)
		if index < 0 {
			return
		}
		ct.states[index] = int64(0)
		ct.dates[index] = int64(0)
		if ct.kinds != nil {
			ct.kinds[index] = int64(0)
		}
	}
	switch action {
	case "card_found", "card_reset":
		raw, err := intField(v, "id", nil, nil)
		if err != nil {
			return err
		}
		key := toUint32(raw)
		if action == "card_found" {
			return markFound(key)
		}
		reset(key)
		return nil
	}
	team := toString(v["team"])
	if _, ok := ed.data.ExtrasMap("cardTeamNames")[team]; !ok {
		return newErr("bad_request")
	}
	for _, entry := range cardEntries(ed) {
		if entry["team"] != team {
			continue
		}
		key := parseHexID(entry["key"].(string))
		if action == "cardset_all" {
			if err := markFound(key); err != nil {
				return err
			}
		} else {
			reset(key)
		}
	}
	return nil
}

// ---------- Wyman shells ----------

type wymanShell struct {
	ID   uint32
	Name string
}

var wymanShells = []wymanShell{
	{0x5e4079bb, "Kit Car 套件车"},
	{0xcc5a1921, "Mamba"},
	{0xd2ab4b7d, "Riata"},
	{0x252dbd4a, "Transgressor"},
	{0x64cc6f26, "Deviant"},
}

func wymanShellByID(id uint32) (wymanShell, bool) {
	for _, shell := range wymanShells {
		if shell.ID == id {
			return shell, true
		}
	}
	return wymanShell{}, false
}

func (ed *editor) wymanRow(id uint32) (*collectibleRow, error) {
	rows, err := ed.collectibleRows()
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].ID == id && rows[i].Table == uniqueCollectTable {
			return &rows[i], nil
		}
	}
	return nil, nil
}

func (ed *editor) viewWyman() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	rows := []map[string]any{
		d.row(d.translated("说明", "Note"), d.translated(
			"只修改收集表状态，不会推进 Wyman 任务链（游戏按实际扫描事件推进）。",
			"Marks the collection entry only; the chain advances on the in-game scan event.",
		), rowOptions{}),
	}
	if _, err := ed.collectibleRows(); err != nil {
		return nil, nil, err
	}
	for _, shell := range wymanShells {
		title := "Wyman 车壳 · " + shell.Name
		match, err := ed.wymanRow(shell.ID)
		if err != nil {
			return nil, nil, err
		}
		if match == nil {
			rows = append(rows, d.row(title, d.translated("此存档缺少该条目", "Not present in this save"), rowOptions{}))
			continue
		}
		if match.Found {
			rows = append(rows, d.row(title, "已发现 · "+strconv.FormatInt(match.When, 10), rowOptions{
				actions: []map[string]any{
					d.action("wyman_reset", d.translated("重置为未发现", "Reset to not found"), map[string]any{"id": int64(shell.ID)}, nil, true),
				},
			}))
		} else {
			rows = append(rows, d.row(title, "未发现", rowOptions{
				actions: []map[string]any{
					d.action("wyman_found", d.translated("标记已发现", "Mark found"), map[string]any{"id": int64(shell.ID)}, nil, true),
				},
			}))
		}
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) applyWyman(action string, v map[string]any) error {
	raw, err := intField(v, "id", nil, nil)
	if err != nil {
		return err
	}
	key := toUint32(raw)
	if _, ok := wymanShellByID(key); !ok {
		return newErr("bad_request")
	}
	row, err := ed.wymanRow(key)
	if err != nil {
		return err
	}
	if row == nil {
		return newErr("layout_changed")
	}
	if action == "wyman_found" {
		if row.Found {
			return nil
		}
		return ed.collectRows(false, func(r collectibleRow) bool {
			return r.ID == key && r.Table == uniqueCollectTable
		})
	}
	payload, err := ed.tree.Payload(collectiblesBlock)
	if err != nil {
		return err
	}
	rootMap, ok := payload.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	table, ok := rootMap[uniqueCollectTable].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	states, err := column(table, collectStatesColumn)
	if err != nil {
		return err
	}
	dates, err := column(table, collectDatesColumn)
	if err != nil {
		return err
	}
	index := row.Index
	if index >= len(states) || index >= len(dates) {
		return newErr("layout_changed")
	}
	states[index] = int64(0)
	dates[index] = int64(0)
	return nil
}

var _ = sort.Strings
