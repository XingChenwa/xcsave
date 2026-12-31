package xcengine

// Advanced sections and actions ported from legacy-src/lib/src/game_advanced.dart
// plus the vest rows game_editor.dart inserts at the top of the wardrobe view
// (`_vestRows`).
//
// Sections (viewAdvanced): wardrobe, outfit, clothes, kits and the `mods`
// vehicle-modification jump page (game_advanced.dart `_modRows`).
// Actions (applyAdvanced): wear, equip, unequip, outfit_copy, outfit_swap,
// outfit_kit, outfit_import, clean, season, skydive, halo, cheat_flags,
// vehicle_mod, vehicle_mod_add and weapon_part. The native Go condition
// handlers (`condition`, `condition_health`, `condition_max`,
// `condition_extended`), the updates group's `wear_vest` and the unhandled
// view-only `outfit_export` fall through untouched.

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	advancedWornColumn       = "$0x6a7e136d" // currently worn outfit
	advancedWornMirrorColumn = "$0x8272bc03" // second copy of worn outfit
	advancedAppearanceColumn = "$0x86a96822" // appearance overrides
	advancedWorldBlock       = uint32(0x765fb4e3)
	advancedWorldSeason      = "$0xd0186cd3"
	advancedWorldSeasonCycle = "$0x48981adb"
	advancedWorldCheated     = "$0xa3808255"
)

// ---------- wardrobe views ----------

// viewAdvanced renders the legacy `wardrobe` / `outfit` / `clothes` / `kits`
// and `mods` sections. The Dart view passes `page: section` to `_outfitView`,
// so the section name selects the sub-page regardless of query["page"].
func (ed *editor) viewAdvanced(section string, query map[string]string) ([]map[string]any, []map[string]any, error) {
	switch section {
	case "wardrobe", "outfit", "clothes", "kits":
		rows, err := ed.advancedOutfitView(section, query)
		if err != nil {
			return nil, nil, err
		}
		if section == "wardrobe" {
			vests, err := ed.advancedVestRows()
			if err != nil {
				return nil, nil, err
			}
			rows = append(vests, rows...)
		}
		return rows, []map[string]any{}, nil
	case "mods":
		group, groupOK := advancedTryParseInt(query["group"])
		uid, uidOK := advancedTryParseInt(query["uid"])
		if !groupOK || !uidOK {
			// The legacy `mods` page is reached from a vehicle row's jump, so
			// group/uid are always present. The no-parameter fallback (a plain
			// inventory vehicle list) is handled by the garage group.
			return nil, nil, newErr("bad_request")
		}
		rows, err := ed.advancedModRows(group, uid)
		if err != nil {
			return nil, nil, err
		}
		return rows, []map[string]any{}, nil
	default:
		return nil, nil, newErr("bad_request")
	}
}

