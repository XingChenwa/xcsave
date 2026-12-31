package xcengine

import (
	"bytes"
	"os"
	"sync"
)

type SectionInfo struct {
	ID   string `json:"id"`
	Zh   string `json:"zh"`
	En   string `json:"en"`
	Icon string `json:"icon"`
}

type GroupInfo struct {
	ID       string   `json:"id"`
	Zh       string   `json:"zh"`
	En       string   `json:"en"`
	Sections []string `json:"sections"`
}

type SectionsResult struct {
	Groups   []GroupInfo   `json:"groups"`
	Sections []SectionInfo `json:"sections"`
	Pending  []SectionInfo `json:"pending"`
}

var allSections = []SectionInfo{
	{"home", "概览", "Overview", "dashboard"},
	{"sfo", "param.sfo 查看器", "param.sfo viewer", "info"},
	{"search", "全局搜索", "Search all", "search"},
	{"money", "金钱银行", "Money", "payments"},
	{"ammo", "弹药", "Ammunition", "bolt"},
	{"weapons", "武器配件", "Weapons", "build"},
	{"weaponadd", "添加武器", "Add weapons", "add"},
	{"weaponvariants", "稀有与专属武器", "Rare weapon variants", "stars"},
	{"weaponparts", "武器装备管理", "Weapon equipment", "build"},
	{"pocket", "口袋物品", "Pocket", "backpack"},
	{"tools", "工具", "Tools", "handyman"},
	{"storage", "藏身处物品", "Storage", "inventory"},
	{"vehicles", "载具车库", "Vehicles", "directions_car"},
	{"vehicleadd", "添加车辆", "Add vehicles", "add"},
	{"police", "警用与应急车辆", "Police & emergency", "local_police"},
	{"specialvehicles", "特殊车辆与配置", "Special vehicles", "stars"},
	{"vehicleshare", "车辆导入与导出", "Vehicle files", "share"},
	{"scooter", "车辆管理", "Vehicle manager", "garage"},
	{"wardrobe", "衣柜穿搭", "Wardrobe", "checkroom"},
	{"npcwardrobe", "NPC 换装", "NPC outfits", "checkroom"},
	{"condition", "角色状态", "Condition", "favorite"},
	{"player", "玩家模型", "Player model", "person"},
	{"world", "位置时间", "World & time", "location_on"},
	{"map", "地图", "Map", "map"},
	{"unlocks", "解锁秘籍", "Unlocks", "lock_open"},
	{"collections", "收藏图鉴", "Collections", "collections_bookmark"},
	{"collectibles", "收集品", "Collectibles", "stars"},
	{"cardsets", "卡片套组", "Card sets", "style"},
	{"wyman", "Wyman 车壳", "Wyman shells", "directions_car"},
	{"challenges", "挑战追踪", "Challenges", "flag"},
	{"completion", "完成度", "Completion", "task_alt"},
	{"ranges", "靶场", "Shooting ranges", "gps_fixed"},
	{"rangerewards", "靶场奖励", "Range rewards", "military_tech"},
	{"activities", "活动任务", "Activities", "sports_basketball"},
	{"stats", "全部统计", "Statistics", "bar_chart"},
	{"inventory", "全部库存", "Inventory", "list_alt"},
	{"slots", "存档槽", "Save slots", "save"},
	{"presets", "预设分享", "Presets", "auto_fix_high"},
	{"bank", "银行流水", "Bank history", "payments"},
	{"phone", "手机短信", "Phone messages", "chat"},
	{"missions", "任务状态", "Mission states", "flag"},
	{"trophies", "奖杯进度", "Trophy progress", "stars"},
	{"house", "房屋修缮", "House repairs", "build"},
	{"events", "错过的活动", "Missed events", "flag"},
	{"garages", "车库产权", "Garage ownership", "garage"},
	{"vehiclebook", "车辆图鉴", "Vehicle compendium", "directions_car"},
	{"upgrades", "车辆性能改装", "Vehicle upgrades", "build"},
	{"raw", "原始数据", "Raw data", "code"},
	{"compare", "存档比较", "Compare", "compare_arrows"},
	{"research", "研究检查", "Research", "science"},
	{"gamedb", "游戏数据库", "Game data", "storage"},
	{"review", "修改记录", "Review", "history"},
}

