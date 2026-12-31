package xcengine

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	wardrobeBlock   uint32 = 0x9653b39d
	wardrobeChars          = "$0x32fe6867"
	outfitsColumn          = "$0x05d6ce7c"
	piecesColumn           = "$0xfb5bb20d"
	pieceItemColumn        = "$0x65121749"
	pieceTypeColumn        = "$0x3eaddcd7"
)

type npcLook struct {
	ID       string
	Name     string
	Who      string
	About    string
	Pieces   [][2]string
	FaceHash string // 8 lowercase hex digits: the bundled face thumbnail under faces/npc/<hash>.webp
}

func (ed *editor) npcLooks() []npcLook {
	list := ed.data.ExtrasList("npcLooks")
	out := make([]npcLook, 0, len(list))
	for _, raw := range list {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		look := npcLook{
			ID:    toString(m["id"]),
			Name:  toString(m["name"]),
			Who:   toString(m["who"]),
			About: strings.TrimSpace(toString(m["about"])),
		}
		// Each character's model is named "cs_<id>" (see save-garage's
		// npc/index.json); its bundled face thumbnail is keyed by the model
		// name's joaat hash. Skip the "story_*" placeholders, which have no model.
		if !strings.HasPrefix(look.ID, "story_") {
			look.FaceHash = fmt.Sprintf("%08x", hashName("cs_"+look.ID))
		}
		if pieces, ok := m["outfit"].([]any); ok {
			for _, p := range pieces {
				pair, ok := p.([]any)
				if !ok || len(pair) < 2 {
					continue
				}
				look.Pieces = append(look.Pieces, [2]string{toString(pair[0]), toString(pair[1])})
			}
		}
		out = append(out, look)
	}
	return out
}

func npcLookWho(who string) (string, bool) {
	switch who {
	case "jason":
		return "Jason", true
	case "lucia":
		return "Lucia", true
	}
	return "", false
}

func (ed *editor) extrasPieceLabel(id uint32) string {
	if text, ok := ed.data.Map("clothing_data", "TEXT")[idKey(id)].(string); ok && text != "" {
		return text
	}
	if garments, ok := ed.data.Value("garment_names_data", "GARMENTS").(map[string]any); ok {
		if name, ok := garments[idKey(id)].(string); ok && name != "" {
			return name
		}
	}
	return hashHex(id)
}