// advancedTryParseInt mirrors Dart int.tryParse on a query string.
func advancedTryParseInt(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// advancedOutfitView ports game_advanced.dart's `_outfitView`.
func (ed *editor) advancedOutfitView(section string, query map[string]string) ([]map[string]any, error) {
	d := ed.data
	page := section
	charRaw, charOK := advancedTryParseInt(query["char"])
	outfitRaw, outfitOK := advancedTryParseInt(query["outfit"])
	names := d.Map("outfits", "CHARACTERS")

	if !charOK || !outfitOK {
		chars, err := ed.wardrobeCharacters()
		if err != nil {
			return nil, err
		}
		rows := []map[string]any{}
		for _, raw := range chars {
			ch, ok := raw.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			charID, err := refID(ch["$key"])
			if err != nil {
				return nil, err
			}
			charName := strconv.FormatUint(uint64(charID), 10)
			if name, ok := names[idKey(charID)].(string); ok {
				charName = name
			}
			var active *uint32
			if rawActive, has := ch[advancedWornColumn]; has && rawActive != nil {
				id, err := refID(rawActive)
				if err != nil {
					return nil, err
				}
				active = &id
			}
			outfits, err := advancedOutfitList(ch)
			if err != nil {
				return nil, err
			}
			for _, rawOutfit := range outfits {
				o, ok := rawOutfit.(map[string]any)
				if !ok {
					return nil, newErr("layout_changed")
				}
				oid, err := refID(o["$key"])
				if err != nil {
					return nil, err
				}
				pieces, err := advancedOutfitPieces(o)
				if err != nil {
					return nil, err
				}
				subtitle := fmt.Sprintf("%s · %d pieces", charName, len(pieces))
				if active != nil && *active == oid {
					subtitle += " · Wearing"
				}
				body := map[string]any{"char": int64(charID), "outfit": int64(oid)}
				rows = append(rows, d.row(
					ed.outfitLabel(charID, oid, o),
					subtitle,
					rowOptions{
						category:    charName,
						hasCategory: true,
						actions: []map[string]any{
							d.jump("outfit", d.translated("编辑这套穿搭", "Edit outfit"), body),
							d.action("wear", d.translated("穿上", "Wear"), body, nil, true),
						},
					},
				))
			}
		}
		return rows, nil
	}

	ch, err := ed.advancedWardrobeCharacter(charRaw)
	if err != nil {
		return nil, err
	}
	outfit, err := ed.advancedOutfitByRaw(charRaw, outfitRaw)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"char": charRaw, "outfit": outfitRaw}
	rows := []map[string]any{}

	switch page {
	case "clothes":
		piecesRaw, err := advancedOutfitPieces(outfit)
		if err != nil {
			return nil, err
		}
		equipped := map[uint32]bool{}
		for _, rawPiece := range piecesRaw {
			piece, ok := rawPiece.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			id, err := refID(piece[pieceItemColumn])
			if err != nil {
				return nil, err
			}
			equipped[id] = true
		}
		sex := "mr"
		if charRaw == int64(hashName("player_lucia")) {
			sex = "fr"
		}
		text := d.Map("clothing_data", "TEXT")
		for _, rawID := range d.List("clothing_data", "IDS") {
			id, ok := asInt(rawID)
			if !ok {
				return nil, newErr("layout_changed")
			}
			label := ""
			if value, has := text[strconv.FormatInt(id, 10)]; has {
				if s, ok := value.(string); ok {
					label = s
				}
			}
			other := strings.Contains(label, "_fr") || strings.Contains(label, "_mr")
			if other && !strings.Contains(label, "_"+sex) {
				continue
			}
			cid := toUint32(id)
			var subtitle any = strconv.FormatInt(id, 16)
			actions := []map[string]any{}
			if equipped[cid] {
				subtitle = d.translated("已在此穿搭中", "Already in outfit")
			} else {
				equipBody := map[string]any{"char": charRaw, "outfit": outfitRaw, "cid": id}
				actions = append(actions, d.action("equip", d.translated("加入穿搭", "Add to outfit"), equipBody, nil, true))
			}
			rows = append(rows, d.row(ed.pieceLabel(cid), subtitle, rowOptions{actions: actions}))
		}
	case "kits":
		presets := d.Map("clothing_data", "PRESETS")
		for _, kitID := range ed.advancedPresetIDs(presets) {
			rawPieces, has := presets[strconv.FormatInt(kitID, 10)]
			pieces, ok := rawPieces.([]any)
			if !has || !ok {
				// Dart's `as List` would raise a TypeError; valid tables always hit
				// the list branch, so treat a malformed entry as layout changed.
				return nil, newErr("layout_changed")
			}
			kitBody := map[string]any{"char": charRaw, "outfit": outfitRaw, "kit": kitID}
			rows = append(rows, d.row(
				d.Name(toUint32(kitID)),
				fmt.Sprintf("%d pieces", len(pieces)),
				rowOptions{actions: []map[string]any{
					d.action("outfit_kit", d.translated("应用整套穿搭", "Apply outfit kit"), kitBody, nil, true),
				}},
			))
		}
	default:
		outfits, err := advancedOutfitList(ch)
		if err != nil {
			return nil, err
		}
		var firstID int64
		if len(outfits) > 0 {
			first, ok := outfits[0].(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			id, err := refID(first["$key"])
			if err != nil {
				return nil, err
			}
			firstID = int64(id)
		} else {
			// `_outfits.first` throws a StateError in Dart when a character has
			// no outfits; the target outfit lookup above already failed earlier
			// in that case, so this is unreachable for valid saves.
			return nil, newErr("bad_request")
		}
		choices := []any{}
		for _, rawOutfit := range outfits {
			o, ok := rawOutfit.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			oid, err := refID(o["$key"])
			if err != nil {
				return nil, err
			}
			if int64(oid) == outfitRaw {
				continue
			}
			choices = append(choices, map[string]any{
				"value": int64(oid),
				"label": ed.outfitLabel(charIDFromRaw(charRaw), oid, o),
			})
		}
		charLabel := strconv.FormatInt(charRaw, 10)
		if rawName, has := names[strconv.FormatInt(charRaw, 10)]; has && rawName != nil {
			if s, ok := rawName.(string); ok {
				charLabel = s
			}
		}
		rows = append(rows, d.row(
			ed.outfitLabel(charIDFromRaw(charRaw), outfitRawU32(outfitRaw), outfit),
			charLabel,
			rowOptions{actions: []map[string]any{
				d.action("wear", d.translated("穿上这套", "Wear this outfit"), body, nil, true),
				d.jump("clothes", d.translated("添加服装", "Add clothing"), body),
				d.jump("kits", d.translated("整套穿搭目录", "Outfit kits"), body),
				d.action("outfit_copy", d.translated("从另一套复制", "Copy another outfit"), body, []map[string]any{
					d.editField("source", d.translated("来源穿搭", "Source outfit"), firstID, d.withChoices(choices)),
				}, true),
				d.action("outfit_export", d.translated("导出穿搭预设", "Export outfit preset"), body, nil, false),
				d.action("outfit_import", d.translated("导入穿搭预设", "Import outfit preset"), body, []map[string]any{
					d.editField("json", d.translated("预设 JSON", "Preset JSON"), "{}", withType("json")),
				}, true),
			}},
		))
		piecesRaw, err := advancedOutfitPieces(outfit)
		if err != nil {
			return nil, err
		}
		for _, rawPiece := range piecesRaw {
			piece, ok := rawPiece.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			id, err := refID(piece[pieceItemColumn])
			if err != nil {
				return nil, err
			}
			kind, err := refID(piece[pieceTypeColumn])
			if err != nil {
				return nil, err
			}
			unequipBody := map[string]any{"char": charRaw, "outfit": outfitRaw, "cid": int64(id)}
			rows = append(rows, d.row(
				ed.pieceLabel(id),
				d.Name(kind),
				rowOptions{actions: []map[string]any{
					d.action("unequip", d.translated("从此穿搭移除", "Remove from outfit"), unequipBody, nil, true),
				}},
			))
		}
	}
	return rows, nil
}

// charIDFromRaw is a small readability shim for values already range-checked
// by advancedWardrobeCharacter/advancedOutfitByRaw.
func charIDFromRaw(raw int64) uint32 { return uint32(raw) }

func outfitRawU32(raw int64) uint32 { return uint32(raw) }

// advancedOutfitList returns a character's outfit list, mirroring Dart's
// `(ch[_outfits] as List)`.
func advancedOutfitList(ch map[string]any) ([]any, error) {
	outfits, ok := ch[outfitsColumn].([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return outfits, nil
}

// advancedOutfitPieces returns an outfit's piece list, mirroring Dart's
// `(outfit[_pieces] as List)`.
func advancedOutfitPieces(outfit map[string]any) ([]any, error) {
	pieces, ok := outfit[piecesColumn].([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return pieces, nil
}

// advancedWardrobeCharacter resolves a raw integer character id the same way
// Dart's `_wardrobeCharacter(int id)` does. Out-of-range ids can never match a
// 32-bit `$key`, so they surface as layout_changed.
func (ed *editor) advancedWardrobeCharacter(raw int64) (map[string]any, error) {
	if raw < 0 || raw > 0xffffffff {
		return nil, newErr("layout_changed")
	}
	return ed.wardrobeCharacter(uint32(raw))
}

// advancedOutfitByRaw resolves a raw character/outfit pair the same way Dart's
// `_outfit(char, outfit)` does: a bad character raises layout_changed (from
// `_wardrobeCharacter`) before a bad outfit raises selection_changed.
func (ed *editor) advancedOutfitByRaw(charRaw, outfitRaw int64) (map[string]any, error) {
	if charRaw < 0 || charRaw > 0xffffffff {
		return nil, newErr("layout_changed")
	}
	if _, err := ed.wardrobeCharacter(uint32(charRaw)); err != nil {
		return nil, err
	}
	if outfitRaw < 0 || outfitRaw > 0xffffffff {
		return nil, newErr("selection_changed")
	}
	return ed.outfit(uint32(charRaw), uint32(outfitRaw))
}

// advancedVestRows ports game_updates.dart's `_vestRows`, which
// game_editor.dart inserts at the top of the wardrobe section.
func (ed *editor) advancedVestRows() ([]map[string]any, error) {
	d := ed.data
	chars, err := ed.wardrobeCharacters()
	if err != nil {
		return nil, err
	}
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	names := d.Map("outfits", "CHARACTERS")
	vestSlot := hashName("slotid_wardrobe_armor_torso")
	rows := []map[string]any{}
	for _, raw := range chars {
		ch, ok := raw.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		charID, err := refID(ch["$key"])
		if err != nil {
			return nil, err
		}
		if whoRaw, has := names[idKey(charID)]; !has || whoRaw == nil {
			continue
		} else {
			who := toString(whoRaw)
			count := 0
			for _, r := range records {
				if r.Table != inventoryTables[3] || r.Slot != vestSlot {
					continue
				}
				if r.Group < 0 || int(r.Group) >= len(groups) {
					continue
				}
				groupMap, ok := groups[r.Group].(map[string]any)
				if !ok {
					continue
				}
				owner, ok := asInt(groupMap[ownerCol])
				if !ok {
					continue
				}
				name, ok := characterName(owner)
				if ok && name == who {
					count++
				}
			}
			subtitle := d.translated("请先在游戏中购买防弹衣", "Buy a vest in the game first")
			actions := []map[string]any{}
			if count == 1 {
				subtitle = d.translated("游戏中已购买，可穿戴", "Owned; can equip")
				actions = append(actions, d.action(
					"wear_vest",
					d.translated("穿上已有防弹衣", "Equip owned vest"),
					map[string]any{"char": int64(charID)},
					nil,
					true,
				))
			}
			rows = append(rows, d.row(who+" · 防弹衣", subtitle, rowOptions{actions: actions}))
		}
	}
	return rows, nil
}

// advancedPresetIDs returns the outfit kit ids in game_data.json's PRESETS
// order. Go maps lose JSON key insertion order, so the ordered `_PRESETS`
// zlib/base64 blob (which is generated from the same table) is preferred and
// the map keys are only used as a sorted fallback.
func (ed *editor) advancedPresetIDs(presets map[string]any) []int64 {
	if raw, ok := ed.data.Value("clothing_data", "_PRESETS").(string); ok && raw != "" {
		if ids, ok := advancedDecodePresetBlob(raw); ok && len(ids) == len(presets) {
			all := true
			for _, id := range ids {
				if _, has := presets[strconv.FormatInt(id, 10)]; !has {
					all = false
					break
				}
			}
			if all {
				return ids
			}
		}
	}
	ids := make([]int64, 0, len(presets))
	for key := range presets {
		if id, err := strconv.ParseInt(key, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func advancedDecodePresetBlob(raw string) ([]int64, bool) {
	compressed, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, false
	}
	reader, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var entries [][]any
	if err := decoder.Decode(&entries); err != nil {
		return nil, false
	}
	ids := make([]int64, 0, len(entries))
	for _, entry := range entries {
		if len(entry) == 0 {
			return nil, false
		}
		id, ok := asInt(entry[0])
		if !ok {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// ---------- apply ----------

// applyAdvanced handles every action case in game_advanced.dart's
// `_advancedApply`. Unknown actions (including the view-only `outfit_export`,
// `wear_vest`, the native condition actions and `condition_health`) are left
// for other handlers / the main switch.
func (ed *editor) applyAdvanced(v map[string]any, action string) (bool, error) {
	switch action {
	case "wear":
		return true, ed.applyAdvancedWear(v)
	case "equip", "unequip", "outfit_copy", "outfit_swap", "outfit_kit", "outfit_import":
		return true, ed.applyAdvancedOutfitAction(v, action)
	case "clean":
		return true, ed.applyAdvancedClean()
	case "season":
		return true, ed.applyAdvancedSeason(v)
	case "skydive", "halo":
		return true, ed.applyAdvancedSkydive(action == "halo")
	case "cheat_flags":
		return true, ed.applyAdvancedCheatFlags()
	case "vehicle_mod":
		return true, ed.applyAdvancedVehicleMod(v)
	case "vehicle_mod_add":
		return true, ed.applyAdvancedVehicleModAdd(v)
	case "weapon_part":
		return true, ed.applyAdvancedWeaponPart(v)
	}
	return false, nil
}

// applyAdvancedWear ports `case 'wear'`.
func (ed *editor) applyAdvancedWear(v map[string]any) error {
	charRaw, err := intField(v, "char", nil, nil)
	if err != nil {
		return err
	}
	outfitRaw, err := intField(v, "outfit", nil, nil)
	if err != nil {
		return err
	}
	if _, err := ed.advancedOutfitByRaw(charRaw, outfitRaw); err != nil {
		return err
	}
	owner, err := ed.advancedWardrobeCharacter(charRaw)
	if err != nil {
		return err
	}
	for _, key := range []string{advancedWornColumn, advancedWornMirrorColumn} {
		if _, ok := owner[key].(map[string]any); !ok {
			return newErr("layout_changed")
		}
	}
	owner[advancedWornColumn] = hashRef(toUint32(outfitRaw))
	owner[advancedWornMirrorColumn] = hashRef(toUint32(outfitRaw))
	return nil
}

// applyAdvancedOutfitAction ports the shared `equip || unequip || outfit_copy
// || outfit_swap || outfit_kit || outfit_import` case.
func (ed *editor) applyAdvancedOutfitAction(v map[string]any, action string) error {
	charRaw, err := intField(v, "char", nil, nil)
	if err != nil {
		return err
	}
	outfitRaw, err := intField(v, "outfit", nil, nil)
	if err != nil {
		return err
	}
	target, err := ed.advancedOutfitByRaw(charRaw, outfitRaw)
	if err != nil {
		return err
	}
	ids, err := advancedOutfitIDs(target)
	if err != nil {
		return err
	}

	switch action {
	case "equip":
		piece, err := intField(v, "cid", nil, nil)
		if err != nil {
			return err
		}
		if !advancedInt64Contains(ids, piece) {
			ids = append(ids, piece)
		}
		return ed.advancedSetOutfit(charRaw, outfitRaw, ids, nil)
	case "unequip":
		piece, err := intField(v, "cid", nil, nil)
		if err != nil {
			return err
		}
		for i, id := range ids {
			if id == piece {
				ids = append(ids[:i], ids[i+1:]...)
				break
			}
		}
		return ed.advancedSetOutfit(charRaw, outfitRaw, ids, nil)
	case "outfit_copy", "outfit_swap":
		sourceRaw, err := intField(v, "source", nil, nil)
		if err != nil {
			return err
		}
		if sourceRaw < 0 || sourceRaw > 0xffffffff {
			return newErr("selection_changed")
		}
		other, err := ed.outfit(toUint32(charRaw), toUint32(sourceRaw))
		if err != nil {
			return err
		}
		sourcePieces, err := advancedOutfitPieces(other)
		if err != nil {
			return err
		}
		sourceIDs := make([]int64, 0, len(sourcePieces))
		sourceTypes := map[int64]int64{}
		for _, rawPiece := range sourcePieces {
			piece, ok := rawPiece.(map[string]any)
			if !ok {
				return newErr("layout_changed")
			}
			id, err := refID(piece[pieceItemColumn])
			if err != nil {
				return err
			}
			kind, err := refID(piece[pieceTypeColumn])
			if err != nil {
				return err
			}
			sourceIDs = append(sourceIDs, int64(id))
			sourceTypes[int64(id)] = int64(kind)
		}
		if sourceRaw == outfitRaw {
			return newErr("bad_request")
		}
		oldPiecesRaw, err := advancedOutfitPieces(target)
		if err != nil {
			return err
		}
		oldIDs := make([]int64, 0, len(oldPiecesRaw))
		oldTypes := map[int64]int64{}
		for _, rawPiece := range oldPiecesRaw {
			piece, ok := rawPiece.(map[string]any)
			if !ok {
				return newErr("layout_changed")
			}
			id, err := refID(piece[pieceItemColumn])
			if err != nil {
				return err
			}
			kind, err := refID(piece[pieceTypeColumn])
			if err != nil {
				return err
			}
			oldIDs = append(oldIDs, int64(id))
			oldTypes[int64(id)] = int64(kind)
		}
		if action == "outfit_swap" {
			// Validate the second `_setOutfit` up front so a failing swap cannot
			// leave the target outfit mutated in the cached tree.
			if len(oldIDs) > 32 {
				return newErr("bad_value")
			}
			seen := map[int64]bool{}
			for _, id := range oldIDs {
				if seen[id] {
					return newErr("bad_value")
				}
				seen[id] = true
			}
		}
		if err := ed.advancedSetOutfit(charRaw, outfitRaw, sourceIDs, sourceTypes); err != nil {
			return err
		}
		if action == "outfit_swap" {
			return ed.advancedSetOutfit(charRaw, sourceRaw, oldIDs, oldTypes)
		}
		return nil
	case "outfit_kit":
		kitRaw, err := intField(v, "kit", nil, nil)
		if err != nil {
			return err
		}
		kitIDs, kitTypes, found, err := ed.advancedKitPreset(kitRaw)
		if err != nil {
			return err
		}
		if !found {
			return newErr("bad_request")
		}
		return ed.advancedSetOutfit(charRaw, outfitRaw, kitIDs, kitTypes)
	default: // outfit_import
		return ed.applyAdvancedOutfitImport(v, charRaw, outfitRaw)
	}
}

// advancedOutfitIDs returns the item ids of an outfit in order.
func advancedOutfitIDs(outfit map[string]any) ([]int64, error) {
	pieces, err := advancedOutfitPieces(outfit)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(pieces))
	for _, rawPiece := range pieces {
		piece, ok := rawPiece.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		id, err := refID(piece[pieceItemColumn])
		if err != nil {
			return nil, err
		}
		ids = append(ids, int64(id))
	}
	return ids, nil
}

// advancedKitPreset looks up a clothing_data.PRESETS entry by the raw integer
// kit id (`'${integer(v, 'kit')}'` in Dart).
func (ed *editor) advancedKitPreset(kitRaw int64) ([]int64, map[int64]int64, bool, error) {
	raw, has := ed.data.Map("clothing_data", "PRESETS")[strconv.FormatInt(kitRaw, 10)]
	if !has || raw == nil {
		return nil, nil, false, nil
	}
	entries, ok := raw.([]any)
	if !ok {
		return nil, nil, false, newErr("internal_error", "preset is not a list")
	}
	ids := make([]int64, 0, len(entries))
	types := map[int64]int64{}
	for _, rawEntry := range entries {
		entry, ok := rawEntry.([]any)
		if !ok || len(entry) < 2 {
			return nil, nil, false, newErr("internal_error", "preset piece is not a pair")
		}
		idRaw, ok := asInt(entry[0])
		if !ok {
			return nil, nil, false, newErr("internal_error", "preset piece id is not an int")
		}
		kindRaw, ok := asInt(entry[1])
		if !ok {
			return nil, nil, false, newErr("internal_error", "preset piece type is not an int")
		}
		ids = append(ids, idRaw)
		types[idRaw] = kindRaw
	}
	return ids, types, true, nil
}

// advancedSetOutfit ports `_setOutfit` with int64 ids so raw out-of-range ids
// keep Dart's exact validation/hash-ref behaviour. Piece maps are cloned the
// same way `cloneJson` clones them and new pieces get the item/type pair with
// an explicit type when one is supplied.
func (ed *editor) advancedSetOutfit(charRaw, outfitRaw int64, ids []int64, explicitTypes map[int64]int64) error {
	d := ed.data
	target, err := ed.advancedOutfitByRaw(charRaw, outfitRaw)
	if err != nil {
		return err
	}
	oldPieces, err := advancedOutfitPieces(target)
	if err != nil {
		return err
	}
	known := map[int64]bool{}
	for _, raw := range d.List("clothing_data", "IDS") {
		if n, ok := asInt(raw); ok {
			known[n] = true
		}
	}
	existing := map[int64]map[string]any{}
	for _, raw := range oldPieces {
		piece, ok := raw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		id, err := refID(piece[pieceItemColumn])
		if err != nil {
			return err
		}
		existing[int64(id)] = piece
	}
	if len(ids) > 32 {
		return newErr("bad_value")
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			return newErr("bad_value")
		}
		seen[id] = true
		if !known[id] {
			if _, has := existing[id]; !has {
				if _, hasType := explicitTypes[id]; !hasType {
					return newErr("bad_value")
				}
			}
		}
	}
	ch, err := ed.wardrobeCharacter(toUint32(charRaw))
	if err != nil {
		return err
	}
	allOutfits, err := advancedOutfitList(ch)
	if err != nil {
		return err
	}
	type kindCount struct {
		kind  int64
		count int
	}
	observed := map[int64][]kindCount{}
	for _, rawOutfit := range allOutfits {
		o, ok := rawOutfit.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		pieces, err := advancedOutfitPieces(o)
		if err != nil {
			return err
		}
		for _, rawPiece := range pieces {
			piece, ok := rawPiece.(map[string]any)
			if !ok {
				return newErr("layout_changed")
			}
			id, err := refID(piece[pieceItemColumn])
			if err != nil {
				return err
			}
			kind, err := refID(piece[pieceTypeColumn])
			if err != nil {
				return err
			}
			entry := observed[int64(id)]
			found := false
			for i := range entry {
				if entry[i].kind == int64(kind) {
					entry[i].count++
					found = true
					break
				}
			}
			if !found {
				entry = append(entry, kindCount{kind: int64(kind), count: 1})
			}
			observed[int64(id)] = entry
		}
	}
	typesTable := d.Map("clothing_data", "TYPES")
	baseRaw := d.Value("clothing_data", "BASE")
	pieces := make([]any, 0, len(ids))
	for _, id := range ids {
		if existingPiece, has := existing[id]; has {
			copied := cloneValue(existingPiece).(map[string]any)
			if kind, hasType := explicitTypes[id]; hasType {
				copied[pieceTypeColumn] = hashRef(toUint32(kind))
			}
			pieces = append(pieces, copied)
			continue
		}
		var kind int64
		if explicit, has := explicitTypes[id]; has {
			kind = explicit
		} else if counts := observed[id]; len(counts) > 0 {
			// Dart's reduce keeps the earlier entry on ties (a.value >= b.value).
			best := counts[0]
			for _, candidate := range counts[1:] {
				if candidate.count > best.count {
					best = candidate
				}
			}
			kind = best.kind
		} else if rawKind, has := typesTable[strconv.FormatInt(id, 10)]; has {
			n, ok := asInt(rawKind)
			if !ok {
				return newErr("layout_changed")
			}
			kind = n
		} else {
			n, ok := asInt(baseRaw)
			if !ok {
				return newErr("layout_changed")
			}
			kind = n
		}
		pieces = append(pieces, map[string]any{
			pieceItemColumn: hashRef(toUint32(id)),
			pieceTypeColumn: hashRef(toUint32(kind)),
		})
	}
	target[piecesColumn] = pieces
	return nil
}

// applyAdvancedOutfitImport ports the preset import branch of the shared case.
func (ed *editor) applyAdvancedOutfitImport(v map[string]any, charRaw, outfitRaw int64) error {
	fromString := false
	var preset any
	if text, ok := v["json"].(string); ok {
		fromString = true
		decoded, err := advancedDecodeJSONStrict(text)
		if err != nil {
			// Dart's jsonDecode throws FormatException, which the sidecar
			// reports as internal_error rather than bad_value.
			return newErr("internal_error", "FormatException: "+err.Error())
		}
		preset = decoded
	} else {
		preset = v["json"]
	}
	presetMap, ok := preset.(map[string]any)
	if !ok {
		return newErr("bad_value")
	}
	if !advancedJSONNumberEquals(presetMap["version"], 1) ||
		!advancedJSONNumberEquals(presetMap["character"], charRaw) {
		return newErr("bad_value")
	}
	rawPieces, ok := presetMap["pieces"].([]any)
	if !ok {
		return newErr("bad_value")
	}
	if advancedDartJSONSize(preset, fromString) > 65536 {
		return newErr("bad_value")
	}
	ids := make([]int64, 0, len(rawPieces))
	types := map[int64]int64{}
	for _, rawPiece := range rawPieces {
		pair, ok := rawPiece.([]any)
		if !ok {
			// Dart's `.cast<List>()` throws a TypeError on a non-list element
			// (reported as internal_error by the sidecar).
			return newErr("internal_error", "preset piece is not a list")
		}
		if len(pair) != 2 {
			return newErr("bad_value")
		}
		item, ok := advancedPieceNumber(pair[0], fromString)
		if !ok {
			return newErr("bad_value")
		}
		kind, ok := advancedPieceNumber(pair[1], fromString)
		if !ok {
			return newErr("bad_value")
		}
		ids = append(ids, item)
		types[item] = kind
	}
	return ed.advancedSetOutfit(charRaw, outfitRaw, ids, types)
}

func advancedDecodeJSONStrict(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("unexpected trailing JSON")
		}
		return nil, err
	}
	return value, nil
}

// advancedJSONNumberEquals compares a decoded JSON value with an integer the
// way Dart's `==` does: numbers compare by value across int/double, while
// strings, booleans and null never match.
func advancedJSONNumberEquals(raw any, target int64) bool {
	switch x := raw.(type) {
	case int64:
		return x == target
	case int:
		return int64(x) == target
	case uint64:
		return x <= math.MaxInt64 && int64(x) == target
	case float64:
		return !math.IsNaN(x) && !math.IsInf(x, 0) && x == float64(target)
	case json.Number:
		text := x.String()
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n == target
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f == float64(target)
		}
		return false
	}
	return false
}

// advancedJSONIntegerSyntax reports whether raw looks like a JSON integer
// literal (no fraction or exponent), matching Dart's `is int` after jsonDecode.
func advancedJSONIntegerSyntax(text string) bool {
	if text == "" {
		return false
	}
	for i, r := range text {
		if i == 0 && (r == '-' || r == '+') {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// advancedPieceNumber validates one preset piece id/type: an int in
// [0, 0xffffffff]. For a JSON string source Dart requires an actual int
// literal ("1.0" decodes to a double and is rejected); maps coming from the
// host carry float64 numbers, which the old sidecar saw as ints after
// serialization, so integral floats are accepted there.
func advancedPieceNumber(raw any, fromString bool) (int64, bool) {
	switch x := raw.(type) {
	case int64:
		return x, x >= 0 && x <= 0xffffffff
	case int:
		return int64(x), x >= 0 && x <= 0xffffffff
	case uint64:
		return int64(x), x <= 0xffffffff
	case json.Number:
		text := x.String()
		if !advancedJSONIntegerSyntax(text) {
			return 0, false
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, n >= 0 && n <= 0xffffffff
	case float64:
		if fromString {
			return 0, false
		}
		if math.IsNaN(x) || math.IsInf(x, 0) || x != math.Trunc(x) || x < 0 || x > 0xffffffff {
			return 0, false
		}
		return int64(x), true
	}
	return 0, false
}

// advancedDartJSONSize returns the UTF-8 byte length of Dart's
// `jsonEncode(preset)`, used for the 65536-byte preset limit.
func advancedDartJSONSize(value any, fromString bool) int {
	return advancedDartJSONLen(advancedNormalizeJSON(value, fromString))
}

func advancedNormalizeJSON(value any, fromString bool) any {
	switch x := value.(type) {
	case json.Number:
		text := x.String()
		if advancedJSONIntegerSyntax(text) {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil {
				return n
			}
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f
		}
		return text
	case float64:
		if fromString {
			return x
		}
		// The legacy sidecar received operations through encoding/json, which
		// writes integral float64 values without a decimal point; Dart then
		// decodes them as ints.
		if !math.IsNaN(x) && !math.IsInf(x, 0) && x == math.Trunc(x) && x >= -9.2e18 && x <= 9.2e18 {
			return int64(x)
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, child := range x {
			out[k] = advancedNormalizeJSON(child, fromString)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, child := range x {
			out[i] = advancedNormalizeJSON(child, fromString)
		}
		return out
	}
	return value
}

func advancedDartJSONLen(value any) int {
	switch x := value.(type) {
	case nil:
		return 4 // null
	case bool:
		if x {
			return 4 // true
		}
		return 5 // false
	case int64:
		return len(strconv.FormatInt(x, 10))
	case int:
		return len(strconv.Itoa(x))
	case uint64:
		return len(strconv.FormatUint(x, 10))
	case float64:
		return len(formatDartDouble(x))
	case string:
		return len(appendJSONStringBytes(x))
	case json.Number:
		return len(x.String())
	case map[string]any:
		total := 2
		first := true
		for key, child := range x {
			if !first {
				total++
			}
			first = false
			total += len(appendJSONStringBytes(key)) + 1 + advancedDartJSONLen(child)
		}
		return total
	case []any:
		total := 2
		for i, child := range x {
			if i > 0 {
				total++
			}
			total += advancedDartJSONLen(child)
		}
		return total
	}
	return len(encodeJSON(value))
}

// appendJSONStringBytes encodes a string the way Dart's jsonEncode does and
// returns the UTF-8 bytes (quotes included).
func appendJSONStringBytes(text string) []byte {
	var buf bytes.Buffer
	appendJSONString(&buf, text)
	return buf.Bytes()
}

// applyAdvancedClean ports `case 'clean'`.
func (ed *editor) applyAdvancedClean() error {
	chars, err := ed.wardrobeCharacters()
	if err != nil {
		return err
	}
	defaults := []struct {
		key   string
		value any
	}{
		{"$0x00621e80", int64(0)},
		{"$0x7f35453e", int64(0)},
		{"$0x0a320cad", float64(0)},
		{"$0xb7389809", float64(0)},
		{"$0xc769678b", float64(0)},
		{"$0x2fd8f0da", float64(0)},
	}
	for _, raw := range chars {
		ch, ok := raw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		appearance, ok := ch[advancedAppearanceColumn].(map[string]any)
		if !ok {
			continue
		}
		for _, entry := range defaults {
			if _, has := appearance[entry.key]; has {
				appearance[entry.key] = entry.value
			}
		}
	}
	return nil
}

// applyAdvancedSeason ports `case 'season'`.
func (ed *editor) applyAdvancedSeason(v map[string]any) error {
	name, ok := v["name"].(string)
	if !ok {
		return newErr("bad_value")
	}
	seasonRaw, has := ed.data.Map("upkeep", "SEASONS")[name]
	if !has || !isInt(seasonRaw) {
		return newErr("bad_value")
	}
	season, _ := asInt(seasonRaw)
	root, err := ed.tree.Payload(advancedWorldBlock)
	if err != nil {
		return err
	}
	rootMap, ok := root.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	if !isInt(rootMap[advancedWorldSeason]) {
		return newErr("layout_changed")
	}
	rootMap[advancedWorldSeason] = season
	if cyclesRaw, hasCycles := ed.data.Map("upkeep", "SEASON_CYCLES")[name]; hasCycles && cyclesRaw != nil {
		cycles, ok := cyclesRaw.([]any)
		if !ok {
			return newErr("internal_error", "season cycles are not a list")
		}
		if current, isIntValue := asInt(rootMap[advancedWorldSeasonCycle]); isIntValue && isInt(rootMap[advancedWorldSeasonCycle]) {
			found := false
			for _, rawCycle := range cycles {
				if n, ok := asInt(rawCycle); ok && n == current {
					found = true
					break
				}
			}
			if !found {
				if len(cycles) == 0 {
					return newErr("internal_error", "season cycles are empty")
				}
				rootMap[advancedWorldSeasonCycle] = cycles[0]
			}
		}
	}
	return nil
}

// applyAdvancedSkydive ports `case 'skydive' || 'halo'`: lift the current
// coordinates and write them back through position().
func (ed *editor) applyAdvancedSkydive(halo bool) error {
	xyz, err := ed.coords()
	if err != nil {
		return err
	}
	numbers := make([]float64, 3)
	for i, raw := range xyz {
		f, ok := asNumber(raw)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return newErr("layout_changed", "Coordinate copies disagree")
		}
		numbers[i] = f
	}
	delta := 1000.0
	if halo {
		delta = 2500.0
	}
	numbers[2] += delta
	return ed.position(numbers)
}

// applyAdvancedCheatFlags ports `case 'cheat_flags'`: clear the world cheat
// flag and reset every TimeCheated statistic to zero.
func (ed *editor) applyAdvancedCheatFlags() error {
	var worldRoot map[string]any
	clearWorldFlag := false
	if ed.tree.Has(advancedWorldBlock) {
		root, err := ed.tree.Payload(advancedWorldBlock)
		if err != nil {
			return err
		}
		m, ok := root.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		worldRoot = m
		clearWorldFlag = isInt(m[advancedWorldCheated])
	}
	rows, err := ed.statistics()
	if err != nil {
		return err
	}
	type statTarget struct {
		table string
		index int
	}
	var targets []statTarget
	for _, row := range rows {
		if strings.ToLower(toString(row["stat"])) != "timescheated" {
			continue
		}
		if !isInt(row["value"]) {
			continue
		}
		index, ok := asInt(row["index"])
		if !ok {
			continue
		}
		targets = append(targets, statTarget{table: toString(row["table"]), index: int(index)})
	}
	if clearWorldFlag {
		worldRoot[advancedWorldCheated] = int64(0)
	}
	for _, target := range targets {
		if err := ed.setStat(target.table, target.index, int64(0)); err != nil {
			return err
		}
	}
	return nil
}

// ---------- vehicle modification helpers ----------

type advancedKit struct {
	TypeID uint32
	Parts  []uint32
}

func advancedKits(d *Data) ([]advancedKit, error) {
	raw := d.List("vehicle_parts_data", "KITS")
	out := make([]advancedKit, 0, len(raw))
	for _, entryRaw := range raw {
		entry, ok := entryRaw.([]any)
		if !ok || len(entry) < 2 {
			return nil, newErr("layout_changed")
		}
		typeRaw, ok := asInt(entry[0])
		if !ok {
			return nil, newErr("layout_changed")
		}
		partsRaw, ok := entry[1].([]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		parts := make([]uint32, 0, len(partsRaw))
		for _, rawPart := range partsRaw {
			n, ok := asInt(rawPart)
			if !ok {
				return nil, newErr("layout_changed")
			}
			parts = append(parts, toUint32(n))
		}
		out = append(out, advancedKit{TypeID: toUint32(typeRaw), Parts: parts})
	}
	return out, nil
}

func advancedAmbiguousSet(d *Data) map[uint32]bool {
	set := map[uint32]bool{}
	for _, raw := range d.List("vehicle_parts_data", "AMBIGUOUS") {
		if n, ok := asInt(raw); ok {
			set[toUint32(n)] = true
		}
	}
	return set
}

// advancedFindKit returns the index of the first kit containing item (-1 when
// none does), matching `kits.where((k) => k[1].contains(item)).firstOrNull`.
func advancedFindKit(kits []advancedKit, item uint32) int {
	for i := range kits {
		for _, p := range kits[i].Parts {
			if p == item {
				return i
			}
		}
	}
	return -1
}

func advancedKitHasPart(kit advancedKit, part int64) bool {
	if part < 0 || part > 0xffffffff {
		return false
	}
	wanted := uint32(part)
	for _, p := range kit.Parts {
		if p == wanted {
			return true
		}
	}
	return false
}

func advancedContainsInt64(list []int64, wanted int64) bool {
	for _, value := range list {
		if value == wanted {
			return true
		}
	}
	return false
}

func advancedInt64Contains(list []int64, wanted int64) bool {
	return advancedContainsInt64(list, wanted)
}

// advancedModTemplate mirrors one `_missingMods` entry (keyed by slot in Dart).
type advancedModTemplate struct {
	Slot    int64
	Kit     int
	Flag    any
	Label   string
	Choices []int64
}

// advancedMissingMods ports game_advanced.dart's `_missingMods`. It returns
// templates in insertion order (Dart map order), which `_modRows` needs.
func (ed *editor) advancedMissingMods(group, uid int64) ([]advancedModTemplate, error) {
	vehicle, err := ed.inv.record(group, uid)
	if err != nil {
		return nil, err
	}
	records, err := ed.inv.records()
	if err != nil {
		return nil, err
	}
	kids, err := ed.inv.children(group, uid)
	if err != nil {
		return nil, err
	}
	kits, err := advancedKits(ed.data)
	if err != nil {
		return nil, err
	}
	ambiguous := advancedAmbiguousSet(ed.data)
	groups, err := ed.inv.groups()
	if err != nil {
		return nil, err
	}
	taken := map[uint32]bool{}
	fitted := map[uint32]bool{}
	for _, kid := range kids {
		taken[kid.Slot] = true
		fitted[kid.Item] = true
	}
	templates := map[int64]*advancedModTemplate{}
	var order []int64
	conflicts := map[int64]bool{}
	for _, peer := range records {
		if peer.Table != inventoryTables[1] || peer.Item != vehicle.Item {
			continue
		}
		if peer.Group == group && peer.UID == uid {
			continue
		}
		parts, err := ed.inv.children(peer.Group, peer.UID)
		if err != nil {
			return nil, err
		}
		slotCounts := map[uint32]int{}
		for _, part := range parts {
			slotCounts[part.Slot]++
		}
		for _, part := range parts {
			if part.Table != mainTable || taken[part.Slot] || ambiguous[part.Item] || part.Amount != 1 {
				continue
			}
			sub, err := ed.inv.children(part.Group, part.UID)
			if err != nil {
				return nil, err
			}
			if len(sub) != 0 {
				continue
			}
			if slotCounts[part.Slot] != 1 {
				continue
			}
			kitIdx := advancedFindKit(kits, part.Item)
			if kitIdx < 0 {
				continue
			}
			if part.Group < 0 || int(part.Group) >= len(groups) {
				return nil, newErr("layout_changed")
			}
			groupMap, ok := groups[part.Group].(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			flagColumn, err := column(groupMap[part.Table], flagCol)
			if err != nil {
				return nil, err
			}
			if part.Index < 0 || part.Index >= len(flagColumn) {
				return nil, newErr("layout_changed")
			}
			flag := flagColumn[part.Index]
			slot := int64(part.Slot)
			previous := templates[slot]
			if previous != nil && (previous.Kit != kitIdx || !pythonEqual(previous.Flag, flag)) {
				conflicts[slot] = true
				continue
			}
			kit := kits[kitIdx]
			label := "Part"
			if value, has := ed.data.Map("vehicle_parts_data", "MOD_TYPES")[idKey(kit.TypeID)]; has && value != nil {
				label = toString(value)
			}
			choices := make([]int64, 0, len(kit.Parts))
			for _, p := range kit.Parts {
				if ambiguous[p] || fitted[p] {
					continue
				}
				choices = append(choices, int64(p))
			}
			if previous == nil {
				order = append(order, slot)
			}
			templates[slot] = &advancedModTemplate{
				Slot:    slot,
				Kit:     kitIdx,
				Flag:    flag,
				Label:   label,
				Choices: choices,
			}
		}
	}
	out := make([]advancedModTemplate, 0, len(order))
	for _, slot := range order {
		if conflicts[slot] {
			continue
		}
		template := templates[slot]
		if template == nil || len(template.Choices) == 0 {
			continue
		}
		out = append(out, *template)
	}
	return out, nil
}

// advancedModRows ports `_modRows`: rows for a vehicle's fitted parts plus the
// missing slots an equivalent vehicle of the same model supplies.
func (ed *editor) advancedModRows(group, uid int64) ([]map[string]any, error) {
	d := ed.data
	vehicle, err := ed.inv.record(group, uid)
	if err != nil {
		return nil, err
	}
	if vehicle.Table != inventoryTables[1] {
		return nil, newErr("bad_request")
	}
	kids, err := ed.inv.children(group, uid)
	if err != nil {
		return nil, err
	}
	kits, err := advancedKits(d)
	if err != nil {
		return nil, err
	}
	ambiguous := advancedAmbiguousSet(d)
	types := d.Map("vehicle_parts_data", "MOD_TYPES")
	rows := []map[string]any{}
	for _, part := range kids {
		if part.Table != mainTable {
			continue
		}
		if ambiguous[part.Item] {
			continue
		}
		kitIdx := advancedFindKit(kits, part.Item)
		if kitIdx < 0 {
			continue
		}
		kit := kits[kitIdx]
		slotCount := 0
		for _, kid := range kids {
			if kid.Slot == part.Slot {
				slotCount++
			}
		}
		shared := slotCount > 1
		fittedItems := map[uint32]bool{}
		for _, kid := range kids {
			fittedItems[kid.Item] = true
		}
		choices := []any{}
		for _, p := range kit.Parts {
			if !(p == part.Item || (!ambiguous[p] && !fittedItems[p])) {
				continue
			}
			position := 0
			for i, candidate := range kit.Parts {
				if candidate == p {
					position = i + 1
					break
				}
			}
			choices = append(choices, map[string]any{
				"value": int64(p),
				"label": fmt.Sprintf("%s · %d/%d", d.itemDisplayEnglish(p), position, len(kit.Parts)),
			})
		}
		actions := []map[string]any{}
		if !shared {
			actions = append(actions, d.action(
				"vehicle_mod",
				d.translated("更换配件", "Change part"),
				map[string]any{"group": group, "vehicle": uid, "uid": int64(part.UID)},
				[]map[string]any{
					d.editField("part", d.translated("配件", "Part"), int64(part.Item), d.withChoices(choices)),
				},
				true,
			))
		}
		title := "Part"
		if value, has := types[idKey(kit.TypeID)]; has && value != nil {
			title = toString(value)
		}
		rows = append(rows, d.row(title, d.itemDisplayEnglish(part.Item), rowOptions{actions: actions}))
	}
	missing, err := ed.advancedMissingMods(group, uid)
	if err != nil {
		return nil, err
	}
	for _, template := range missing {
		choices := make([]any, 0, len(template.Choices))
		for _, p := range template.Choices {
			choices = append(choices, map[string]any{
				"value": p,
				"label": d.itemDisplayEnglish(toUint32(p)),
			})
		}
		actions := []map[string]any{
			d.action(
				"vehicle_mod_add",
				d.translated("添加配件", "Add modification"),
				map[string]any{"group": group, "vehicle": uid, "slotId": template.Slot},
				[]map[string]any{
					d.editField("part", d.translated("配件", "Part"), template.Choices[0], d.withChoices(choices)),
				},
				true,
			),
		}
		rows = append(rows, d.row(
			template.Label,
			d.translated("此槽位可按同车型记录添加", "An equivalent vehicle supplies this missing slot"),
			rowOptions{actions: actions},
		))
	}
	return rows, nil
}

// applyAdvancedVehicleMod ports `case 'vehicle_mod'`.
func (ed *editor) applyAdvancedVehicleMod(v map[string]any) error {
	group, err := intField(v, "group", nil, nil)
	if err != nil {
		return err
	}
	vehicle, err := intField(v, "vehicle", nil, nil)
	if err != nil {
		return err
	}
	uid, err := intField(v, "uid", nil, nil)
	if err != nil {
		return err
	}
	row, err := ed.inv.record(group, uid)
	if err != nil {
		return err
	}
	part, err := intField(v, "part", nil, nil)
	if err != nil {
		return err
	}
	kids, err := ed.inv.children(group, vehicle)
	if err != nil {
		return err
	}
	kits, err := advancedKits(ed.data)
	if err != nil {
		return err
	}
	kitIdx := advancedFindKit(kits, row.Item)
	inKids := false
	for _, kid := range kids {
		if kid.UID == row.UID {
			inKids = true
			break
		}
	}
	if !inKids || row.Table != mainTable || kitIdx < 0 || !advancedKitHasPart(kits[kitIdx], part) {
		return newErr("bad_request")
	}
	if part >= 0 && part <= 0xffffffff {
		wanted := uint32(part)
		for _, kid := range kids {
			if kid.Item == wanted && kid.UID != row.UID {
				return newErr("bad_request")
			}
		}
	}
	slotCount := 0
	for _, kid := range kids {
		if kid.Slot == row.Slot {
			slotCount++
		}
	}
	if slotCount != 1 {
		return newErr("bad_request")
	}
	if part >= 0 && part <= 0xffffffff && advancedAmbiguousSet(ed.data)[uint32(part)] {
		return newErr("bad_request")
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	if group < 0 || int(group) >= len(groups) {
		return newErr("layout_changed")
	}
	groupMap, ok := groups[group].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	col, err := column(groupMap[mainTable], itemCol)
	if err != nil {
		return err
	}
	if row.Index < 0 || row.Index >= len(col) {
		return newErr("layout_changed")
	}
	signed, err := signedLike(col, part)
	if err != nil {
		return err
	}
	col[row.Index] = signed
	return nil
}

// applyAdvancedVehicleModAdd ports `case 'vehicle_mod_add'`.
func (ed *editor) applyAdvancedVehicleModAdd(v map[string]any) error {
	group, err := intField(v, "group", nil, nil)
	if err != nil {
		return err
	}
	vehicle, err := intField(v, "vehicle", nil, nil)
	if err != nil {
		return err
	}
	slot, err := intField(v, "slotId", nil, nil)
	if err != nil {
		return err
	}
	part, err := intField(v, "part", nil, nil)
	if err != nil {
		return err
	}
	templates, err := ed.advancedMissingMods(group, vehicle)
	if err != nil {
		return err
	}
	var template *advancedModTemplate
	for i := range templates {
		if templates[i].Slot == slot {
			template = &templates[i]
			break
		}
	}
	if template == nil || !advancedContainsInt64(template.Choices, part) {
		return newErr("selection_changed")
	}
	node := map[string]any{
		"table": mainTable,
		"item":  part,
		"slot":  slot,
		"qty":   int64(1),
		"flag":  template.Flag,
	}
	if _, isBool := template.Flag.(bool); !isBool && template.Flag != nil {
		// Dart's `inventory.insert` copies the raw flag value; insertNode only
		// accepts bool directly, so pass any other type through `extra`.
		node["extra"] = map[string]any{flagCol: template.Flag}
	}
	return ed.inv.insert(group, vehicle, []map[string]any{node})
}

// ---------- weapon parts ----------

// advancedWeaponOptionAllowed mirrors `_weaponOptions(row).contains(part)`
// without materialising or ordering the full option list.
func (ed *editor) advancedWeaponOptionAllowed(row InvRecord, part int64) (bool, error) {
	if row.Group < 0 || int(row.Group) >= len(ed.tree.Document.Sections) && false {
		return false, nil
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return false, err
	}
	if row.Group < 0 || int(row.Group) >= len(groups) {
		return false, newErr("layout_changed")
	}
	parents, err := column(groups[row.Group], parentList)
	if err != nil {
		return false, err
	}
	if row.Parent < 0 || int(row.Parent) >= len(parents) {
		return false, nil
	}
	parentRaw := parents[row.Parent]
	if !isInt(parentRaw) {
		return false, newErr("internal_error", "weapon parent is not an int")
	}
	parentUID, _ := asInt(parentRaw)
	container, err := ed.inv.record(row.Group, parentUID)
	if err != nil {
		return false, err
	}
	parts := ed.data.Map("weapon_parts_data", "PARTS")
	specRaw, hasSpec := parts[idKey(row.Item)]
	if !hasSpec || specRaw == nil {
		return false, nil
	}
	spec, ok := specRaw.([]any)
	if !ok {
		return false, newErr("internal_error", "weapon part spec is not a list")
	}
	weaponParts := ed.data.Map("weapon_parts_data", "WEAPON_PARTS")
	if _, has := weaponParts[idKey(container.Item)]; !has {
		return false, nil
	}
	kids, err := ed.inv.children(row.Group, container.UID)
	if err != nil {
		return false, err
	}
	sameSlot := 0
	for _, kid := range kids {
		if kid.Slot == row.Slot {
			sameSlot++
		}
	}
	if sameSlot != 1 {
		return false, nil
	}
	if len(spec) == 0 {
		return false, newErr("internal_error", "weapon part spec is empty")
	}
	category := spec[0]
	if part == int64(row.Item) {
		return true, nil
	}
	if part < 0 || part > 0xffffffff {
		return false, nil
	}
	wanted := uint32(part)
	inPool := false
	global := false
	for _, raw := range ed.data.List("weapon_parts_data", "GLOBAL") {
		if pythonEqual(raw, category) {
			global = true
			break
		}
	}
	if global {
		for key := range parts {
			n, err := strconv.ParseInt(key, 10, 64)
			if err != nil {
				return false, newErr("internal_error", "weapon part key is not an int")
			}
			if n == part {
				inPool = true
				break
			}
		}
	} else {
		poolRaw, ok := weaponParts[idKey(container.Item)].([]any)
		if !ok {
			return false, newErr("internal_error", "weapon parts are not a list")
		}
		for _, raw := range poolRaw {
			if n, ok := asInt(raw); ok && n == part {
				inPool = true
				break
			}
		}
	}
	if !inPool {
		return false, nil
	}
	candidateRaw, hasCandidate := parts[strconv.FormatInt(part, 10)]
	if !hasCandidate || candidateRaw == nil {
		return false, nil
	}
	candidateSpec, ok := candidateRaw.([]any)
	if !ok {
		return false, newErr("internal_error", "weapon part spec is not a list")
	}
	if len(candidateSpec) == 0 {
		return false, newErr("internal_error", "weapon part spec is empty")
	}
	if !pythonEqual(candidateSpec[0], category) {
		return false, nil
	}
	for _, kid := range kids {
		if kid.Item == wanted {
			return false, nil
		}
	}
	return true, nil
}

// applyAdvancedWeaponPart ports `case 'weapon_part'` from `_advancedApply`
// (which runs before the older main-switch fallback in game_editor.dart).
func (ed *editor) applyAdvancedWeaponPart(v map[string]any) error {
	group, err := intField(v, "group", nil, nil)
	if err != nil {
		return err
	}
	uid, err := intField(v, "uid", nil, nil)
	if err != nil {
		return err
	}
	row, err := ed.inv.record(group, uid)
	if err != nil {
		return err
	}
	part, err := intField(v, "part", nil, nil)
	if err != nil {
		return err
	}
	allowed, err := ed.advancedWeaponOptionAllowed(row, part)
	if err != nil {
		return err
	}
	if !allowed {
		return newErr("bad_request")
	}
	groups, err := ed.inv.groups()
	if err != nil {
		return err
	}
	if row.Group < 0 || int(row.Group) >= len(groups) {
		return newErr("layout_changed")
	}
	groupMap, ok := groups[row.Group].(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	col, err := column(groupMap[row.Table], itemCol)
	if err != nil {
		return err
	}
	if row.Index < 0 || row.Index >= len(col) {
		return newErr("layout_changed")
	}
	signed, err := signedLike(col, part)
	if err != nil {
		return err
	}
	col[row.Index] = signed
	return nil
}
