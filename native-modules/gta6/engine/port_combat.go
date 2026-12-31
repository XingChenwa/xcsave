package xcengine

// Combat sections: ammo, weapons, weaponadd, weaponvariants, weaponparts.
// Ported from legacy-src/lib/src/game_combat.dart and game_combat_view.dart.
// The fallback ammo_* / weapon_add_to actions and refillAmmo() come from the
// main apply switch in game_editor.dart.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ---------- view: action / field builders (game_combat_view.dart) ----------

// combatAction ports _combatAction: experimental actions embed
// `experimental: true` in their body, and actions with fields advertise
// submitDefaults (except combat_ammo_set, whose Save button uses the field).
func (ed *editor) combatAction(id, zh, en string, body map[string]any, fields []map[string]any, experimental bool) map[string]any {
	merged := map[string]any{}
	for key, value := range body {
		merged[key] = value
	}
	if experimental {
		merged["experimental"] = true
	}
	out := ed.data.action(id, ed.data.translated(zh, en), merged, fields, experimental)
	if len(fields) > 0 && id != "combat_ammo_set" {
		out["submitDefaults"] = true
	}
	return out
}

// combatOwnerField ports _combatOwnerField / _combatOwnerChoices.
func (ed *editor) combatOwnerField() (map[string]any, error) {
	d := ed.data
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return nil, err
	}
	choices := make([]any, 0, len(owners)+1)
	choices = append(choices, map[string]any{
		"value": int64(-1),
		"label": d.translated("两位角色", "Both characters"),
	})
	for _, owner := range owners {
		choices = append(choices, map[string]any{"value": owner.Group, "label": owner.Label})
	}
	return d.editField("group", d.translated("给予角色", "Recipient"), int64(-1), d.withChoices(choices)), nil
}

// combatTools ports _combatTools.
func (ed *editor) combatTools(page string) ([]map[string]any, error) {
	d := ed.data
	tools := []map[string]any{}
	switch page {
	case "ammo":
		ownerField, err := ed.combatOwnerField()
		if err != nil {
			return nil, err
		}
		tools = append(tools,
			ed.combatAction("combat_ammo_refill", "补满已有弹药", "Refill owned ammo",
				nil, []map[string]any{ownerField}, false),
			ed.combatAction("combat_ammo_missing", "补齐缺少的常规弹药", "Add missing ordinary ammo",
				nil, []map[string]any{
					ownerField,
					d.editField("special", d.translated("同时添加特殊弹药", "Include special ammo"), false),
				}, true),
			d.jump("weaponadd", d.translated("添加武器", "Add weapons"), nil),
		)
	case "weapons", "weaponadd":
		ownerField, err := ed.combatOwnerField()
		if err != nil {
			return nil, err
		}
		tools = append(tools,
			ed.combatAction("combat_weapons_all", "添加全部有完整配置的武器", "Add complete weapon builds",
				nil, []map[string]any{ownerField}, true),
			ed.combatAction("combat_parts_all", "补充已有武器的配件与金属外观", "Add parts and metal finishes",
				nil, []map[string]any{ownerField}, true),
			d.jump("weaponvariants", d.translated("稀有与专属武器", "Rare weapon variants"), nil),
		)
	case "weaponvariants":
		ownerField, err := ed.combatOwnerField()
		if err != nil {
			return nil, err
		}
		tools = append(tools,
			ed.combatAction("combat_variants_all", "补齐已有武器的外观套件", "Add missing weapon kits",
				nil, []map[string]any{ownerField}, true),
			ed.combatAction("combat_unlock_variants", "修复已拥有外观无法装备", "Make owned variants equippable",
				nil, nil, true),
		)
	case "weaponparts":
		tools = append(tools, d.jump("weapons", d.translated("返回我的武器", "Back to your weapons"), nil))
	}
	return tools, nil
}

// combatCatalogueRows ports _combatCatalogueRows.
func (ed *editor) combatCatalogueRows() ([]map[string]any, error) {
	d := ed.data
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return nil, err
	}
	ownerField, err := ed.combatOwnerField()
	if err != nil {
		return nil, err
	}
	gunSets := map[int64]map[uint32]bool{}
	for _, owner := range owners {
		group := owner.Group
		guns, err := ed.combatGuns(&group)
		if err != nil {
			return nil, err
		}
		set := map[uint32]bool{}
		for _, gun := range guns {
			set[gun.Item] = true
		}
		gunSets[group] = set
	}
	rows := []map[string]any{
		d.row(
			d.translated("武器目录", "Weapon catalogue"),
			d.translated(
				"普通枪械添加后存放在武器柜 / 后备箱，可在游戏中取用；投掷武器与其弹药一起加入武器轮。已有武器会跳过。",
				"New guns are stored for retrieval in game. Thrown weapons include their ammo and appear in the weapon wheel. Owned weapons are skipped.",
			),
			rowOptions{},
		),
	}
	for _, entry := range ed.combatCatalogue().weapons {
		weapon := entry.Value
		idRaw, _ := asInt(weapon["id"])
		id := toUint32(idRaw)
		category := toString(weapon["category"])
		parts := make([]string, 0, len(owners))
		for _, owner := range owners {
			state := "未拥有 / Missing"
			if gunSets[owner.Group][id] {
				state = "已拥有 / Owned"
			}
			parts = append(parts, fmt.Sprintf("%s: %s", owner.Label, state))
		}
		actions := []map[string]any{}
		if weapon["complete"] == true && len(owners) > 0 {
			actions = append(actions, ed.combatAction("combat_weapon_add", "添加这把武器", "Add weapon",
				map[string]any{"weapon": int64(id)}, []map[string]any{ownerField}, true))
		}
		rows = append(rows, d.row(
			d.gameNameWithEnglishLabel(ed.combatGunLabel(int64(id))),
			category+" · "+strings.Join(parts, " · "),
			rowOptions{
				actions:     actions,
				category:    category,
				hasCategory: true,
				id:          fmt.Sprintf("combat-weapon:%d", id),
				hasID:       true,
				metadata:    map[string]any{"visual": ed.combatVisualItem("weapon", int64(id), false)},
			},
		))
	}
	return rows, nil
}

// combatWeaponRows ports _combatWeaponRows.
func (ed *editor) combatWeaponRows() ([]map[string]any, error) {
	d := ed.data
	guns, err := ed.combatGuns(nil)
	if err != nil {
		return nil, err
	}
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return nil, err
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	ownerGroups := map[int64]bool{}
	for _, owner := range owners {
		ownerGroups[owner.Group] = true
	}
	gunSets := map[int64]map[uint32]bool{}
	for _, gun := range guns {
		if gunSets[gun.Group] == nil {
			gunSets[gun.Group] = map[uint32]bool{}
		}
		gunSets[gun.Group][gun.Item] = true
	}
	rows := []map[string]any{}
	if len(guns) == 0 {
		rows = append(rows, d.row(
			d.translated("当前没有武器记录", "No weapons in this save"),
			d.translated(
				"可从武器目录选择一把武器，添加给 Lucia、Jason 或两位角色。",
				"Choose a weapon from the catalogue and give it to Lucia, Jason or both.",
			),
			rowOptions{actions: []map[string]any{
				d.jump("weaponadd", d.translated("浏览武器目录", "Browse weapons"), nil),
			}},
		))
	}
	for _, gun := range guns {
		if !ownerGroups[gun.Group] {
			continue
		}
		ownerRaw := int64(0)
		if int(gun.Group) >= 0 && int(gun.Group) < len(groups) {
			if gm, ok := groups[gun.Group].(map[string]any); ok {
				ownerRaw, _ = asInt(gm[ownerCol])
			}
		}
		name, ok := characterName(ownerRaw)
		if !ok {
			name = ""
		}
		children, err := ed.inv.children(gun.Group, gun.UID)
		if err != nil {
			return nil, err
		}
		actions := []map[string]any{
			d.jump("weaponparts", d.translated("管理配件与外观", "Manage equipment"), map[string]any{
				"group": gun.Group,
				"uid":   gun.UID,
			}),
		}
		for _, other := range owners {
			if other.Group == gun.Group || gunSets[other.Group][gun.Item] {
				continue
			}
			actions = append(actions, ed.combatAction(
				"combat_copy",
				fmt.Sprintf("复制给 %s", other.Label),
				fmt.Sprintf("Copy to %s", other.Label),
				map[string]any{
					"sourceGroup": gun.Group,
					"sourceUid":   gun.UID,
					"group":       other.Group,
				},
				nil,
				true,
			))
		}
		visual := ed.combatVisualItem("weapon", int64(gun.Item), false)
		visual["owner"] = name
		rows = append(rows, d.row(
			d.gameNameWithEnglishLabel(ed.combatGunLabel(int64(gun.Item))),
			fmt.Sprintf("%s · %d 套配置 / kit(s)", name, len(children)),
			rowOptions{
				actions:     actions,
				category:    name,
				hasCategory: true,
				id:          fmt.Sprintf("combat-owned:%d:%d", gun.Group, gun.UID),
				hasID:       true,
				metadata:    map[string]any{"visual": visual},
			},
		))
	}
	return rows, nil
}

