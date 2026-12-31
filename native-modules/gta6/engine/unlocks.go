package xcengine

import "strconv"

const (
	unlockIDsColumn    = "$0xc17a88eb"
	unlockStatesColumn = "$0xd681b464"
	unlockBlockColumn  = "$0x56585b94"
)

var unlockBlocksList = []uint32{0x6df5d2cf, 0x7f587594}

type unlockBlock struct {
	ids    []any
	states []any
	index  int64
}

func (ed *editor) unlockBlocks() ([]unlockBlock, error) {
	var blocks []unlockBlock
	for _, hash := range unlockBlocksList {
		if !ed.tree.Has(hash) {
			continue
		}
		root, err := ed.tree.Payload(hash)
		if err != nil {
			return nil, err
		}
		rootMap, ok := root.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		ids, err := column(rootMap, unlockIDsColumn)
		if err != nil {
			return nil, err
		}
		states, err := column(rootMap, unlockStatesColumn)
		if err != nil {
			return nil, err
		}
		if len(ids) != len(states) {
			return nil, newErr("layout_changed")
		}
		index := int64(len(blocks))
		if raw, has := rootMap[unlockBlockColumn]; has {
			if n, ok := asInt(raw); ok {
				index = n
			}
		}
		blocks = append(blocks, unlockBlock{ids: ids, states: states, index: index})
	}
	return blocks, nil
}

func (ed *editor) viewUnlocks() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	blocks, err := ed.unlockBlocks()
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	for _, block := range blocks {
		for i := range block.ids {
			idRaw, ok := asInt(block.ids[i])
			if !ok {
				return nil, nil, newErr("layout_changed")
			}
			id := toUint32(idRaw)
			state, _ := asInt(block.states[i])
			unlocked := state&2 != 0
			subtitle := d.translated("未解锁", "Locked")
			if unlocked {
				subtitle = d.translated("已解锁", "Unlocked")
			}
			rows = append(rows, d.row(d.Name(id), subtitle, rowOptions{
				actions: []map[string]any{
					d.action("unlock", d.translated("保存", "Save"), map[string]any{"id": int64(id)}, []map[string]any{
						d.editField("unlocked", d.translated("已解锁", "Unlocked"), unlocked),
					}, true),
				},
			}))
		}
	}
	tools := []map[string]any{
		d.action("unlock_all", d.translated("解锁全部已有条目", "Unlock all existing entries"), nil, nil, true),
		d.action("unlock_cheats", d.translated("解锁秘籍", "Unlock cheats"), nil, nil, true),
	}
	return rows, tools, nil
}

func (ed *editor) applyUnlock(action string, v map[string]any) error {
	d := ed.data
	var names []string
	for _, raw := range d.List("catalog_data", "UNLOCKS") {
		if s, ok := raw.(string); ok {
			names = append(names, s)
		}
	}
	for _, raw := range d.List("catalog_data", "GARAGES") {
		if s, ok := raw.(string); ok {
			names = append(names, s)
		}
	}
	targets := map[uint32]bool{}
	switch action {
	case "unlock":
		var wanted int64
		if v["id"] != nil {
			parsed, err := intField(v, "id", nil, nil)
			if err != nil {
				return err
			}
			wanted = parsed
		} else {
			wanted = int64(hashName(toString(v["name"])))
		}
		targets[toUint32(wanted)] = true
	case "unlock_cheats":
		for _, name := range names {
			if len(name) >= len("unlock_cheat_") && name[:len("unlock_cheat_")] == "unlock_cheat_" {
				targets[hashName(name)] = true
			}
		}
	default:
		for _, name := range names {
			targets[hashName(name)] = true
		}
	}
	for _, hash := range unlockBlocksList {
		root, err := ed.tree.Payload(hash)
		if err != nil {
			return err
		}
		ids, err := column(root, unlockIDsColumn)
		if err != nil {
			return err
		}
		states, err := column(root, unlockStatesColumn)
		if err != nil {
			return err
		}
		if len(ids) != len(states) {
			return newErr("layout_changed")
		}
		for i := range ids {
			idRaw, ok := asInt(ids[i])
			if !ok {
				return newErr("layout_changed")
			}
			if !targets[toUint32(idRaw)] {
				continue
			}
			state, _ := asInt(states[i])
			if unlocked, isBool := v["unlocked"].(bool); isBool && !unlocked {
				states[i] = state & ^int64(2)
			} else {
				states[i] = state | 2
			}
		}
	}
	return nil
}

func (ed *editor) unlockState(id uint32) (*int64, error) {
	blocks, err := ed.unlockBlocks()
	if err != nil {
		return nil, err
	}
	for _, block := range blocks {
		for i := range block.ids {
			ref, err := refID(block.ids[i])
			if err != nil {
				continue
			}
			if ref == id {
				state, ok := asInt(block.states[i])
				if !ok {
					return nil, nil
				}
				return &state, nil
			}
		}
	}
	return nil, nil
}

func (ed *editor) writeUnlockState(id uint32, state int64) error {
	blocks, err := ed.unlockBlocks()
	if err != nil {
		return err
	}
	for _, block := range blocks {
		for i := range block.ids {
			ref, err := refID(block.ids[i])
			if err != nil {
				continue
			}
			if ref == id {
				block.states[i] = state
				return nil
			}
		}
	}
	return nil
}

func (ed *editor) insertUnlock(id uint32, state int64) error {
	blocks, err := ed.unlockBlocks()
	if err != nil {
		return err
	}
	if len(blocks) == 0 {
		return newErr("layout_changed")
	}
	low := id & 0xffff
	wantIndex := int64(1)
	if low <= 0x88cf {
		wantIndex = 0
	}
	target := blocks[0]
	for _, b := range blocks {
		if b.index == wantIndex {
			target = b
			break
		}
	}
	// Re-fetch the root so column assignments can be written back.
	for _, hash := range unlockBlocksList {
		if !ed.tree.Has(hash) {
			continue
		}
		root, err := ed.tree.Payload(hash)
		if err != nil {
			return err
		}
		rootMap, ok := root.(map[string]any)
		if !ok {
			continue
		}
		ids, err := column(rootMap, unlockIDsColumn)
		if err != nil {
			continue
		}
		states, err := column(rootMap, unlockStatesColumn)
		if err != nil {
			continue
		}
		if len(ids) != len(target.ids) || len(states) != len(target.states) {
			continue
		}
		pos := len(ids)
		for i := range ids {
			ref, err := refID(ids[i])
			if err != nil {
				continue
			}
			if (ref & 0xffff) > low {
				pos = i
				break
			}
		}
		newIDs := make([]any, 0, len(ids)+1)
		newIDs = append(newIDs, ids[:pos]...)
		newIDs = append(newIDs, int64(id))
		newIDs = append(newIDs, ids[pos:]...)
		newStates := make([]any, 0, len(states)+1)
		newStates = append(newStates, states[:pos]...)
		newStates = append(newStates, state)
		newStates = append(newStates, states[pos:]...)
		setColumn(rootMap, unlockIDsColumn, newIDs)
		setColumn(rootMap, unlockStatesColumn, newStates)
		return nil
	}
	return newErr("layout_changed")
}

func setColumn(container map[string]any, key string, values []any) {
	if wrapper, ok := container[key].(map[string]any); ok {
		wrapper["$data"] = values
	} else {
		container[key] = values
	}
}

var _ = strconv.Itoa