var allGroups = []GroupInfo{
	{"overview", "概览", "Overview", []string{"home", "sfo"}},
	{"character", "角色", "Player", []string{"money", "bank", "phone", "condition", "player"}},
	{"presets", "预设", "Presets", []string{"presets"}},
	{"items", "物品", "Items", []string{"pocket", "tools", "storage"}},
	{"weapons", "武器", "Weapons", []string{"weapons", "weaponadd", "weaponvariants", "weaponparts", "ammo"}},
	{"vehicles", "载具", "Vehicles", []string{"vehicles", "vehicleadd", "police", "specialvehicles", "vehicleshare", "scooter", "garages", "vehiclebook", "upgrades"}},
	{"wardrobe", "衣柜", "Wardrobe", []string{"wardrobe", "npcwardrobe"}},
	{"world", "世界", "World", []string{"world", "map"}},
	{"progress", "进度", "Progress", []string{"unlocks", "collections", "collectibles", "cardsets", "wyman", "challenges", "completion", "ranges", "rangerewards", "activities", "missions", "trophies", "house", "events"}},
	{"advanced", "高级", "Advanced", []string{"stats", "inventory", "slots", "raw", "compare", "research", "gamedb", "review", "search"}},
}

// nativelyImplemented lists the sections the Go engine serves itself. The Dart
// sidecar used to serve all of them; the rest are listed in Sections().Pending
// until they are ported.
var nativelyImplemented = map[string]bool{
	"home":            true,
	"sfo":             true,
	"money":           true,
	"player":          true,
	"condition":       true,
	"world":           true,
	"stats":           true,
	"activities":      true,
	"inventory":       true,
	"pocket":          true,
	"tools":           true,
	"storage":         true,
	"map":             true,
	"collections":     true,
	"challenges":      true,
	"unlocks":         true,
	"collectibles":    true,
	"cardsets":        true,
	"wyman":           true,
	"npcwardrobe":     true,
	"ranges":          true,
	"rangerewards":    true,
	"slots":           true,
	"raw":             true,
	"research":        true,
	"review":          true,
	"search":          true,
	"wardrobe":        true,
	"completion":      true,
	"ammo":            true,
	"weapons":         true,
	"weaponadd":       true,
	"weaponvariants":  true,
	"weaponparts":     true,
	"vehicles":        true,
	"vehicleadd":      true,
	"police":          true,
	"specialvehicles": true,
	"vehicleshare":    true,
	"scooter":         true,
	"garages":         true,
	"vehiclebook":     true,
	"upgrades":        true,
	"presets":         true,
	"bank":            true,
	"phone":           true,
	"missions":        true,
	"trophies":        true,
	"house":           true,
	"events":          true,
	"compare":         true,
	"gamedb":          true,
}

type slotState struct {
	tree *Tree
	inv  *Inventory
}

// Engine is the in-process Go save engine that replaces the Dart sidecar.
type Engine struct {
	mu        sync.Mutex
	assetsDir string
	data      *Data
	session   *Session
	states    map[string]*slotState
	undo      map[string][][]byte // per-slot snapshot stack, most recent last
	redo      map[string][][]byte // per-slot redo stack, most recent undone last
}

func New(assetsDir string) (*Engine, error) {
	data, err := LoadData(assetsDir)
	if err != nil {
		return nil, err
	}
	return NewShared(assetsDir, data), nil
}

// NewShared creates an engine that reuses an already loaded read-only Data and
// keeps assetsDir for the optional catalogue files. The standard editor server
// opens one engine per save file and shares Data across all of them.
func NewShared(assetsDir string, data *Data) *Engine {
	return &Engine{
		assetsDir: assetsDir,
		data:      data,
		states:    map[string]*slotState{},
		undo:      map[string][][]byte{},
		redo:      map[string][][]byte{},
	}
}