func (ed *editor) wardrobeCharacters() ([]any, error) {
	payload, err := ed.tree.Payload(wardrobeBlock)
	if err != nil {
		return nil, err
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	list, ok := root[wardrobeChars].([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	return list, nil
}

func (ed *editor) wardrobeCharacter(id uint32) (map[string]any, error) {
	chars, err := ed.wardrobeCharacters()
	if err != nil {
		return nil, err
	}
	var matches []map[string]any
	for _, raw := range chars {
		ch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ref, err := refID(ch["$key"])
		if err != nil {
			continue
		}
		if ref == id {
			matches = append(matches, ch)
		}
	}
	if len(matches) != 1 {
		return nil, newErr("layout_changed")
	}
	return matches[0], nil
}

func (ed *editor) outfit(char, outfit uint32) (map[string]any, error) {
	ch, err := ed.wardrobeCharacter(char)
	if err != nil {
		return nil, err
	}
	list, ok := ch[outfitsColumn].([]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	var matches []map[string]any
	for _, raw := range list {
		o, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ref, err := refID(o["$key"])
		if err != nil {
			continue
		}
		if ref == outfit {
			matches = append(matches, o)
		}
	}
	if len(matches) != 1 {
		return nil, newErr("selection_changed")
	}
	return matches[0], nil
}

func (ed *editor) pieceLabel(id uint32) string {
	if name, ok := ed.data.Map("garment_names_data", "NAMES")[idKey(id)].(string); ok && name != "" {
		return name
	}
	if text, ok := ed.data.Map("clothing_data", "TEXT")[idKey(id)].(string); ok && text != "" {
		return text
	}
	return ed.data.Name(id)
}

func (ed *editor) outfitLabel(_ uint32, _ uint32, outfit map[string]any) string {
	pieces, _ := outfit[piecesColumn].([]any)
	if len(pieces) == 0 {
		return "Empty outfit"
	}
	var labels []string
	limit := 2
	if len(pieces) < limit {
		limit = len(pieces)
	}
	for i := 0; i < limit; i++ {
		piece, ok := pieces[i].(map[string]any)
		if !ok {
			continue
		}
		id, err := refID(piece[pieceItemColumn])
		if err != nil {
			continue
		}
		labels = append(labels, ed.pieceLabel(id))
	}
	return strings.Join(labels, " + ")
}

func (ed *editor) npcLookActions(look npcLook) ([]map[string]any, error) {
	d := ed.data
	if len(look.Pieces) == 0 {
		return []map[string]any{}, nil
	}
	names := d.Map("outfits", "CHARACTERS")
	chars, err := ed.wardrobeCharacters()
	if err != nil {
		return nil, err
	}
	actions := []map[string]any{}
	for _, raw := range chars {
		ch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		charID, err := refID(ch["$key"])
		if err != nil {
			return nil, err
		}
		outfits, _ := ch[outfitsColumn].([]any)
		if len(outfits) == 0 {
			continue
		}
		charName := strconv.FormatUint(uint64(charID), 10)
		if name, ok := names[idKey(charID)].(string); ok {
			charName = name
		}
		first, _ := outfits[0].(map[string]any)
		firstID, _ := refID(first["$key"])
		choices := make([]any, 0, len(outfits))
		for _, rawOutfit := range outfits {
			o, ok := rawOutfit.(map[string]any)
			if !ok {
				continue
			}
			oid, err := refID(o["$key"])
			if err != nil {
				continue
			}
			choices = append(choices, map[string]any{
				"value": int64(oid),
				"label": ed.outfitLabel(charID, oid, o),
			})
		}
		actions = append(actions, d.action(
			"npc_outfit",
			d.translated("套用到 "+charName+" 的穿搭", "Apply to "+charName+" outfit"),
			map[string]any{"char": int64(charID), "npc": look.ID},
			[]map[string]any{
				d.editField("outfit", d.translated("目标穿搭", "Target outfit"), int64(firstID), d.withChoices(choices)),
			},
			true,
		))
	}
	return actions, nil
}

func (ed *editor) viewNpcWardrobe(query map[string]string) ([]map[string]any, []map[string]any, error) {
	d := ed.data
	looks := ed.npcLooks()
	if npcID, has := query["npc"]; has {
		var look *npcLook
		for i := range looks {
			if looks[i].ID == npcID {
				look = &looks[i]
				break
			}
		}
		if look == nil {
			return nil, nil, newErr("bad_request")
		}
		who := "Lucia"
		if named, ok := npcLookWho(look.Who); ok {
			who = named
		}
		rows := []map[string]any{
			d.row(npcNameLabel(look.Name), d.translated(
				strconv.Itoa(len(look.Pieces))+" 件服装 · 目标体型 "+who,
				strconv.Itoa(len(look.Pieces))+" pieces · "+look.Who,
			), rowOptions{}),
		}
		for _, piece := range look.Pieces {
			rows = append(rows, d.row(ed.extrasPieceLabel(parseHexID(piece[0])), "0x"+piece[1], rowOptions{}))
		}
		return rows, []map[string]any{}, nil
	}
	rows := []map[string]any{}
	for _, look := range looks {
		who := "Lucia"
		if named, ok := npcLookWho(look.Who); ok {
			who = named
		}
		subtitle := strconv.Itoa(len(look.Pieces)) + " 件 · " + who
		if look.About != "" {
			subtitle += " · " + look.About
		}
		actions, err := ed.npcLookActions(look)
		if err != nil {
			return nil, nil, err
		}
		actions = append(actions, d.jump("npcwardrobe", d.translated("查看部件", "View pieces"), map[string]any{"npc": look.ID}))
		rows = append(rows, d.row(npcNameLabel(look.Name), subtitle, rowOptions{
			actions: actions,
			metadata: map[string]any{
				"npcLook": map[string]any{
					"id":       look.ID,
					"name":     look.Name,
					"who":      look.Who,
					"faceHash": look.FaceHash,
				},
			},
		}))
	}
	return rows, []map[string]any{}, nil
}

// setOutfit ports game_advanced.dart's _setOutfit: replaces an outfit's piece
// list while keeping existing piece maps (and their extra fields) intact.
func (ed *editor) setOutfit(char, outfit uint32, ids []uint32, explicitTypes map[uint32]uint32) error {
	d := ed.data
	target, err := ed.outfit(char, outfit)
	if err != nil {
		return err
	}
	old, _ := target[piecesColumn].([]any)
	known := map[uint32]bool{}
	for _, raw := range d.List("clothing_data", "IDS") {
		if n, ok := asInt(raw); ok {
			known[toUint32(n)] = true
		}
	}
	existing := map[uint32]map[string]any{}
	for _, raw := range old {
		piece, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, err := refID(piece[pieceItemColumn])
		if err != nil {
			continue
		}
		existing[id] = piece
	}
	if len(ids) > 32 {
		return newErr("bad_value")
	}
	seen := map[uint32]bool{}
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
	ch, err := ed.wardrobeCharacter(char)
	if err != nil {
		return err
	}
	allOutfits, _ := ch[outfitsColumn].([]any)
	observed := map[uint32]map[uint32]int64{}
	for _, rawOutfit := range allOutfits {
		o, ok := rawOutfit.(map[string]any)
		if !ok {
			continue
		}
		pieces, _ := o[piecesColumn].([]any)
		for _, rawPiece := range pieces {
			piece, ok := rawPiece.(map[string]any)
			if !ok {
				continue
			}
			id, err1 := refID(piece[pieceItemColumn])
			kind, err2 := refID(piece[pieceTypeColumn])
			if err1 != nil || err2 != nil {
				continue
			}
			if observed[id] == nil {
				observed[id] = map[uint32]int64{}
			}
			observed[id][kind]++
		}
	}
	types := d.Map("clothing_data", "TYPES")
	baseKind, _ := asInt(d.Value("clothing_data", "BASE"))
	pieces := make([]any, 0, len(ids))
	for _, id := range ids {
		if existingPiece, has := existing[id]; has {
			copied := cloneValue(existingPiece).(map[string]any)
			if kind, hasType := explicitTypes[id]; hasType {
				copied[pieceTypeColumn] = hashRef(kind)
			}
			pieces = append(pieces, copied)
			continue
		}
		var kind uint32
		if explicit, has := explicitTypes[id]; has {
			kind = explicit
		} else if counts := observed[id]; len(counts) > 0 {
			var bestCount int64 = -1
			bestKey := uint32(0)
			keys := make([]uint32, 0, len(counts))
			for k := range counts {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
			for _, k := range keys {
				if counts[k] > bestCount {
					bestCount = counts[k]
					bestKey = k
				}
			}
			kind = bestKey
		} else if rawKind, has := types[idKey(id)]; has {
			if n, ok := asInt(rawKind); ok {
				kind = toUint32(n)
			} else if n, ok := asInt(baseKind); ok {
				kind = toUint32(n)
			}
		} else if baseKind != 0 {
			kind = toUint32(baseKind)
		}
		pieces = append(pieces, map[string]any{
			pieceItemColumn: hashRef(id),
			pieceTypeColumn: hashRef(kind),
		})
	}
	target[piecesColumn] = pieces
	return nil
}

func (ed *editor) applyNpcOutfit(v map[string]any) error {
	charRaw, err := intField(v, "char", nil, nil)
	if err != nil {
		return err
	}
	outfitRaw, err := intField(v, "outfit", nil, nil)
	if err != nil {
		return err
	}
	npcID := toString(v["npc"])
	var look *npcLook
	looks := ed.npcLooks()
	for i := range looks {
		if looks[i].ID == npcID {
			look = &looks[i]
			break
		}
	}
	if look == nil {
		return newErr("bad_request")
	}
	if len(look.Pieces) == 0 {
		return newErr("bad_value", "这个外观没有服装部件")
	}
	var ids []uint32
	types := map[uint32]uint32{}
	for _, piece := range look.Pieces {
		id := parseHexID(piece[0])
		kind := parseHexID(piece[1])
		if _, has := types[id]; has {
			continue
		}
		ids = append(ids, id)
		types[id] = kind
	}
	return ed.setOutfit(toUint32(charRaw), toUint32(outfitRaw), ids, types)
}

// currentCharOutfits resolves the active player character to its wardrobe
// character entry and returns its char hash plus the outfit choices (value →
// label) for applying a look to the character's outfits. The name is the
// character's display name.
func (ed *editor) currentCharOutfits() (charHash uint32, name string, choices []any, err error) {
	active, err := ed.active()
	if err != nil {
		return 0, "", nil, err
	}
	// The wardrobe characters are keyed by joaat('player_lucia') / ('player_jason').
	var targetHash uint32
	switch active {
	case "Lucia":
		targetHash = hashName("player_lucia")
		name = "Lucia"
	case "Jason":
		targetHash = hashName("player_jason")
		name = "Jason"
	default:
		// A non-standard active model: resolve by its name hash as a fallback.
		targetHash = hashName("player_" + strings.ToLower(active))
		name = active
	}
	chars, err := ed.wardrobeCharacters()
	if err != nil {
		return 0, "", nil, err
	}
	for _, raw := range chars {
		ch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		charID, err := refID(ch["$key"])
		if err != nil {
			continue
		}
		if charID != targetHash {
			continue
		}
		outfits, _ := ch[outfitsColumn].([]any)
		if len(outfits) == 0 {
			continue
		}
		for _, rawOutfit := range outfits {
			o, ok := rawOutfit.(map[string]any)
			if !ok {
				continue
			}
			oid, err := refID(o["$key"])
			if err != nil {
				continue
			}
			choices = append(choices, map[string]any{
				"value": int64(oid),
				"label": ed.outfitLabel(charID, oid, o),
			})
		}
		return charID, name, choices, nil
	}
	return 0, "", nil, newErr("layout_changed")
}
