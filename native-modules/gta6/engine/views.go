package xcengine

import (
	"fmt"
	"strconv"
	"strings"
)

var layoutNote = map[string]any{
	"zh": "此槽缺少对应数据，或数据结构与已验证版本不同。可在「研究检查」查看区块。",
	"en": "This slot is missing the data or uses a different layout. Inspect its sections in Research.",
}

func (d *Data) layoutChangedNote() map[string]any { return layoutNote }

// view renders one section and wraps it in the pagination / search envelope
// the frontend expects (sfo, progress, rows, tools, total, offset, limit,
// search, categories, note).
func (ed *editor) view(section string, query map[string]string) (map[string]any, error) {
	rows := []map[string]any{}
	tools := []map[string]any{}
	var note any
	ed.pendingNote = nil

	var err error
	switch section {
	case "home":
		rows, tools, err = ed.viewHome()
	case "money":
		rows, tools, err = ed.viewMoney()
	case "unlocks":
		rows, tools, err = ed.viewUnlocks()
	case "collectibles":
		rows, tools, err = ed.viewCollectibles()
	case "cardsets":
		rows, tools, err = ed.viewCardSets(query)
	case "wyman":
		rows, tools, err = ed.viewWyman()
	case "npcwardrobe":
		rows, tools, err = ed.viewNpcWardrobe(query)
	case "ranges":
		rows, tools, err = ed.viewRanges()
	case "rangerewards":
		rows, tools, err = ed.viewRangeRewards()
	case "slots":
		rows, tools, err = ed.viewSlots()
	case "research":
		rows, tools, err = ed.viewResearch()
	case "review":
		rows, tools, err = ed.viewReview()
	case "sfo":
		rows, tools, err = ed.viewSFO(query)
	case "raw":
		rows, tools, err = ed.viewRaw(query)
	case "player":
		rows, tools, err = ed.viewPlayer()
	case "world":
		rows, tools, err = ed.viewWorld()
	case "condition":
		rows, tools, err = ed.viewCondition()
	case "stats", "activities":
		rows, tools, err = ed.viewStatistics(section, query)
	case "inventory":
		rows, tools, err = ed.viewInventory()
	case "pocket", "tools", "storage":
		rows, tools, err = ed.viewItemsSection(section)
	case "map":
		rows, tools, err = ed.viewMap()
	case "collections":
		rows, tools, err = ed.viewCollections()
	case "challenges":
		rows, tools, err = ed.viewChallenges()
	case "ammo", "weapons", "weaponadd", "weaponvariants", "weaponparts":
		rows, tools, err = ed.viewCombat(section, query)
	case "vehicles", "vehicleadd", "police", "specialvehicles", "vehicleshare", "scooter", "vehicle", "garagecustom", "garageparts":
		rows, tools, err = ed.viewGarage(section, query)
	case "bank", "phone", "missions", "trophies", "house", "events", "garages", "vehiclebook", "upgrades":
		rows, tools, err = ed.viewUpdates(section, query)
	case "mods", "wardrobe", "outfit", "clothes", "kits":
		rows, tools, err = ed.viewAdvanced(section, query)
	case "completion":
		rows, tools, err = ed.viewCompletion(section, query)
	case "presets":
		rows, tools, err = ed.viewPresets(section, query)
	case "compare":
		rows, tools, err = ed.viewCompare(section, query)
	case "search":
		rows, tools, err = ed.viewSearch(section, query)
	case "gamedb":
		rows, tools, err = ed.viewGameDB(section, query)
	default:
		err = newErr("bad_request")
	}
	if err != nil {
		if !isLayoutChanged(err) {
			return nil, err
		}
		rows = []map[string]any{}
		tools = []map[string]any{}
		note = ed.data.layoutChangedNote()
	}
	if note == nil && ed.pendingNote != nil {
		note = ed.pendingNote
	}

	q := strings.ToLower(strings.TrimSpace(query["q"]))
	category := query["category"]
	filtered := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if q != "" {
			text := strings.ToLower(searchText([]any{r["title"], r["subtitle"], r["category"]}))
			if !strings.Contains(text, q) {
				continue
			}
		}
		if category != "" {
			if c, _ := r["category"].(string); c != category {
				continue
			}
		}
		filtered = append(filtered, r)
	}
	offset := 0
	if parsed, err := strconv.Atoi(query["offset"]); err == nil && parsed > 0 {
		offset = parsed
	}
	paged := filtered
	if query["_unpaged"] != "1" {
		start := offset
		if start > len(filtered) {
			start = len(filtered)
		}
		end := offset + 40
		if end > len(filtered) {
			end = len(filtered)
		}
		paged = filtered[start:end]
	}

	sfo := []map[string]any{}
	var progress any
	for _, field := range ed.session.SFOForSlot(ed.slot.Name) {
		entry := map[string]any{"key": field["key"], "value": field["value"], "label": field["key"]}
		sfo = append(sfo, entry)
		if field["key"] == "SUBTITLE" {
			progress = field["value"]
		}
	}
	seen := map[string]bool{}
	categories := []any{}
	for _, r := range rows {
		if c, ok := r["category"].(string); ok && !seen[c] {
			seen[c] = true
			categories = append(categories, map[string]any{"value": c, "label": ed.data.EditorLabel(c)})
		}
	}
	result := map[string]any{
		"sfo":        sfo,
		"progress":   progress,
		"rows":       paged,
		"tools":      tools,
		"total":      len(filtered),
		"offset":     offset,
		"limit":      40,
		"search":     true,
		"categories": categories,
	}
	if note != nil {
		result["note"] = note
	}
	return result, nil
}