func (e *Engine) Data() *Data { return e.data }

// OpenPath replaces the current session with the save at path.
func (e *Engine) OpenPath(path string) ([]SlotInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	session, err := OpenSession(path)
	if err != nil {
		return nil, err
	}
	e.session = session
	e.states = map[string]*slotState{}
	e.undo = map[string][][]byte{}
	e.redo = map[string][][]byte{}
	return session.SlotInfos(), nil
}

// OpenBytes replaces the current session with a single story slot decoded from
// memory. The standard editor server uses it so ASAV containers can be edited
// without writing temporary files during a read-only GET.
func (e *Engine) OpenBytes(name string, raw []byte) ([]SlotInfo, error) {
	slot, err := decodeStory(SafeLeaf(name), raw)
	if err != nil {
		return nil, err
	}
	if slot == nil {
		return nil, newErr("no_decrypted_saves")
	}
	session := &Session{
		Name:    SafeLeaf(name),
		Slots:   []*Slot{slot},
		Members: map[string][]byte{},
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.session = session
	e.states = map[string]*slotState{}
	e.undo = map[string][][]byte{}
	e.redo = map[string][][]byte{}
	return session.SlotInfos(), nil
}

func (e *Engine) Sections() SectionsResult {
	result := SectionsResult{}
	implemented := map[string]bool{}
	var pending []SectionInfo
	for _, s := range allSections {
		if nativelyImplemented[s.ID] {
			result.Sections = append(result.Sections, s)
			implemented[s.ID] = true
		} else {
			pending = append(pending, s)
		}
	}
	result.Pending = pending
	for _, g := range allGroups {
		var ids []string
		for _, id := range g.Sections {
			if implemented[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			result.Groups = append(result.Groups, GroupInfo{ID: g.ID, Zh: g.Zh, En: g.En, Sections: ids})
		}
	}
	return result
}

func (e *Engine) stateFor(slotName string) (*slotState, *editor, error) {
	if e.session == nil {
		return nil, nil, newErr("not_open")
	}
	slot, err := e.session.FindSlot(slotName)
	if err != nil {
		return nil, nil, err
	}
	state, ok := e.states[slot.Name]
	if !ok {
		tree, err := NewTree(slot.Bytes, false)
		if err != nil {
			return nil, nil, err
		}
		state = &slotState{tree: tree, inv: NewInventory(tree, e.data)}
		e.states[slot.Name] = state
	}
	ed := &editor{engine: e, data: e.data, session: e.session, slot: slot, tree: state.tree, inv: state.inv}
	return state, ed, nil
}

func (e *Engine) View(slot, section string, query map[string]string) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ed, err := e.stateFor(slot)
	if err != nil {
		return nil, err
	}
	if query == nil {
		query = map[string]string{}
	}
	return ed.view(section, query)
}

func (e *Engine) Apply(slot string, operations []map[string]any) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ed, err := e.stateFor(slot)
	if err != nil {
		return nil, err
	}
	e.snapshot(slot, ed.slot.Bytes)
	for _, op := range operations {
		if err := ed.apply(op); err != nil {
			// A failed apply should not leave a useless snapshot behind.
			e.undoPop(slot)
			return nil, err
		}
	}
	bytes, err := ed.tree.Encode()
	if err != nil {
		e.undoPop(slot)
		return nil, err
	}
	ed.slot.Bytes = bytes
	e.redo[slot] = nil
	return map[string]any{"ok": true, "bytes": len(bytes)}, nil
}

// snapshot pushes the current slot bytes onto that slot's undo stack.
func (e *Engine) snapshot(slot string, current []byte) {
	stack := e.undo[slot]
	// Cap history to avoid unbounded memory growth on long sessions.
	if len(stack) >= 64 {
		stack = stack[len(stack)-63:]
	}
	e.undo[slot] = append(stack, append([]byte(nil), current...))
}

