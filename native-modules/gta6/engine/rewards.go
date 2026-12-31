package xcengine

import (
	"fmt"
	"strconv"
)

type rangeReward struct {
	Award   uint32
	Name    string
	Kind    string
	Unlocks []uint32
}

func (ed *editor) rangeRewards() []rangeReward {
	list := ed.data.ExtrasList("rangeRewards")
	out := make([]rangeReward, 0, len(list))
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		reward := rangeReward{
			Name: toString(m["name"]),
			Kind: toString(m["kind"]),
		}
		if n, ok := asInt(m["award"]); ok {
			reward.Award = toUint32(n)
		}
		if unlocks, ok := m["unlocks"].([]any); ok {
			for _, u := range unlocks {
				if n, ok := asInt(u); ok {
					reward.Unlocks = append(reward.Unlocks, toUint32(n))
				}
			}
		}
		out = append(out, reward)
	}
	return out
}

type awardTable struct {
	group      map[string]any
	groupIndex int
	ids        []any
	counts     []any
}

// awardTables reads each character's AwardIds ($0x767f4a33). The game stores
// it as {"$0x1234eb01": {"$content":"int_array","$data":[ids]},
// "$0x1085b437": {"$content":"int_array","$data":[counts]}}; the columns may
// also be wrapped with only "$data" or be plain arrays.
func (ed *editor) awardTables() ([]*awardTable, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	var out []*awardTable
	for g, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		awRaw, has := group[awardListCol]
		if !has {
			continue
		}
		aw, ok := awRaw.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed", "奖励记录列表缺失")
		}
		ids, err := column(aw, awardIDCol)
		if err != nil {
			return nil, newErr("layout_changed", "奖励记录列表缺失")
		}
		counts, err := column(aw, awardFlagCol)
		if err != nil {
			return nil, newErr("layout_changed", "奖励记录列表缺失")
		}
		if len(ids) != len(counts) {
			return nil, newErr("layout_changed")
		}
		out = append(out, &awardTable{group: group, groupIndex: g, ids: ids, counts: counts})
	}
	if len(out) == 0 {
		return nil, newErr("layout_changed", "奖励记录列表缺失")
	}
	return out, nil
}

func (t *awardTable) write() {
	aw := t.group[awardListCol].(map[string]any)
	if wrapper, ok := aw[awardIDCol].(map[string]any); ok {
		wrapper["$data"] = t.ids
	} else {
		aw[awardIDCol] = t.ids
	}
	if wrapper, ok := aw[awardFlagCol].(map[string]any); ok {
		wrapper["$data"] = t.counts
	} else {
		aw[awardFlagCol] = t.counts
	}
}

func awardEntryID(raw any) (uint32, bool) {
	if n, ok := asInt(raw); ok {
		return toUint32(n), true
	}
	if id, err := refID(raw); err == nil {
		return id, true
	}
	return 0, false
}

func (ed *editor) awardGranted(award uint32) (bool, error) {
	tables, err := ed.awardTables()
	if err != nil {
		return false, err
	}
	for _, t := range tables {
		for _, raw := range t.ids {
			if id, ok := awardEntryID(raw); ok && id == award {
				return true, nil
			}
		}
	}
	return false, nil
}

// activeAwardTable picks the AwardIds of the character the save was made as
// (PlayerPed's model, same as the active character in home), falling back to
// the first inventory that has an AwardIds column.
func (ed *editor) activeAwardTable(tables []*awardTable) *awardTable {
	if name, err := ed.active(); err == nil {
		if groups, gerr := ed.inv.groups(); gerr == nil {
			for g, raw := range groups {
				group, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				owner, ok := asInt(group[ownerCol])
				if !ok {
					continue
				}
				if who, ok := characterName(owner); ok && who == name {
					for _, t := range tables {
						if t.groupIndex == g {
							return t
						}
					}
				}
			}
		}
	}
	return tables[0]
}

func (ed *editor) rangeRewardProgress(reward rangeReward) (int, int, error) {
	unlocked := 0
	for _, id := range reward.Unlocks {
		state, err := ed.unlockState(id)
		if err != nil {
			return 0, 0, err
		}
		if state != nil && (*state&15) == 15 {
			unlocked++
		}
	}
	return unlocked, len(reward.Unlocks), nil
}

func (ed *editor) allCoursesGold() (bool, error) {
	courses, err := ed.courses()
	if err != nil {
		return false, err
	}
	total := 0
	for _, rows := range courses.groups {
		medal, has := rows["highestmedal"]
		if !has {
			continue
		}
		total++
		if v, _ := asInt(medal["value"]); v != 4 {
			return false, nil
		}
	}
	return total > 0, nil
}

func (ed *editor) grantRangeReward(reward rangeReward) error {
	allGold, err := ed.allCoursesGold()
	if err != nil {
		return err
	}
	if !allGold {
		return newErr("bad_value", "需要所有靶场课程均为金牌后才能补发奖励")
	}
	tables, err := ed.awardTables()
	if err != nil {
		return err
	}
	granted, err := ed.awardGranted(reward.Award)
	if err != nil {
		return err
	}
	if !granted {
		target := ed.activeAwardTable(tables)
		target.ids = append(append([]any{}, target.ids...), int64(reward.Award))
		target.counts = append(append([]any{}, target.counts...), int64(1))
		target.write()
	}
	for _, id := range reward.Unlocks {
		state, err := ed.unlockState(id)
		if err != nil {
			return err
		}
		if state == nil {
			if err := ed.insertUnlock(id, 15); err != nil {
				return err
			}
		} else if (*state & 15) != 15 {
			if err := ed.writeUnlockState(id, *state|15); err != nil {
				return err
			}
		}
	}
	return nil
}