func searchText(value any) string {
	switch x := value.(type) {
	case map[string]any:
		parts := make([]string, 0, len(x))
		for _, v := range x {
			parts = append(parts, searchText(v))
		}
		return strings.Join(parts, " ")
	case []any:
		parts := make([]string, 0, len(x))
		for _, v := range x {
			parts = append(parts, searchText(v))
		}
		return strings.Join(parts, " ")
	case nil:
		return "null"
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return formatDartDouble(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(x)
	}
}

// ---------- apply ----------

func (ed *editor) apply(v map[string]any) error {
	action := toString(v["action"])
	handled, err := ed.applyExtras(v, action)
	if handled {
		return err
	}
	if handled, err := ed.applyPorts(v, action); handled {
		return err
	}
	switch action {
	case "money_set":
		group, err := intField(v, "group", nil, nil)
		if err != nil {
			return err
		}
		target, err := intField(v, "value", nil, nil)
		if err != nil {
			return err
		}
		boxes, _ := v["boxes"].(bool)
		big, _ := v["big"].(bool)
		extended, _ := v["extended"].(bool)
		return ed.inv.money(group, toString(v["kind"]), target, boxes, big, extended)
	case "quantity":
		group, err := intField(v, "group", nil, nil)
		if err != nil {
			return err
		}
		uid, err := intField(v, "uid", nil, nil)
		if err != nil {
			return err
		}
		return ed.applyQuantity(group, uid, v)
	case "unlock", "unlock_all", "unlock_cheats":
		return ed.applyUnlock(action, v)
	case "collect_one", "collect_all":
		return ed.applyCollect(action, v)
	case "gold", "gold_all":
		return ed.applyGold(action, v)
	case "restore":
		return ed.applyRestore(v)
	case "set_json":
		return ed.applySetJSON(v)
	case "fill":
		accounts, err := ed.inv.accounts()
		if err != nil {
			return err
		}
		for _, a := range accounts {
			_, max, err := ed.inv.moneyLimits(a, false, false, false)
			if err != nil {
				return err
			}
			if err := ed.inv.money(a.Group, a.Kind, max, false, false, false); err != nil {
				return err
			}
		}
		return ed.refillAmmo()
	case "npc_outfit", "range_reward_give", "range_reward_revoke", "range_reward_all",
		"range_reward_reset", "cardset_all", "cardset_reset", "card_found", "card_reset",
		"wyman_found", "wyman_reset":
		return newErr("bad_request", "Unknown edit action")
	case "active":
		return ed.applyActive(v)
	case "player_model":
		return ed.applyPlayerModel(v)
	case "position":
		return ed.applyPosition(v)
	case "clock":
		return ed.applyClock(v)
	case "heat":
		return ed.applyHeat()
	case "death":
		return ed.applyDeath()
	case "condition":
		return ed.applyCondition(v)
	case "condition_health":
		return ed.applyConditionHealth(v)
	case "condition_max":
		return ed.applyConditionMax(v, false)
	case "condition_extended":
		return ed.applyConditionMax(v, true)
	case "stat":
		table := toString(v["table"])
		index, err := intField(v, "index", nil, nil)
		if err != nil {
			return err
		}
		return ed.setStat(table, int(index), v["value"])
	case "stats_bulk":
		return ed.applyStatsBulk(v)
	case "item_give_to":
		return ed.applyItemGiveTo(v)
	case "reveal":
		return ed.applyReveal(v, true)
	case "reveal_one":
		return ed.applyReveal(v, false)
	case "discovery":
		var wanted []string
		if raw, ok := v["names"].([]any); ok {
			for _, item := range raw {
				wanted = append(wanted, toString(item))
			}
		} else {
			return newErr("bad_request")
		}
		return ed.applyDiscover(wanted, false)
	case "discover_all":
		return ed.applyDiscover(nil, true)
	case "challenge", "challenges_all":
		return ed.applyChallengeAction(v, action == "challenges_all")
	case "bookmark_add":
		return ed.applyBookmarkAdd(v)
	case "bookmark_delete":
		return ed.applyBookmarkDelete(v)
	case "position_bookmark":
		return ed.applyPositionBookmark(v)
	default:
		return newErr("bad_request", "Unknown edit action")
	}
}