// pushHistory caps a redo stack the same way snapshot caps the undo stack.
func pushHistory(stack [][]byte, current []byte) [][]byte {
	if len(stack) >= 64 {
		stack = stack[len(stack)-63:]
	}
	return append(stack, append([]byte(nil), current...))
}

func (e *Engine) undoPop(slot string) {
	stack := e.undo[slot]
	if len(stack) == 0 {
		return
	}
	e.undo[slot] = stack[:len(stack)-1]
}

// Undo restores the slot to the state before its most recent edit and reports
// whether anything was reverted. The slot's cached block tree is dropped so the
// next view rebuilds from the restored bytes.
func (e *Engine) Undo(slot string) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return nil, newErr("not_open")
	}
	target, err := e.session.FindSlot(slot)
	if err != nil {
		return nil, err
	}
	stack := e.undo[target.Name]
	if len(stack) == 0 {
		return map[string]any{"ok": true, "reverted": false}, nil
	}
	previous := stack[len(stack)-1]
	e.undo[target.Name] = stack[:len(stack)-1]
	e.redo[target.Name] = pushHistory(e.redo[target.Name], target.Bytes)
	target.Bytes = append([]byte(nil), previous...)
	delete(e.states, target.Name)
	return map[string]any{"ok": true, "reverted": true, "bytes": len(target.Bytes)}, nil
}

// Redo re-applies the most recently undone edit for a slot. It pushes the
// current bytes onto the undo stack so Undo can continue to move backwards.
func (e *Engine) Redo(slot string) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return nil, newErr("not_open")
	}
	target, err := e.session.FindSlot(slot)
	if err != nil {
		return nil, err
	}
	stack := e.redo[target.Name]
	if len(stack) == 0 {
		return map[string]any{"ok": true, "redone": false}, nil
	}
	next := stack[len(stack)-1]
	e.redo[target.Name] = stack[:len(stack)-1]
	e.snapshot(target.Name, target.Bytes)
	target.Bytes = append([]byte(nil), next...)
	delete(e.states, target.Name)
	return map[string]any{"ok": true, "redone": true, "bytes": len(target.Bytes)}, nil
}

// UndoDepth reports how many undo steps remain for a slot.
func (e *Engine) UndoDepth(slot string) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return 0, newErr("not_open")
	}
	target, err := e.session.FindSlot(slot)
	if err != nil {
		return 0, err
	}
	return len(e.undo[target.Name]), nil
}

// RedoDepth reports how many redo steps remain for a slot.
func (e *Engine) RedoDepth(slot string) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return 0, newErr("not_open")
	}
	target, err := e.session.FindSlot(slot)
	if err != nil {
		return 0, err
	}
	return len(e.redo[target.Name]), nil
}

func (e *Engine) Export(slot, out string) (map[string]any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ed, err := e.stateFor(slot)
	if err != nil {
		return nil, err
	}
	bytes, err := ed.tree.Encode()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(out, bytes, 0o644); err != nil {
		return nil, newErr("io_error", err.Error())
	}
	return map[string]any{"ok": true, "bytes": len(bytes), "path": out}, nil
}

// ---------- shared editor helpers ----------

type editor struct {
	engine      *Engine
	data        *Data
	session     *Session
	slot        *Slot
	tree        *Tree
	inv         *Inventory
	pendingNote any
}

// ---------- number helpers used by views ----------

func toJSONInt(v int64) any   { return v }
func toJSONUint(v uint32) any { return int64(v) }

func jsonNumber(v any) string {
	switch x := v.(type) {
	case int64:
		return itoa(int(x))
	case float64:
		return formatDartDouble(x)
	case nil:
		return "null"
	}
	return toString(v)
}

// Supports reports whether the Go engine renders and edits section natively.
// Sections outside this set are delegated to the legacy Dart sidecar while the
// migration is in progress.
func (e *Engine) Supports(section string) bool { return nativelyImplemented[section] }