func (ed *editor) revokeRangeReward(reward rangeReward) error {
	tables, err := ed.awardTables()
	if err != nil {
		return err
	}
	for _, t := range tables {
		if len(t.ids) != len(t.counts) {
			return newErr("layout_changed")
		}
		keptIDs := make([]any, 0, len(t.ids))
		keptCounts := make([]any, 0, len(t.counts))
		changed := false
		for i, raw := range t.ids {
			if id, ok := awardEntryID(raw); ok && id == reward.Award {
				changed = true
				continue
			}
			keptIDs = append(keptIDs, raw)
			keptCounts = append(keptCounts, t.counts[i])
		}
		if changed {
			t.ids = keptIDs
			t.counts = keptCounts
			t.write()
		}
	}
	for _, id := range reward.Unlocks {
		state, err := ed.unlockState(id)
		if err != nil {
			return err
		}
		if state != nil && (*state&15) == 15 {
			if err := ed.writeUnlockState(id, *state&^int64(15)); err != nil {
				return err
			}
		}
	}
	return nil
}

func rewardKindLabel(kind string) string {
	switch kind {
	case "gun":
		return "专属枪械"
	case "finish":
		return "涂装材质"
	case "wrap":
		return "迷彩"
	case "tattoo":
		return "纹身"
	}
	return kind
}

func (ed *editor) viewRangeRewards() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	courses, err := ed.courses()
	if err != nil {
		return nil, nil, err
	}
	total, gold := 0, 0
	for _, rows := range courses.groups {
		medal, has := rows["highestmedal"]
		if !has {
			continue
		}
		total++
		if v, _ := asInt(medal["value"]); v == 4 {
			gold++
		}
	}
	suffix := " · 需全部金牌才能补发"
	if gold == total && total > 0 {
		suffix = " · 可补发全部奖励"
	}
	rows := []map[string]any{
		d.row(d.translated("课程金牌", "Gold courses"), fmt.Sprintf("%d / %d", gold, total)+suffix, rowOptions{}),
	}
	for _, reward := range ed.rangeRewards() {
		granted, err := ed.awardGranted(reward.Award)
		if err != nil {
			return nil, nil, err
		}
		unlocked, totalUnlocks, err := ed.rangeRewardProgress(reward)
		if err != nil {
			return nil, nil, err
		}
		name := reward.Name
		if name == "" {
			name = "未命名纹身"
		}
		title := name + "（" + rewardKindLabel(reward.Kind) + "）"
		stateText := "未发放"
		if granted {
			stateText = "已发放"
		}
		subtitle := stateText + " · 解锁 " + strconv.Itoa(unlocked) + " / " + strconv.Itoa(totalUnlocks)
		var act map[string]any
		if granted {
			act = d.action("range_reward_revoke", d.translated("撤回发放记录", "Revoke grant"), map[string]any{"award": int64(reward.Award)}, nil, true)
		} else {
			act = d.action("range_reward_give", d.translated("补发此奖励", "Give this reward"), map[string]any{"award": int64(reward.Award)}, nil, true)
		}
		rows = append(rows, d.row(title, subtitle, rowOptions{actions: []map[string]any{act}}))
	}
	tools := []map[string]any{
		d.action("range_reward_all", d.translated("补发全部奖励", "Give all rewards"), nil, nil, true),
		d.action("range_reward_reset", d.translated("撤回全部发放记录", "Revoke all grants"), nil, nil, true),
	}
	return rows, tools, nil
}

func (ed *editor) rewardByAward(award uint32) *rangeReward {
	for _, reward := range ed.rangeRewards() {
		if reward.Award == award {
			copy := reward
			return &copy
		}
	}
	return nil
}

// applyExtras handles the operations owned by the extension modules (NPC
// outfits, shooting range rewards, card sets, Wyman shells).
func (ed *editor) applyExtras(v map[string]any, action string) (bool, error) {
	switch action {
	case "npc_outfit":
		return true, ed.applyNpcOutfit(v)
	case "range_reward_give", "range_reward_revoke":
		raw, err := intField(v, "award", nil, nil)
		if err != nil {
			return true, err
		}
		reward := ed.rewardByAward(toUint32(raw))
		if reward == nil {
			return true, newErr("bad_request")
		}
		if action == "range_reward_give" {
			return true, ed.grantRangeReward(*reward)
		}
		return true, ed.revokeRangeReward(*reward)
	case "range_reward_all", "range_reward_reset":
		give := action == "range_reward_all"
		for _, reward := range ed.rangeRewards() {
			var err error
			if give {
				err = ed.grantRangeReward(reward)
			} else {
				err = ed.revokeRangeReward(reward)
			}
			if err != nil {
				return true, err
			}
		}
		return true, nil
	case "cardset_all", "cardset_reset", "card_found", "card_reset":
		return true, ed.applyCardSet(action, v)
	case "wyman_found", "wyman_reset":
		return true, ed.applyWyman(action, v)
	}
	return false, nil
}