// combatAmmoRowsFor ports _combatAmmoRowsFor.
func (ed *editor) combatAmmoRowsFor(group int64, item int64) ([]InvRecord, error) {
	root, found, err := ed.inv.characterRoot(group)
	if err != nil {
		return nil, err
	}
	if !found {
		root = -1
	}
	children, err := ed.inv.children(group, root)
	if err != nil {
		return nil, err
	}
	slotHash := hashName("slotid_ammo")
	var out []InvRecord
	for _, r := range children {
		if r.Table == mainTable && r.Slot == slotHash && int64(r.Item) == item {
			out = append(out, r)
		}
	}
	return out, nil
}

// combatAmmoRows ports _combatAmmoRows.
func (ed *editor) combatAmmoRows() ([]map[string]any, error) {
	d := ed.data
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, owner := range owners {
		group := owner.Group
		weapons, err := ed.combatGuns(&group)
		if err != nil {
			return nil, err
		}
		weaponSet := map[uint32]bool{}
		for _, weapon := range weapons {
			weaponSet[weapon.Item] = true
		}
		for _, entry := range ed.combatCatalogue().ammo {
			spec := entry.Value
			idRaw, _ := asInt(spec["id"])
			id := toUint32(idRaw)
			held, err := ed.combatAmmoRowsFor(group, int64(id))
			if err != nil {
				return nil, err
			}
			requires, _ := spec["requires"].([]any)
			available := len(requires) == 0
			if !available {
				for _, req := range requires {
					if n, ok := asInt(req); ok && weaponSet[toUint32(n)] {
						available = true
						break
					}
				}
			}
			var quantity int64
			for _, row := range held {
				quantity += row.Amount
			}
			maxRaw, _ := asInt(spec["max"])
			cap := maxInt64Of(maxRaw, quantity)
			fullRaw, _ := asInt(spec["full"])
			heldTextZh := "未携带"
			heldTextEn := "Not carried"
			if len(held) > 0 {
				heldTextZh = fmt.Sprintf("%d / %d", quantity, cap)
				heldTextEn = heldTextZh
			}
			special := spec["special"] == true
			suffixZh := ""
			suffixEn := ""
			if special {
				suffixZh = " · 特殊弹药"
				suffixEn = " · Special ammo"
			}
			actions := []map[string]any{}
			if len(held) > 0 {
				actions = append(actions,
					ed.combatAction("combat_ammo_set", "设置弹药数量", "Set ammo amount",
						map[string]any{"group": group, "item": int64(id)},
						[]map[string]any{
							d.editField("value", d.translated("数量", "Amount"), quantity, withRange(int64(0), cap)),
						}, false),
					ed.combatAction("combat_ammo_set", "补满此类弹药", "Refill this ammo",
						map[string]any{"group": group, "item": int64(id), "value": maxInt64Of(quantity, fullRaw)},
						nil, false),
				)
			}
			if len(held) == 0 && available {
				actions = append(actions, ed.combatAction("combat_ammo_add", "添加此类弹药", "Add ammo type",
					map[string]any{"group": group, "item": int64(id)},
					[]map[string]any{
						d.editField("value", d.translated("数量", "Amount"), fullRaw, withRange(int64(1), cap)),
					}, true))
			}
			if !available {
				actions = append(actions, d.jump("weaponadd", d.translated("先添加对应投掷武器", "Add its thrown weapon first"), nil))
			}
			rows = append(rows, d.row(
				d.gameNameWithEnglishLabel(ed.combatAmmoDisplayEnglish(int64(id), toString(spec["label"]))),
				d.translated(
					fmt.Sprintf("%s · %s%s", owner.Label, heldTextZh, suffixZh),
					fmt.Sprintf("%s · %s%s", owner.Label, heldTextEn, suffixEn),
				),
				rowOptions{
					actions:     actions,
					category:    owner.Label,
					hasCategory: true,
					id:          fmt.Sprintf("combat-ammo:%d:%d", group, id),
					hasID:       true,
					metadata: map[string]any{"ammoMetric": map[string]any{
						"character": owner.Label,
						"value":     quantity,
						"max":       cap,
						"present":   len(held) > 0,
					}},
				},
			))
		}
	}
	return rows, nil
}

// combatVariantRows ports _combatVariantRows.
func (ed *editor) combatVariantRows() ([]map[string]any, error) {
	d := ed.data
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return nil, err
	}
	cat := ed.combatCatalogue()
	rows := []map[string]any{
		d.row(
			d.translated("奖励与稀有外观", "Reward and rare kits"),
			d.translated(
				"外观套件可添加给所选角色；「记录拾取」会给予两位角色并登记奖励。原有金属外观和配件保留，可在装备管理中切回。",
				"Give a kit to a selected character, or record a pickup for both characters. Existing finishes and equipment are retained and can be equipped again.",
			),
			rowOptions{},
		),
	}
	for _, entry := range cat.awards {
		award := entry.Value
		weaponRaw, _ := asInt(award["weapon"])
		weaponID := toUint32(weaponRaw)
		if ed.combatWeaponSpec(int64(weaponID))["complete"] != true {
			continue
		}
		if _, has := cat.equipMap[entry.Key]; !has {
			continue
		}
		kitRaw, err := strconv.ParseInt(entry.Key, 10, 64)
		if err != nil {
			continue
		}
		kit := toUint32(kitRaw)
		actions := []map[string]any{}
		for _, owner := range owners {
			actions = append(actions, ed.combatAction(
				"combat_variant_give",
				fmt.Sprintf("给予 %s 并启用", owner.Label),
				fmt.Sprintf("Give to %s and equip", owner.Label),
				map[string]any{
					"group":  owner.Group,
					"kit":    int64(kit),
					"weapon": int64(weaponID),
				},
				nil,
				true,
			))
		}
		actions = append(actions, ed.combatAction("combat_standout", "给予两位角色并记录拾取", "Give to both and record pickup",
			map[string]any{"kit": int64(kit)}, nil, true))
		visual := ed.combatVisualItem("weapon", int64(kit), false)
		visual["fallbackImage"] = ed.combatVisualItem("weapon", int64(weaponID), false)["image"]
		rows = append(rows, d.row(
			ed.combatEquipmentLabel(int64(kit)),
			ed.combatGunLabel(int64(weaponID)),
			rowOptions{
				actions:     actions,
				category:    "奖励 / Rewards",
				hasCategory: true,
				id:          "combat-award:" + entry.Key,
				hasID:       true,
				metadata:    map[string]any{"visual": visual},
			},
		))
	}
	return rows, nil
}