// HandlesAction reports whether action belongs to a section the Go engine owns.
// Everything else (weapons, vehicles, wardrobe, world, stats, ... plus the
// combined "fill" tool) is routed to the legacy sidecar.
func (e *Engine) HandlesAction(action string) bool {
	switch action {
	case "money_set", "quantity",
		"unlock", "unlock_all", "unlock_cheats",
		"collect_one", "collect_all",
		"gold", "gold_all",
		"restore", "set_json",
		"npc_outfit",
		"range_reward_give", "range_reward_revoke", "range_reward_all", "range_reward_reset",
		"cardset_all", "cardset_reset", "card_found", "card_reset",
		"wyman_found", "wyman_reset",
		"active", "player_model", "position", "clock", "heat", "death",
		"condition", "condition_health", "condition_max", "condition_extended",
		"stat", "stats_bulk", "item_give_to", "reveal", "reveal_one",
		"discovery", "discover_all", "challenge", "challenges_all",
		"bookmark_add", "bookmark_delete", "position_bookmark":
		return true
	case "combat_weapon_add", "combat_weapons_all", "combat_ammo_set", "combat_ammo_add",
		"combat_ammo_refill", "combat_ammo_missing", "combat_part_add", "combat_variant_give",
		"combat_equip", "combat_remove_part", "combat_reset", "combat_standout",
		"combat_variants_all", "combat_parts_all", "combat_unlock_variants", "combat_copy",
		"ammo_set", "ammo_refill", "ammo_add", "ammo_add_all", "weapon_add_to",
		"garage_add", "garage_fill", "garage_grant", "garage_import", "garage_mod",
		"garage_move", "garage_name", "garage_owner", "garage_plate", "garage_police_spec",
		"garage_properties_all", "garage_property", "garage_rebuild", "garage_remove",
		"garage_replace", "garage_siren", "garage_untag", "garage_untrack",
		"garage_edition", "garage_tracker_unlock", "garage_untag_all", "garage_untrack_all",
		"garage_upgrade", "garage_upgrade_all", "garage_import_file", "garage_export_file",
		"vehicle_add", "model", "plate",
		"bank", "bank_add", "bank_amount", "bank_label", "bank_trim",
		"phone", "phone_delete", "phone_replace",
		"mission_state", "mission_import", "mission_flow", "trophy_progress",
		"house_complete", "event_reoffer", "vehicle_discover", "vehicle_upgrade",
		"rainy_fund", "wear_vest", "clothing_unlock_all", "preset_unlock_all", "repair_unlock_preset",
		"wear", "equip", "unequip", "outfit_copy", "outfit_swap", "outfit_kit", "outfit_import",
		"clean", "season", "skydive", "halo", "cheat_flags", "vehicle_mod", "vehicle_mod_add",
		"weapon_part",
		"completion_set", "checklist", "reference",
		"preset_save", "preset_restore", "preset_delete", "compare_slots", "fill":
		return true
	}
	return false
}

// SlotBytes returns a copy of the slot's current bytes (Go edits applied).
func (e *Engine) SlotBytes(slotName string) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return nil, newErr("not_open")
	}
	slot, err := e.session.FindSlot(slotName)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), slot.Bytes...), nil
}

// ReplaceSlotBytes adopts externally edited bytes (a legacy sidecar edit) as
// the slot's new state and drops cached block trees so the next view rebuilds.
func (e *Engine) ReplaceSlotBytes(slotName string, data []byte) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == nil {
		return newErr("not_open")
	}
	slot, err := e.session.FindSlot(slotName)
	if err != nil {
		return err
	}
	if !bytes.Equal(slot.Bytes, data) {
		e.snapshot(slot.Name, slot.Bytes)
		e.redo[slot.Name] = nil
	}
	slot.Bytes = append([]byte(nil), data...)
	delete(e.states, slot.Name)
	return nil
}

// AllSectionsMeta returns the full 52-section / 10-group sidebar metadata used
// by the hybrid desktop build (Go engine + legacy sidecar for pending sections).
func AllSectionsMeta() SectionsResult {
	pending := []SectionInfo{}
	return SectionsResult{
		Groups:   append([]GroupInfo(nil), allGroups...),
		Sections: append([]SectionInfo(nil), allSections...),
		Pending:  pending,
	}
}