// combatQueryInt mirrors int.tryParse(query[...]).
func combatQueryInt(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// combatEquipmentRows ports _combatEquipmentRows.
func (ed *editor) combatEquipmentRows(query map[string]string) ([]map[string]any, error) {
	d := ed.data
	groupVal, groupOK := combatQueryInt(query["group"])
	uidVal, uidOK := combatQueryInt(query["uid"])
	if !groupOK || !uidOK {
		return ed.combatWeaponRows()
	}
	gun, err := ed.combatGun(map[string]any{"group": groupVal, "uid": uidVal})
	if err != nil {
		return nil, err
	}
	spec := ed.combatWeaponSpec(int64(gun.Item))
	body := map[string]any{"group": gun.Group, "uid": gun.UID}
	headerActions := []map[string]any{}
	if kitRaw, has := spec["kit"]; has && kitRaw != nil {
		if kit, ok := asInt(kitRaw); ok && kit != 0 {
			headerActions = append(headerActions, ed.combatAction(
				"combat_reset", "恢复标准配置（保留拾取奖励）", "Reset to standard; keep found rewards",
				body, nil, true,
			))
		}
	}
	rows := []map[string]any{
		d.row(
			d.gameNameWithEnglishLabel(ed.combatGunLabel(int64(gun.Item))),
			d.translated(
				"每个配件槽位保持一项装备。补充配件不会取消已有装备；迷彩单独选择，不批量堆入同一槽位。",
				"Each equipment slot keeps one fitted item. Adding equipment retains existing choices. Camouflage is selected individually.",
			),
			rowOptions{
				actions:  headerActions,
				metadata: map[string]any{"visual": ed.combatVisualItem("weapon", int64(gun.Item), true)},
			},
		),
	}
	allKits, err := ed.inv.children(gun.Group, gun.UID)
	if err != nil {
		return nil, err
	}
	kits := make([]InvRecord, 0, len(allKits))
	for _, kit := range allKits {
		if kit.Table == mainTable {
			kits = append(kits, kit)
		}
	}
	for _, kit := range kits {
		factory := false
		if kitRaw, has := spec["kit"]; has && kitRaw != nil {
			if kitID, ok := asInt(kitRaw); ok && int64(kit.Item) == kitID {
				factory = true
			}
		}
		held, err := ed.inv.children(kit.Group, kit.UID)
		if err != nil {
			return nil, err
		}
		equipped, err := ed.combatEquipped(kit)
		if err != nil {
			return nil, err
		}
		found, err := ed.combatFoundKit(kit)
		if err != nil {
			return nil, err
		}
		stateZh := "未使用"
		stateEn := "Not equipped"
		if equipped {
			stateZh = "正在使用"
			stateEn = "Equipped"
		}
		kindZh := "外观套件"
		kindEn := "Variant kit"
		if factory {
			kindZh = "标准套件"
			kindEn = "Standard kit"
		}
		rewardZh := ""
		rewardEn := ""
		if found {
			rewardZh = " · 已拾取奖励"
			rewardEn = " · Found reward"
		}
		actions := []map[string]any{}
		if !equipped {
			actions = append(actions, ed.combatAction("combat_equip", "使用这套配置", "Equip kit",
				map[string]any{"group": gun.Group, "uid": gun.UID, "partUid": kit.UID}, nil, false))
		}
		if !factory && !found && len(kits) > 1 {
			actions = append(actions, ed.combatAction("combat_remove_part", "移除此套配置", "Remove kit",
				map[string]any{"group": gun.Group, "uid": gun.UID, "partUid": kit.UID}, nil, true))
		}
		rows = append(rows, d.row(
			ed.combatEquipmentLabel(int64(kit.Item)),
			d.translated(
				fmt.Sprintf("%s · %s%s", stateZh, kindZh, rewardZh),
				fmt.Sprintf("%s · %s%s", stateEn, kindEn, rewardEn),
			),
			rowOptions{
				actions:     actions,
				category:    "已拥有 / Owned",
				hasCategory: true,
				metadata: map[string]any{"equipment": map[string]any{
					"equipped": equipped,
					"kind":     "kit",
					"image":    ed.combatVisualItem("weapon", int64(kit.Item), false)["image"],
				}},
			},
		))
		for _, part := range held {
			isFactory := false
			if factory {
				for _, pair := range combatFactoryPairs(spec) {
					if pair[0] == int64(part.Item) && pair[1] == int64(part.Slot) {
						isFactory = true
						break
					}
				}
			}
			partEquipped, err := ed.combatEquipped(part)
			if err != nil {
				return nil, err
			}
			fitZh := "未装备"
			fitEn := "Not fitted"
			if partEquipped {
				fitZh = "已装备"
				fitEn = "Fitted"
			}
			slotName := d.Name(part.Slot)
			originZh := slotName
			originEn := slotName
			if isFactory {
				originZh = "原厂配件"
				originEn = "Factory part"
			}
			partActions := []map[string]any{}
			if !partEquipped {
				partActions = append(partActions, ed.combatAction("combat_equip", "装备此配件", "Fit part",
					map[string]any{"group": gun.Group, "uid": gun.UID, "partUid": part.UID}, nil, false))
			}
			if factory && !isFactory {
				partActions = append(partActions, ed.combatAction("combat_remove_part", "移除此配件", "Remove part",
					map[string]any{"group": gun.Group, "uid": gun.UID, "partUid": part.UID}, nil, true))
			}
			rows = append(rows, d.row(
				ed.combatEquipmentLabel(int64(part.Item)),
				d.translated(
					fmt.Sprintf("%s · %s", fitZh, originZh),
					fmt.Sprintf("%s · %s", fitEn, originEn),
				),
				rowOptions{
					actions:     partActions,
					category:    "已拥有 / Owned",
					hasCategory: true,
					id:          fmt.Sprintf("combat-part:%d:%d", part.Group, part.UID),
					hasID:       true,
					metadata: map[string]any{"equipment": map[string]any{
						"equipped": partEquipped,
						"kind":     "part",
					}},
				},
			))
		}
	}
	captions := []struct{ kind, zh, en string }{
		{"weapon_kit", "外观套件", "Weapon kits"},
		{"attachment", "武器配件", "Attachments"},
		{"finish", "金属外观", "Metal finishes"},
		{"camo", "迷彩", "Camouflage"},
	}
	for _, caption := range captions {
		available := ed.combatPartsFor(gun.Item, caption.kind)
		if len(available) == 0 {
			continue
		}
		slotOrder := []int64{}
		bySlot := map[int64][]map[string]any{}
		for _, item := range available {
			slot := ed.combatPartSlot(item, gun.Item)
			if _, seen := bySlot[slot]; !seen {
				slotOrder = append(slotOrder, slot)
			}
			bySlot[slot] = append(bySlot[slot], item)
		}
		for _, slot := range slotOrder {
			candidates := bySlot[slot]
			choices := make([]any, 0, len(candidates))
			for _, item := range candidates {
				idRaw, _ := asInt(item["id"])
				id := toUint32(idRaw)
				choices = append(choices, map[string]any{
					"value": int64(id),
					"label": ed.combatEquipmentLabel(int64(id)),
					"image": ed.combatVisualItem("weapon", int64(id), false)["image"],
				})
			}
			firstRaw, _ := asInt(candidates[0]["id"])
			fields := []map[string]any{
				d.editField("item", d.translated("配件或外观", "Equipment"), int64(toUint32(firstRaw)), d.withChoices(choices)),
				d.editField("equip", d.translated("添加后立即装备", "Equip after adding"), caption.kind == "camo"),
			}
			actions := []map[string]any{
				ed.combatAction("combat_part_add", "添加或更换", "Add or change", body, fields, true),
			}
			rows = append(rows, d.row(
				d.translated(caption.zh, caption.en),
				d.Name(uint32(slot)),
				rowOptions{
					actions:     actions,
					category:    "可添加 / Available",
					hasCategory: true,
				},
			))
		}
	}
	return rows, nil
}

// viewCombat dispatches the five combat sections.
func (ed *editor) viewCombat(section string, query map[string]string) ([]map[string]any, []map[string]any, error) {
	var rows []map[string]any
	var tools []map[string]any
	var err error
	switch section {
	case "ammo":
		if ed.combatCatalogue().empty() {
			rows, tools, err = ed.combatAmmoFallbackRows()
			return rows, tools, err
		}
		rows, err = ed.combatAmmoRows()
		if err == nil {
			tools, err = ed.combatTools("ammo")
		}
	case "weapons":
		if ed.combatCatalogue().empty() {
			rows, tools, err = ed.combatWeaponFallbackRows()
			return rows, tools, err
		}
		rows, err = ed.combatWeaponRows()
		if err == nil {
			tools, err = ed.combatTools("weapons")
		}
	case "weaponadd":
		if ed.combatCatalogue().empty() {
			rows, tools, err = ed.combatWeaponAddFallbackRows()
			return rows, tools, err
		}
		rows, err = ed.combatCatalogueRows()
		if err == nil {
			tools, err = ed.combatTools("weaponadd")
		}
	case "weaponvariants":
		rows, err = ed.combatVariantRows()
		if err == nil {
			tools, err = ed.combatTools("weaponvariants")
		}
	case "weaponparts":
		rows, err = ed.combatEquipmentRows(query)
		if err == nil {
			tools, err = ed.combatTools("weaponparts")
		}
	default:
		return nil, nil, newErr("bad_request")
	}
	if err != nil {
		return nil, nil, err
	}
	return rows, tools, nil
}

// ---------- apply: cases from game_combat.dart ----------

// combatActionMustBeExperimental mirrors the legacy allow-list: only these
// three actions may run without the frontend's experimental confirmation.
func combatActionNeedsExperimental(action string) bool {
	switch action {
	case "combat_ammo_set", "combat_ammo_refill", "combat_equip":
		return false
	}
	return true
}

// applyCombat ports _combatApply and the fallback ammo_* / weapon_add_to cases.
func (ed *editor) applyCombat(v map[string]any, action string) (bool, error) {
	isCombat := strings.HasPrefix(action, "combat_")
	isFallback := false
	switch action {
	case "ammo_set", "ammo_refill", "ammo_add", "ammo_add_all", "weapon_add_to":
		isFallback = true
	}
	if !isCombat && !isFallback {
		return false, nil
	}
	var handled bool
	var err error
	if isCombat {
		handled, err = ed.applyCombatAction(v, action)
	} else {
		handled, err = ed.applyCombatFallback(v, action)
	}
	if err != nil {
		// The Dart sidecar builds a fresh editor for each apply request and only
		// commits slot bytes after every operation succeeds; drop in-memory tree
		// changes so a failed action cannot leak into later views/exports.
		ed.combatRollback()
		return handled, err
	}
	return handled, nil
}

func (ed *editor) applyCombatAction(v map[string]any, action string) (bool, error) {
	if ed.combatCatalogue().empty() {
		return false, nil
	}
	if err := ed.combatValidateInventory(); err != nil {
		return true, err
	}
	if combatActionNeedsExperimental(action) {
		if flag, _ := v["experimental"].(bool); !flag {
			return true, newErr("bad_value", "请确认实验选项")
		}
	}
	switch action {
	case "combat_weapon_add", "combat_weapons_all":
		if err := ed.combatAddWeapons(v, action == "combat_weapons_all"); err != nil {
			return true, err
		}
	case "combat_ammo_set", "combat_ammo_add":
		if err := ed.combatApplyAmmo(v, action == "combat_ammo_add"); err != nil {
			return true, err
		}
	case "combat_ammo_refill", "combat_ammo_missing":
		if err := ed.combatApplyAmmoRefill(v, action == "combat_ammo_missing"); err != nil {
			return true, err
		}
	case "combat_part_add":
		gun, err := ed.combatGun(v)
		if err != nil {
			return true, err
		}
		item, err := intField(v, "item", nil, nil)
		if err != nil {
			return true, err
		}
		equip, _ := v["equip"].(bool)
		if err := ed.combatAddPart(gun, item, equip, true); err != nil {
			return true, err
		}
	case "combat_variant_give":
		group, err := intField(v, "group", nil, nil)
		if err != nil {
			return true, err
		}
		weapon, err := intField(v, "weapon", nil, nil)
		if err != nil {
			return true, err
		}
		if err := ed.combatAddWeapon(group, weapon); err != nil {
			return true, err
		}
		guns, err := ed.combatGuns(&group)
		if err != nil {
			return true, err
		}
		var gun *InvRecord
		for i := range guns {
			if int64(guns[i].Item) == weapon {
				gun = &guns[i]
				break
			}
		}
		if gun == nil {
			return true, newErr("layout_changed")
		}
		kit, err := intField(v, "kit", nil, nil)
		if err != nil {
			return true, err
		}
		if err := ed.combatAddPart(*gun, kit, true, true); err != nil {
			return true, err
		}
	case "combat_equip":
		gun, err := ed.combatGun(v)
		if err != nil {
			return true, err
		}
		uid, err := intField(v, "partUid", nil, nil)
		if err != nil {
			return true, err
		}
		kits, err := ed.inv.children(gun.Group, gun.UID)
		if err != nil {
			return true, err
		}
		allowed := map[int64]bool{}
		for _, kit := range kits {
			allowed[kit.UID] = true
			parts, err := ed.inv.children(kit.Group, kit.UID)
			if err != nil {
				return true, err
			}
			for _, part := range parts {
				allowed[part.UID] = true
			}
		}
		if !allowed[uid] {
			return true, newErr("bad_request")
		}
		row, err := ed.inv.record(gun.Group, uid)
		if err != nil {
			return true, err
		}
		if err := ed.combatEquip(row); err != nil {
			return true, err
		}
	case "combat_remove_part":
		gun, err := ed.combatGun(v)
		if err != nil {
			return true, err
		}
		uid, err := intField(v, "partUid", nil, nil)
		if err != nil {
			return true, err
		}
		if err := ed.combatRemoveEquipment(gun, uid); err != nil {
			return true, err
		}
	case "combat_reset":
		gun, err := ed.combatGun(v)
		if err != nil {
			return true, err
		}
		if err := ed.combatReset(gun); err != nil {
			return true, err
		}
	case "combat_standout":
		kit, err := intField(v, "kit", nil, nil)
		if err != nil {
			return true, err
		}
		if err := ed.combatStandout(kit); err != nil {
			return true, err
		}
	case "combat_variants_all", "combat_parts_all":
		if err := ed.combatApplyPartsAll(v, action == "combat_variants_all"); err != nil {
			return true, err
		}
	case "combat_unlock_variants":
		if err := ed.combatUnlockVariants(); err != nil {
			return true, err
		}
	case "combat_copy":
		if err := ed.combatCopy(v); err != nil {
			return true, err
		}
	default:
		return false, nil
	}
	if err := ed.combatBudget(); err != nil {
		return true, err
	}
	return true, nil
}

// combatAddWeapons handles combat_weapon_add / combat_weapons_all.
func (ed *editor) combatAddWeapons(v map[string]any, all bool) error {
	owners, err := ed.combatRecipients(v)
	if err != nil {
		return err
	}
	var ids []int64
	if all {
		for _, entry := range ed.combatCatalogue().weapons {
			if entry.Value["complete"] != true {
				continue
			}
			if id, ok := asInt(entry.Value["id"]); ok {
				ids = append(ids, id)
			}
		}
	} else {
		id, err := intField(v, "weapon", nil, nil)
		if err != nil {
			return err
		}
		ids = []int64{id}
	}
	for _, owner := range owners {
		for _, id := range ids {
			if err := ed.combatAddWeapon(owner.Group, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// combatApplyAmmo handles combat_ammo_set / combat_ammo_add.
func (ed *editor) combatApplyAmmo(v map[string]any, onlyMissing bool) error {
	owners, err := ed.combatRecipients(v)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		item, err := intField(v, "item", nil, nil)
		if err != nil {
			return err
		}
		value, err := intField(v, "value", nil, nil)
		if err != nil {
			return err
		}
		if err := ed.combatGiveAmmo(owner.Group, item, value, onlyMissing); err != nil {
			return err
		}
	}
	return nil
}

// combatApplyAmmoRefill handles combat_ammo_refill / combat_ammo_missing.
func (ed *editor) combatApplyAmmoRefill(v map[string]any, missing bool) error {
	owners, err := ed.combatRecipients(v)
	if err != nil {
		return err
	}
	special, _ := v["special"].(bool)
	for _, owner := range owners {
		for _, entry := range ed.combatCatalogue().ammo {
			spec := entry.Value
			id, ok := asInt(spec["id"])
			if !ok {
				continue
			}
			rows, err := ed.combatAmmoRowsFor(owner.Group, id)
			if err != nil {
				return err
			}
			if missing {
				if len(rows) > 0 {
					continue
				}
				if spec["standard"] != true && !special {
					continue
				}
				if requires, _ := spec["requires"].([]any); len(requires) > 0 {
					continue
				}
				full, _ := asInt(spec["full"])
				if err := ed.combatGiveAmmo(owner.Group, id, full, true); err != nil {
					return err
				}
				continue
			}
			if len(rows) == 0 {
				continue
			}
			if len(rows) > 1 {
				// Dart's rows.single throws StateError here; the intended check is
				// the same duplicate-ammo layout guard used by _combatGiveAmmo.
				return newErr("layout_changed", "同一种弹药存在多条记录")
			}
			full, _ := asInt(spec["full"])
			target := rows[0].Amount
			if full > target {
				target = full
			}
			if err := ed.combatGiveAmmo(owner.Group, id, target, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// combatAddWeapon ports _combatAddWeapon.
func (ed *editor) combatAddWeapon(group int64, id int64) error {
	guns, err := ed.combatGuns(&group)
	if err != nil {
		return err
	}
	for _, gun := range guns {
		if int64(gun.Item) == id {
			return nil
		}
	}
	spec := ed.combatWeaponSpec(id)
	if len(spec) == 0 || spec["complete"] != true {
		return newErr("bad_value", "此武器暂无完整可用配置")
	}
	recipients, err := ed.combatRecipients(map[string]any{"group": group})
	if err != nil {
		return err
	}
	if len(recipients) != 1 {
		return newErr("layout_changed")
	}
	owner := recipients[0]
	children, err := ed.inv.children(group, owner.Root)
	if err != nil {
		return err
	}
	containerItem := hashName("weapon_container")
	var containers []InvRecord
	for _, child := range children {
		if child.Table == mainTable && child.Item == containerItem {
			containers = append(containers, child)
		}
	}
	if len(containers) != 1 {
		return newErr("layout_changed", "角色没有可用武器容器")
	}
	thrown := spec["thrown"] == true
	invOwner, err := ed.combatGroupOwner(group)
	if err != nil {
		return err
	}
	damageFirst, damageSecond := int64(0), int64(0)
	if damage, ok := spec["damage"].([]any); ok && len(damage) >= 2 {
		damageFirst, _ = asInt(damage[0])
		damageSecond, _ = asInt(damage[1])
	}
	slotName := "slotid_owned_weapons_0"
	locations := invOwner
	sources := int64(0)
	if thrown {
		slotName = "slotid_unowned_weapons_0"
		locations = invOwner
		sources = 0
	} else {
		locations = 0
		sources = invOwner
	}
	node := map[string]any{
		"table": combatWeaponTable,
		"item":  id,
		"slot":  int64(hashName(slotName)),
		"qty":   int64(1),
		"flag":  false,
		"extra": map[string]any{
			cwDamage:    damageFirst,
			cwAttach:    int64(0xffffffff),
			cwMode:      damageSecond,
			cwLocations: locations,
			cwSources:   sources,
			cwFavourite: true,
			cwAvailable: true,
			cwSpecial:   false,
		},
		"children": combatNodesAny(combatFactoryNodes(spec)),
	}
	if err := ed.combatInsert(group, containers[0].UID, []map[string]any{node}); err != nil {
		return err
	}
	if !thrown {
		if err := ed.combatHistoryAdd(group, id); err != nil {
			return err
		}
	}
	if ammo, ok := spec["ammo"].([]any); ok && len(ammo) >= 2 {
		ammoItem, _ := asInt(ammo[0])
		ammoAmount, _ := asInt(ammo[1])
		if err := ed.combatGiveAmmo(group, ammoItem, ammoAmount, true); err != nil {
			return err
		}
	}
	if err := ed.combatDiscover(id); err != nil {
		return err
	}
	return ed.combatBudget()
}

// combatGroupOwner reads (inventory.groups[group][ownerCol] as int) & 0xffffffff.
func (ed *editor) combatGroupOwner(group int64) (int64, error) {
	groups, err := ed.inv.groups()
	if err != nil {
		return 0, err
	}
	if group < 0 || int(group) >= len(groups) {
		return 0, newErr("layout_changed")
	}
	gm, ok := groups[group].(map[string]any)
	if !ok {
		return 0, newErr("layout_changed")
	}
	ownerRaw, ok := asInt(gm[ownerCol])
	if !ok {
		return 0, newErr("layout_changed")
	}
	return int64(toUint32(ownerRaw)), nil
}

// combatGiveAmmo ports _combatGiveAmmo.
func (ed *editor) combatGiveAmmo(group int64, item int64, amount int64, onlyMissing bool) error {
	spec := ed.combatAmmoSpec(item)
	if len(spec) == 0 {
		return newErr("bad_value", "未知弹药类型")
	}
	requires, _ := spec["requires"].([]any)
	if len(requires) > 0 {
		guns, err := ed.combatGuns(&group)
		if err != nil {
			return err
		}
		satisfied := false
		for _, gun := range guns {
			for _, req := range requires {
				if n, ok := asInt(req); ok && int64(gun.Item) == n {
					satisfied = true
					break
				}
			}
			if satisfied {
				break
			}
		}
		if !satisfied {
			return newErr("bad_value", "此类投掷弹药需要先添加对应武器")
		}
	}
	rows, err := ed.combatAmmoRowsFor(group, item)
	if err != nil {
		return err
	}
	if len(rows) > 1 {
		return newErr("layout_changed", "同一种弹药存在多条记录")
	}
	maxRaw, _ := asInt(spec["max"])
	maximum := maxRaw
	if len(rows) > 0 && rows[0].Amount > maximum {
		maximum = rows[0].Amount
	}
	if amount < 0 || amount > maximum {
		return newErr("bad_value", fmt.Sprintf("弹药数量应为 0–%d", maximum))
	}
	if len(rows) > 0 {
		if !onlyMissing {
			return ed.inv.setAmount(rows[0], amount)
		}
		return nil
	}
	if amount == 0 {
		return nil
	}
	root, found, err := ed.inv.characterRoot(group)
	if err != nil {
		return err
	}
	if !found {
		return newErr("layout_changed")
	}
	node := map[string]any{
		"table": mainTable,
		"item":  item,
		"slot":  int64(hashName("slotid_ammo")),
		"qty":   amount,
		"flag":  false,
	}
	if err := ed.combatInsert(group, root, []map[string]any{node}); err != nil {
		return err
	}
	return ed.combatBudget()
}

// combatAddPart ports _combatAddPart.
func (ed *editor) combatAddPart(gun InvRecord, item int64, equip, unlock bool) error {
	part := ed.combatEquipmentSpec(item)
	spec := ed.combatWeaponSpec(int64(gun.Item))
	applies := false
	if weapons, ok := part["weapons"].([]any); ok {
		for _, raw := range weapons {
			if n, ok := asInt(raw); ok && toUint32(n) == gun.Item {
				applies = true
				break
			}
		}
	}
	if len(part) == 0 || !applies {
		return newErr("bad_value", "该配件不适用于所选武器")
	}
	isKit := toString(part["kind"]) == "weapon_kit"
	base, err := ed.combatBaseKit(gun)
	if err != nil {
		return err
	}
	parent := gun.UID
	if !isKit {
		if base == nil {
			return newErr("bad_value", "此武器缺少标准套件，请先恢复标准配置")
		}
		parent = base.UID
	}
	slot := ed.combatPartSlot(part, gun.Item)
	children, err := ed.inv.children(gun.Group, parent)
	if err != nil {
		return err
	}
	var existing *InvRecord
	for i := range children {
		if int64(children[i].Item) == item && int64(children[i].Slot) == slot {
			existing = &children[i]
			break
		}
	}
	if existing != nil {
		if equip {
			if err := ed.combatEquip(*existing); err != nil {
				return err
			}
		}
		if isKit && unlock {
			if err := ed.combatUnlockVariants(); err != nil {
				return err
			}
		}
		return nil
	}
	if toString(part["kind"]) == "camo" {
		factory := combatFactoryPairs(spec)
		for _, old := range children {
			if int64(old.Slot) != slot {
				continue
			}
			for _, pair := range factory {
				if pair[0] == int64(old.Item) {
					return newErr("bad_value", "不能移除标准套件的原厂迷彩")
				}
			}
			if err := ed.combatRemoveSubtree(old.Group, old.UID); err != nil {
				return err
			}
		}
		children, err = ed.inv.children(gun.Group, parent)
		if err != nil {
			return err
		}
	}
	fit := equip
	if !fit {
		anyEquipped := false
		for _, child := range children {
			if int64(child.Slot) != slot {
				continue
			}
			equipped, err := ed.combatEquipped(child)
			if err != nil {
				return err
			}
			if equipped {
				anyEquipped = true
				break
			}
		}
		fit = !anyEquipped
	}
	node := map[string]any{
		"table": mainTable,
		"item":  item,
		"slot":  slot,
		"qty":   int64(1),
		"flag":  fit,
	}
	if isKit {
		if kitRaw, has := spec["kit"]; has && kitRaw != nil {
			if kitID, ok := asInt(kitRaw); ok && kitID == item {
				factoryNodes := combatFactoryNodes(spec)
				if len(factoryNodes) == 1 {
					if childList, ok := factoryNodes[0]["children"].([]any); ok {
						node["children"] = childList
					}
				}
			}
		}
	}
	if err := ed.combatInsert(gun.Group, parent, []map[string]any{node}); err != nil {
		return err
	}
	after, err := ed.inv.children(gun.Group, parent)
	if err != nil {
		return err
	}
	var inserted *InvRecord
	for i := range after {
		if int64(after[i].Item) == item && int64(after[i].Slot) == slot {
			if inserted != nil {
				return newErr("layout_changed")
			}
			inserted = &after[i]
		}
	}
	if inserted == nil {
		return newErr("layout_changed")
	}
	if fit {
		if err := ed.combatEquip(*inserted); err != nil {
			return err
		}
	}
	if isKit && unlock {
		if err := ed.combatUnlockVariants(); err != nil {
			return err
		}
	}
	return ed.combatBudget()
}

// combatRemoveEquipment ports _combatRemoveEquipment.
func (ed *editor) combatRemoveEquipment(gun InvRecord, uid int64) error {
	row, err := ed.inv.record(gun.Group, uid)
	if err != nil {
		return err
	}
	spec := ed.combatWeaponSpec(int64(gun.Item))
	kits, err := ed.inv.children(gun.Group, gun.UID)
	if err != nil {
		return err
	}
	isKit := false
	for _, kit := range kits {
		if kit.UID == uid {
			isKit = true
			break
		}
	}
	base, err := ed.combatBaseKit(gun)
	if err != nil {
		return err
	}
	reject := func() error {
		return newErr("bad_value", "只能移除该武器的外观套件或标准套件中的附加配件")
	}
	if row.Table != mainTable {
		return reject()
	}
	if !isKit {
		rowParent, hasRowParent, err := ed.combatParent(row)
		if err != nil {
			return err
		}
		matches := false
		if base == nil {
			matches = !hasRowParent
		} else {
			matches = hasRowParent && rowParent == base.UID
		}
		if !matches {
			return reject()
		}
	}
	if isKit {
		rowMatchesKit := false
		if kitRaw, has := spec["kit"]; has && kitRaw != nil {
			if kitID, ok := asInt(kitRaw); ok && int64(row.Item) == kitID {
				rowMatchesKit = true
			}
		}
		if rowMatchesKit {
			return newErr("bad_value", "不能移除标准套件、已拾取的奖励或最后一套配置")
		}
		found, err := ed.combatFoundKit(row)
		if err != nil {
			return err
		}
		if found || len(kits) <= 1 {
			return newErr("bad_value", "不能移除标准套件、已拾取的奖励或最后一套配置")
		}
	}
	if !isKit {
		for _, pair := range combatFactoryPairs(spec) {
			if pair[0] == int64(row.Item) && pair[1] == int64(row.Slot) {
				return newErr("bad_value", "原厂配件不能移除，请选择替换或恢复标准配置")
			}
		}
	}
	parent, has, err := ed.combatParent(row)
	if err != nil {
		return err
	}
	if !has {
		return newErr("layout_changed")
	}
	wasEquipped, err := ed.combatEquipped(row)
	if err != nil {
		return err
	}
	slot := row.Slot
	if err := ed.combatRemoveSubtree(row.Group, row.UID); err != nil {
		return err
	}
	fresh, err := ed.inv.children(gun.Group, parent)
	if err != nil {
		return err
	}
	remaining := make([]InvRecord, 0, len(fresh))
	for _, r := range fresh {
		if r.Slot == slot {
			remaining = append(remaining, r)
		}
	}
	if wasEquipped && len(remaining) > 0 {
		factory := combatFactoryPairs(spec)
		var preferred *InvRecord
		for i := range remaining {
			r := remaining[i]
			if isKit {
				if kitRaw, has := spec["kit"]; has && kitRaw != nil {
					if kitID, ok := asInt(kitRaw); ok && int64(r.Item) == kitID {
						preferred = &remaining[i]
						break
					}
				}
				continue
			}
			for _, pair := range factory {
				if pair[0] == int64(r.Item) {
					preferred = &remaining[i]
					break
				}
			}
			if preferred != nil {
				break
			}
		}
		if preferred == nil {
			preferred = &remaining[0]
		}
		if err := ed.combatEquip(*preferred); err != nil {
			return err
		}
	}
	return nil
}

// combatReset ports _combatReset.
func (ed *editor) combatReset(gun InvRecord) error {
	spec := ed.combatWeaponSpec(int64(gun.Item))
	kitRaw, hasKit := spec["kit"]
	if !hasKit || kitRaw == nil {
		return newErr("bad_value", "该武器没有标准套件")
	}
	if kitID, ok := asInt(kitRaw); ok && kitID == 0 {
		return newErr("bad_value", "该武器没有标准套件")
	}
	base, err := ed.combatBaseKit(gun)
	if err != nil {
		return err
	}
	kits, err := ed.inv.children(gun.Group, gun.UID)
	if err != nil {
		return err
	}
	for _, kit := range kits {
		if base != nil && kit.UID == base.UID {
			continue
		}
		found, err := ed.combatFoundKit(kit)
		if err != nil {
			return err
		}
		if found {
			if err := ed.combatFlag(kit, false); err != nil {
				return err
			}
		} else if err := ed.combatRemoveSubtree(kit.Group, kit.UID); err != nil {
			return err
		}
	}
	if base == nil {
		if err := ed.combatInsert(gun.Group, gun.UID, combatFactoryNodes(spec)); err != nil {
			return err
		}
		updated, err := ed.inv.record(gun.Group, gun.UID)
		if err != nil {
			return err
		}
		base, err = ed.combatBaseKit(updated)
		if err != nil {
			return err
		}
	}
	if base == nil {
		return newErr("layout_changed")
	}
	factory := combatFactoryPairs(spec)
	seen := map[int64]bool{}
	parts, err := ed.inv.children(gun.Group, base.UID)
	if err != nil {
		return err
	}
	for _, part := range parts {
		inFactory := false
		for _, pair := range factory {
			if pair[0] == int64(part.Item) && pair[1] == int64(part.Slot) {
				inFactory = true
				break
			}
		}
		remove := !inFactory
		if !remove {
			if seen[int64(part.Item)] {
				remove = true
			} else {
				seen[int64(part.Item)] = true
			}
		}
		if remove {
			if err := ed.combatRemoveSubtree(part.Group, part.UID); err != nil {
				return err
			}
		}
	}
	for _, pair := range factory {
		children, err := ed.inv.children(gun.Group, base.UID)
		if err != nil {
			return err
		}
		existing := false
		for _, child := range children {
			if int64(child.Item) == pair[0] && int64(child.Slot) == pair[1] {
				existing = true
				break
			}
		}
		if existing {
			continue
		}
		node := map[string]any{
			"table": mainTable,
			"item":  pair[0],
			"slot":  pair[1],
			"qty":   int64(1),
			"flag":  true,
		}
		if err := ed.combatInsert(gun.Group, base.UID, []map[string]any{node}); err != nil {
			return err
		}
	}
	baseRow, err := ed.inv.record(gun.Group, base.UID)
	if err != nil {
		return err
	}
	if err := ed.combatEquip(baseRow); err != nil {
		return err
	}
	slots := map[int64]bool{}
	partsNow, err := ed.inv.children(gun.Group, base.UID)
	if err != nil {
		return err
	}
	for _, part := range partsNow {
		flag := !slots[int64(part.Slot)]
		slots[int64(part.Slot)] = true
		if err := ed.combatFlag(part, flag); err != nil {
			return err
		}
	}
	return ed.combatBudget()
}

// combatStandout ports _combatStandout.
func (ed *editor) combatStandout(kit int64) error {
	award := ed.combatCatalogue().awardMap[strconv.FormatInt(kit, 10)]
	if len(award) == 0 {
		return newErr("bad_value", "未知奖励套件")
	}
	owners, err := ed.combatOwners(-1)
	if err != nil {
		return err
	}
	if len(owners) == 0 {
		return newErr("layout_changed")
	}
	weapon, _ := asInt(award["weapon"])
	awardID, hasAward := asInt(award["award"])
	if !hasAward {
		return newErr("layout_changed")
	}
	for _, owner := range owners {
		group := owner.Group
		if err := ed.combatAddWeapon(group, weapon); err != nil {
			return err
		}
		guns, err := ed.combatGuns(&group)
		if err != nil {
			return err
		}
		var gun *InvRecord
		for i := range guns {
			if int64(guns[i].Item) == weapon {
				gun = &guns[i]
				break
			}
		}
		if gun == nil {
			return newErr("layout_changed")
		}
		if err := ed.combatAddPart(*gun, kit, true, true); err != nil {
			return err
		}
		if err := ed.combatRecordAward(group, toUint32(awardID)); err != nil {
			return err
		}
	}
	return nil
}

// combatApplyPartsAll handles combat_variants_all / combat_parts_all.
func (ed *editor) combatApplyPartsAll(v map[string]any, variants bool) error {
	owners, err := ed.combatRecipients(v)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		group := owner.Group
		guns, err := ed.combatGuns(&group)
		if err != nil {
			return err
		}
		for _, gun := range guns {
			spec := ed.combatWeaponSpec(int64(gun.Item))
			for _, part := range ed.combatPartsFor(gun.Item, "") {
				kind := toString(part["kind"])
				partRaw, ok := asInt(part["id"])
				if !ok {
					continue
				}
				if variants {
					if kind != "weapon_kit" {
						continue
					}
					if kitRaw, has := spec["kit"]; has && kitRaw != nil {
						if kitID, ok := asInt(kitRaw); ok && partRaw == kitID {
							continue
						}
					}
				} else {
					if kind != "attachment" && kind != "finish" {
						continue
					}
					base, err := ed.combatBaseKit(gun)
					if err != nil {
						return err
					}
					if base == nil {
						continue
					}
				}
				record, err := ed.inv.record(gun.Group, gun.UID)
				if err != nil {
					return err
				}
				if err := ed.combatAddPart(record, partRaw, false, false); err != nil {
					return err
				}
			}
		}
	}
	return ed.combatUnlockVariants()
}

// combatCopy ports _combatCopy.
func (ed *editor) combatCopy(v map[string]any) error {
	donor, err := ed.combatGun(map[string]any{"group": v["sourceGroup"], "uid": v["sourceUid"]})
	if err != nil {
		return combatStage("donor", err)
	}
	destination, err := intField(v, "group", nil, nil)
	if err != nil {
		return combatStage("destination", err)
	}
	if destination < 0 {
		return newErr("bad_value", "请选择接收武器的另一角色")
	}
	destOwners, err := ed.combatOwners(destination)
	if err != nil {
		return combatStage("owners", err)
	}
	if len(destOwners) == 0 {
		return newErr("bad_value", "请选择接收武器的另一角色")
	}
	destGuns, err := ed.combatGuns(&destination)
	if err != nil {
		return combatStage("destGuns", err)
	}
	for _, gun := range destGuns {
		if gun.Item == donor.Item {
			return nil
		}
	}
	count := 0
	var copyChildren func(uid int64) ([]map[string]any, error)
	copyChildren = func(uid int64) ([]map[string]any, error) {
		children, err := ed.inv.children(donor.Group, uid)
		if err != nil {
			return nil, combatStage("copyChildren", err)
		}
		nodes := make([]map[string]any, 0, len(children))
		for _, child := range children {
			count++
			if count > 512 || child.Table != mainTable || len(ed.combatEquipmentSpec(int64(child.Item))) == 0 {
				return nil, newErr("bad_value", "该武器包含无法复制的内容")
			}
			equipped, err := ed.combatEquipped(child)
			if err != nil {
				return nil, combatStage("equipped", err)
			}
			grand, err := copyChildren(child.UID)
			if err != nil {
				return nil, combatStage("copyGrand", err)
			}
			nodes = append(nodes, map[string]any{
				"table":    mainTable,
				"item":     int64(child.Item),
				"slot":     int64(child.Slot),
				"qty":      child.Amount,
				"flag":     equipped,
				"children": combatNodesAny(grand),
			})
		}
		return nodes, nil
	}
	childrenNodes, err := copyChildren(donor.UID)
	if err != nil {
		return combatStage("copyChildren", err)
	}
	if err := ed.combatAddWeapon(destination, int64(donor.Item)); err != nil {
		return combatStage("addWeapon", err)
	}
	createdGuns, err := ed.combatGuns(&destination)
	if err != nil {
		return combatStage("createdGuns", err)
	}
	var created *InvRecord
	for i := range createdGuns {
		if createdGuns[i].Item == donor.Item {
			if created != nil {
				return newErr("layout_changed")
			}
			created = &createdGuns[i]
		}
	}
	if created == nil {
		return newErr("layout_changed")
	}
	factoryChildren, err := ed.inv.children(created.Group, created.UID)
	if err != nil {
		return combatStage("factoryChildren", err)
	}
	for _, child := range factoryChildren {
		if err := ed.combatRemoveSubtree(child.Group, child.UID); err != nil {
			return combatStage("removeChild", err)
		}
	}
	if len(childrenNodes) > 0 {
		if err := ed.combatInsert(created.Group, created.UID, childrenNodes); err != nil {
			return combatStage("insertChildren", err)
		}
	}
	if err := ed.combatUnlockVariants(); err != nil {
		return combatStage("unlockVariants", err)
	}
	if err := ed.combatBudget(); err != nil {
		return combatStage("budget", err)
	}
	return nil
}

func combatStage(stage string, err error) error {
	if engineErr, ok := err.(*EngineError); ok {
		detail := engineErr.Detail
		if detail != "" {
			detail = stage + ": " + detail
		} else {
			detail = stage
		}
		return &EngineError{Code: engineErr.Code, Detail: detail}
	}
	return err
}

// ---------- fallback actions from game_editor.dart ----------

func (ed *editor) applyCombatFallback(v map[string]any, action string) (bool, error) {
	switch action {
	case "ammo_set":
		return true, ed.combatAmmoSetFallback(v)
	case "ammo_refill":
		return true, ed.refillAmmo()
	case "ammo_add", "ammo_add_all":
		return true, ed.combatAmmoAddFallback(v, action == "ammo_add")
	case "weapon_add_to":
		return true, ed.combatWeaponAddTo(v)
	}
	return false, nil
}

// refillAmmo is the migrated ammo_refill action (also used by "fill").
func (ed *editor) refillAmmo() error {
	if err := ed.combatRefillOwnedAmmo(); err != nil {
		ed.combatRollback()
		return err
	}
	return nil
}

// combatRefillOwnedAmmo ports the ammo_refill branch: every inventory row that
// is an ammo type in research.AMMO is raised to its capacity.
func (ed *editor) combatRefillOwnedAmmo() error {
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	defs := ed.data.Map("research", "AMMO")
	for _, r := range records {
		specRaw, has := defs[strconv.FormatInt(int64(r.Item), 10)]
		if !has || specRaw == nil {
			continue
		}
		spec, ok := specRaw.([]any)
		if !ok || len(spec) < 2 {
			continue
		}
		capacity, ok := asInt(spec[1])
		if !ok {
			continue
		}
		if r.Table == mainTable && capacity > r.Amount {
			if err := ed.inv.setAmount(r, capacity); err != nil {
				return err
			}
		}
	}
	return nil
}

// combatAmmoSetFallback ports the legacy ammo_set case.
func (ed *editor) combatAmmoSetFallback(v map[string]any) error {
	records, err := ed.inv.records()
	if err != nil {
		return err
	}
	var rows []InvRecord
	var groupVal, itemVal int64
	groupSet, itemSet := false, false
	for _, r := range records {
		if !groupSet {
			groupVal, err = intField(v, "group", nil, nil)
			if err != nil {
				return err
			}
			groupSet = true
		}
		if r.Group != groupVal {
			continue
		}
		if !itemSet {
			itemVal, err = intField(v, "item", nil, nil)
			if err != nil {
				return err
			}
			itemSet = true
		}
		if int64(r.Item) != itemVal || r.Table != mainTable {
			continue
		}
		rows = append(rows, r)
	}
	if len(rows) != 1 {
		return newErr("selection_changed")
	}
	specRaw, has := ed.data.Map("research", "AMMO")[strconv.FormatInt(int64(rows[0].Item), 10)]
	spec, _ := specRaw.([]any)
	if !has || len(spec) < 2 {
		return newErr("bad_request")
	}
	capacity, _ := asInt(spec[1])
	maximum := maxInt64Of(capacity, rows[0].Amount)
	minimum := int64(0)
	value, err := intField(v, "value", &minimum, &maximum)
	if err != nil {
		return err
	}
	return ed.inv.setAmount(rows[0], value)
}

// combatAmmoAddFallback ports the ammo_add / ammo_add_all cases.
func (ed *editor) combatAmmoAddFallback(v map[string]any, single bool) error {
	defs := ed.combatResearchAmmo()
	places, err := ed.inv.places("pocket")
	if err != nil {
		return err
	}
	slotHash := hashName("slotid_ammo")
	for _, p := range places {
		if single {
			groupVal, err := intField(v, "group", nil, nil)
			if err != nil {
				return err
			}
			if p.Group != groupVal {
				continue
			}
		}
		for _, def := range defs {
			capacity, ok := asInt(def.Spec[1])
			if !ok || capacity <= 0 {
				continue
			}
			if single {
				itemVal, err := intField(v, "item", nil, nil)
				if err != nil {
					return err
				}
				if def.Item != itemVal {
					continue
				}
			}
			records, err := ed.inv.records()
			if err != nil {
				return err
			}
			exists := false
			for _, r := range records {
				if r.Group == p.Group && int64(r.Item) == def.Item {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			qty := capacity
			if single {
				minimum := int64(1)
				qty, err = intField(v, "value", &minimum, &capacity)
				if err != nil {
					return err
				}
			}
			node := map[string]any{
				"table": mainTable,
				"item":  def.Item,
				"slot":  int64(slotHash),
				"qty":   qty,
				"flag":  false,
			}
			if err := ed.combatInsert(p.Group, p.Root, []map[string]any{node}); err != nil {
				return err
			}
		}
	}
	return nil
}

// combatWeaponCharacters ports _weaponCharacters: each character's
// weapon_container row (the insertion parent for weapon_add_to).
func (ed *editor) combatWeaponCharacters() ([]place, error) {
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	container := hashName("weapon_container")
	var out []place
	for _, r := range records {
		if r.Table != mainTable || r.Item != container {
			continue
		}
		if r.Group < 0 || int(r.Group) >= len(groups) {
			continue
		}
		gm, ok := groups[r.Group].(map[string]any)
		if !ok {
			continue
		}
		ownerRaw, ok := asInt(gm[ownerCol])
		if !ok {
			continue
		}
		name, ok := characterName(ownerRaw)
		if !ok {
			continue
		}
		out = append(out, place{Group: r.Group, Root: r.UID, Label: name})
	}
	return out, nil
}

// combatWeaponAddTo ports the weapon_add_to case (_addWeapon).
func (ed *editor) combatWeaponAddTo(v map[string]any) error {
	weapon, err := intField(v, "weapon", nil, nil)
	if err != nil {
		return err
	}
	group, err := intField(v, "group", nil, nil)
	if err != nil {
		return err
	}
	return ed.combatLegacyAddWeapon(weapon, group)
}

func (ed *editor) combatLegacyAddWeapon(id, selectedGroup int64) error {
	var spec []any
	for _, raw := range ed.data.List("weapon_add_data", "WEAPONS") {
		row, ok := raw.([]any)
		if !ok || len(row) < 1 {
			continue
		}
		if first, ok := asInt(row[0]); ok && first == id {
			spec = row
			break
		}
	}
	if spec == nil {
		return newErr("bad_request")
	}
	characters, err := ed.combatWeaponCharacters()
	if err != nil {
		return err
	}
	var recipients []place
	for _, p := range characters {
		if selectedGroup < 0 || selectedGroup == p.Group {
			recipients = append(recipients, p)
		}
	}
	if len(recipients) == 0 {
		return newErr("layout_changed")
	}
	extraKeys := make([]string, 0, 8)
	for _, raw := range ed.data.List("weapon_add", "EXTRA_KEYS") {
		extraKeys = append(extraKeys, toString(raw))
	}
	for _, p := range recipients {
		records, err := ed.inv.records()
		if err != nil {
			return err
		}
		owned := false
		for _, r := range records {
			if r.Group == p.Group && r.Table == combatWeaponTable && int64(r.Item) == id {
				owned = true
				break
			}
		}
		if owned {
			continue
		}
		owner := int64(0)
		groups, err := ed.inv.groups()
		if err != nil {
			return err
		}
		if p.Group >= 0 && int(p.Group) < len(groups) {
			if gm, ok := groups[p.Group].(map[string]any); ok {
				owner, _ = asInt(gm[ownerCol])
			}
		}
		values := []any{int64(0), int64(0xffffffff), int64(0), int64(0), int64(toUint32(owner)), true, true, false}
		extra := map[string]any{}
		for i, key := range extraKeys {
			if i < len(values) {
				extra[key] = values[i]
			}
		}
		children := []any{}
		if len(spec) > 3 {
			if kitID, ok := asInt(spec[3]); ok && kitID != 0 {
				kitSlot, _ := asInt(spec[4])
				parts := []any{}
				if len(spec) > 5 {
					if list, ok := spec[5].([]any); ok {
						for _, raw := range list {
							pair, ok := raw.([]any)
							if !ok || len(pair) < 2 {
								continue
							}
							partItem, _ := asInt(pair[1])
							partSlot, _ := asInt(pair[0])
							parts = append(parts, map[string]any{
								"table": mainTable,
								"item":  partItem,
								"slot":  partSlot,
								"qty":   int64(1),
								"flag":  true,
							})
						}
					}
				}
				children = append(children, map[string]any{
					"table":    mainTable,
					"item":     kitID,
					"slot":     kitSlot,
					"qty":      int64(1),
					"flag":     true,
					"children": parts,
				})
			}
		}
		node := map[string]any{
			"table":    combatWeaponTable,
			"item":     id,
			"slot":     int64(hashName("slotid_owned_weapons_0")),
			"qty":      int64(1),
			"flag":     false,
			"extra":    extra,
			"children": children,
		}
		if err := ed.combatInsert(p.Group, p.Root, []map[string]any{node}); err != nil {
			return err
		}
		// _addWeapon keeps OwnedWeaponsHistory sorted with hash refs.
		groups, err = ed.inv.groups()
		if err != nil {
			return err
		}
		if p.Group < 0 || int(p.Group) >= len(groups) {
			continue
		}
		gm, ok := groups[p.Group].(map[string]any)
		if !ok {
			continue
		}
		ownedList, ok := gm[combatHistoryCol].([]any)
		if !ok {
			continue
		}
		idSet := map[uint32]bool{}
		for _, entry := range ownedList {
			if rid, err := refID(entry); err == nil {
				idSet[rid] = true
			}
		}
		idSet[toUint32(id)] = true
		ids := make([]uint32, 0, len(idSet))
		for h := range idSet {
			ids = append(ids, h)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		next := make([]any, 0, len(ids))
		for _, h := range ids {
			next = append(next, hashRef(h))
		}
		gm[combatHistoryCol] = next
	}
	return nil
}

// ---------- legacy missing-catalogue view fallbacks ----------
//
// When combat_catalogue.json.gz is not present the legacy editor rendered
// ammo/weapons/weaponadd from the older research / weapon_add tables. These
// branches keep that behaviour available; with the bundled catalogue they are
// never used.

func (ed *editor) combatAmmoFallbackRows() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	ammo := d.Map("research", "AMMO")
	records, err := ed.inv.records()
	if err != nil {
		return nil, nil, err
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	for _, r := range records {
		if r.Table != mainTable {
			continue
		}
		specRaw, has := ammo[strconv.FormatInt(int64(r.Item), 10)]
		if !has {
			continue
		}
		spec, ok := specRaw.([]any)
		if !ok || len(spec) < 2 {
			continue
		}
		capacity, _ := asInt(spec[1])
		cap := maxInt64Of(capacity, r.Amount)
		who := fmt.Sprintf("%d", r.Group)
		if r.Group >= 0 && int(r.Group) < len(groups) {
			if gm, ok := groups[r.Group].(map[string]any); ok {
				if ownerRaw, ok := asInt(gm[ownerCol]); ok {
					if name, ok := characterName(ownerRaw); ok {
						who = name
					}
				}
			}
		}
		actions := []map[string]any{
			d.action("quantity", d.translated("保存", "Save"), map[string]any{"group": r.Group, "uid": r.UID},
				[]map[string]any{
					d.editField("value", d.translated("数量", "Amount"), r.Amount, withRange(int64(1), cap)),
				}, false),
			d.action("ammo_set", d.translated("补满", "Fill"),
				map[string]any{"group": r.Group, "item": int64(r.Item), "value": cap}, nil, false),
		}
		rows = append(rows, d.row(
			d.gameNameWithEnglishLabel(ed.combatAmmoDisplayEnglish(int64(r.Item), toString(spec[0]))),
			fmt.Sprintf("%d / %d · %s", r.Amount, cap, who),
			rowOptions{actions: actions, category: fmt.Sprintf("%d", r.Group), hasCategory: true},
		))
	}
	places, err := ed.inv.places("pocket")
	if err != nil {
		return nil, nil, err
	}
	for _, p := range places {
		for _, def := range ed.combatResearchAmmo() {
			id := def.Item
			spec := def.Spec
			found := false
			for _, r := range records {
				if r.Group == p.Group && int64(r.Item) == id {
					found = true
					break
				}
			}
			if found {
				continue
			}
			capacity, _ := asInt(spec[1])
			if capacity <= 0 {
				continue
			}
			rows = append(rows, d.row(
				d.gameNameWithEnglishLabel(ed.combatAmmoDisplayEnglish(id, toString(spec[0]))),
				fmt.Sprintf("%s · Not owned", p.Label),
				rowOptions{
					actions: []map[string]any{
						d.action("ammo_add", d.translated("添加弹药", "Add ammo"),
							map[string]any{"group": p.Group, "item": id},
							[]map[string]any{
								d.editField("value", d.translated("数量", "Amount"), capacity, withRange(int64(1), capacity)),
							}, true),
					},
					category:    fmt.Sprintf("%d", p.Group),
					hasCategory: true,
				},
			))
		}
	}
	tools := []map[string]any{
		d.action("ammo_refill", d.translated("补满已有弹药", "Refill owned ammo"), nil, nil, false),
		d.action("ammo_add_all", d.translated("添加全部弹药", "Add missing ammo"), nil, nil, true),
	}
	return rows, tools, nil
}

func (ed *editor) combatWeaponAddFallbackRows() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	records, err := ed.inv.records()
	if err != nil {
		return nil, nil, err
	}
	recipients, err := ed.combatWeaponCharacters()
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	for _, rawSpec := range d.List("weapon_add_data", "WEAPONS") {
		spec, ok := rawSpec.([]any)
		if !ok || len(spec) < 3 {
			continue
		}
		weaponID, _ := asInt(spec[0])
		categoryRaw := toString(spec[2])
		category := d.weaponCategoryZh(categoryRaw)
		parts := make([]string, 0, len(recipients))
		for _, p := range recipients {
			mark := "—"
			for _, r := range records {
				if r.Group == p.Group && r.Table == combatWeaponTable && int64(r.Item) == weaponID {
					mark = "√"
					break
				}
			}
			parts = append(parts, fmt.Sprintf("%s: %s", p.Label, mark))
		}
		choices := []any{map[string]any{"value": int64(-1), "label": d.translated("全部", "All")}}
		for _, p := range recipients {
			choices = append(choices, map[string]any{"value": p.Group, "label": p.Label})
		}
		fields := []map[string]any{
			d.editField("group", d.translated("角色", "Character"), int64(-1), d.withChoices(choices)),
		}
		rows = append(rows, d.row(
			toString(spec[1]),
			category+" · "+strings.Join(parts, ", "),
			rowOptions{
				actions: []map[string]any{
					d.action("weapon_add_to", d.translated("添加武器", "Add weapon"),
						map[string]any{"weapon": weaponID}, fields, true),
				},
				category:    categoryRaw,
				hasCategory: true,
			},
		))
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) combatWeaponFallbackRows() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	records, err := ed.inv.records()
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	for _, r := range records {
		if r.Table != combatWeaponTable {
			continue
		}
		rows = append(rows, d.row(
			d.itemTitle(r.Item),
			fmt.Sprintf("%s · %d", d.weaponCategoryZh("Guns"), r.UID),
			rowOptions{
				actions: []map[string]any{
					d.jump("raw", d.translated("查看武器数据", "Inspect weapon data"), map[string]any{
						"block": strconv.FormatUint(uint64(invBlock), 10),
						"path":  combatJSONString([]any{"$0x7a47cb05", "$0xd3f59a5e", "$0x789bdd41", r.Group, r.Table}),
					}),
				},
			},
		))
		containers, err := ed.inv.children(r.Group, r.UID)
		if err != nil {
			return nil, nil, err
		}
		for _, container := range containers {
			parts, err := ed.inv.children(container.Group, container.UID)
			if err != nil {
				return nil, nil, err
			}
			for _, part := range parts {
				options := ed.combatWeaponOptions(part)
				if len(options) == 0 {
					continue
				}
				choices := make([]any, 0, len(options))
				for _, id := range options {
					choices = append(choices, map[string]any{
						"value": id,
						"label": d.itemDisplayEnglish(toUint32(id)),
					})
				}
				rows = append(rows, d.row(
					fmt.Sprintf("%s · %s", d.itemDisplayEnglish(r.Item), d.itemDisplayEnglish(part.Item)),
					d.translated("武器配件", "Weapon part"),
					rowOptions{
						actions: []map[string]any{
							d.action("weapon_part", d.translated("更换配件", "Change part"),
								map[string]any{"group": part.Group, "uid": part.UID},
								[]map[string]any{
									d.editField("part", d.translated("配件", "Part"), int64(part.Item), d.withChoices(choices)),
								}, true),
						},
					},
				))
			}
		}
	}
	return rows, []map[string]any{
		d.jump("weaponadd", d.translated("添加武器", "Add weapons"), nil),
	}, nil
}

// combatWeaponOptions mirrors _weaponOptions from game_advanced.dart (used only
// by the missing-catalogue fallback weapons view).
func (ed *editor) combatWeaponOptions(part InvRecord) []int64 {
	groups, err := ed.inv.groups()
	if err != nil || part.Group < 0 || int(part.Group) >= len(groups) {
		return nil
	}
	group, ok := groups[part.Group].(map[string]any)
	if !ok {
		return nil
	}
	parents, err := column(group, parentList)
	if err != nil || part.Parent < 0 || int(part.Parent) >= len(parents) {
		return nil
	}
	parentUID, ok := asInt(parents[part.Parent])
	if !ok {
		return nil
	}
	container, err := ed.inv.record(part.Group, parentUID)
	if err != nil {
		return nil
	}
	parts := ed.data.Map("weapon_parts_data", "PARTS")
	spec, ok := parts[strconv.FormatUint(uint64(part.Item), 10)].([]any)
	weaponParts := ed.data.Map("weapon_parts_data", "WEAPON_PARTS")
	containerKey := strconv.FormatUint(uint64(container.Item), 10)
	if !ok || len(spec) == 0 {
		return nil
	}
	if _, has := weaponParts[containerKey]; !has {
		return nil
	}
	kids, err := ed.inv.children(part.Group, container.UID)
	if err != nil {
		return nil
	}
	sameSlot := 0
	for _, kid := range kids {
		if kid.Slot == part.Slot {
			sameSlot++
		}
	}
	if sameSlot != 1 {
		return nil
	}
	family, _ := asInt(spec[0])
	isGlobal := false
	for _, g := range ed.data.List("weapon_parts_data", "GLOBAL") {
		if n, ok := asInt(g); ok && n == family {
			isGlobal = true
			break
		}
	}
	var pool []int64
	if isGlobal {
		for key := range parts {
			if n, err := strconv.ParseInt(key, 10, 64); err == nil {
				pool = append(pool, n)
			}
		}
		// Dart iterates PARTS in JSON (LinkedHashMap) order; PARTS is stored as
		// a Go map, so this rare missing-catalogue fallback uses numeric order.
		sort.Slice(pool, func(i, j int) bool { return pool[i] < pool[j] })
	} else {
		if list, ok := weaponParts[containerKey].([]any); ok {
			for _, raw := range list {
				if n, ok := asInt(raw); ok {
					pool = append(pool, n)
				}
			}
		}
	}
	out := []int64{int64(part.Item)}
	for _, candidate := range pool {
		if candidate == int64(part.Item) {
			continue
		}
		candidateSpec, _ := parts[strconv.FormatInt(candidate, 10)].([]any)
		if candidateSpec == nil || len(candidateSpec) == 0 {
			continue
		}
		if first, _ := asInt(candidateSpec[0]); first != family {
			continue
		}
		covered := false
		for _, kid := range kids {
			if int64(kid.Item) == candidate {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		out = append(out, candidate)
	}
	return out
}

// combatJSONString encodes a value using the engine's JSON writer (raw view
// jump bodies use jsonEncode path strings).
func combatJSONString(value any) string {
	return string(encodeJSON(value))
}
