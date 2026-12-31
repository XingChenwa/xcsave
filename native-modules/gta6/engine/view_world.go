package xcengine

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	characterBlock uint32 = 0x22a87829
	physiqueBlock  uint32 = 0x46f14889
	healthBlock    uint32 = 0xe528fe31
)

var (
	clockTextRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2})?$`)
	deathStatRe = regexp.MustCompile(`(?i)death|arrest|busted|wasted`)
)

type conditionField struct {
	Character    string
	Key          string
	Label        string
	Value        any
	Min          any
	Max          any
	Mirrors      []statRow
	Attribute    int
	HasAttribute bool
	Owner        string
	Fitness      []any
}

func isStrictInt(v any) bool {
	switch v.(type) {
	case int64, int:
		return true
	}
	return false
}

func dartMax(a, b any) any {
	an, _ := asNumber(a)
	bn, _ := asNumber(b)
	if bn > an {
		return b
	}
	return a
}

func dartListString(values []any) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, dartNumString(v))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// ---------- player ----------

func (ed *editor) viewPlayer() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	active, err := ed.active()
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	// 当前角色的头像信息（Lucia/Jason 主角，前端按 character 名映射本地头像）。
	playerMeta := map[string]any{}
	if playerFaces[active] {
		playerMeta = map[string]any{
			"character": active,
		}
	}
	rows = append(rows, d.row(d.translated("当前角色", "Active character"), active, rowOptions{
		metadata: map[string]any{"playerModel": playerMeta},
		actions: []map[string]any{
			d.action("active", d.translated("切换角色", "Switch character"), nil, []map[string]any{
				d.editField("name", d.translated("角色", "Character"), active, d.withChoices([]any{
					map[string]any{"value": "Lucia", "label": "Lucia"},
					map[string]any{"value": "Jason", "label": "Jason"},
				})),
			}, false),
		},
	}))
	models := d.List("ped_data", "PERSONALITIES")
	choices := make([]any, 0, len(models))
	for _, raw := range models {
		p, ok := raw.([]any)
		if !ok || len(p) < 3 {
			continue
		}
		choices = append(choices, map[string]any{
			"value": p[0],
			"label": toString(p[1]) + " · " + toString(p[2]),
		})
	}
	rows = append(rows, d.row(d.translated("人物模型", "Player personality"), active, rowOptions{
		actions: []map[string]any{
			d.action("player_model", d.translated("写入模型", "Set model"), nil, []map[string]any{
				d.editField("model", d.translated("模型", "Personality"), int64(hashName("player_lucia")), d.withChoices(choices)),
			}, true),
		},
	}))

	// 外观换装：把适合当前角色体型的外观套用到当前角色，复用 npcwardrobe 的
	// 同一套机制，让玩家模型页也能像 save-garage 一样点选即换装。
	charHash, charName, outfitChoices, err := ed.currentCharOutfits()
	if err == nil && len(outfitChoices) > 0 {
		firstOutfit := int64(0)
		if first, ok := outfitChoices[0].(map[string]any); ok {
			if v, ok := first["value"].(int64); ok {
				firstOutfit = v
			}
		}
		looks := ed.npcLooks()
		// 只列出适合当前角色体型的外观（Lucia → fr1/lucia，Jason → mr1/jason）。
		for _, look := range looks {
			if len(look.Pieces) == 0 {
				continue
			}
			if look.Who != "" && look.Who != strings.ToLower(charName) {
				continue
			}
			subtitle := strconv.Itoa(len(look.Pieces)) + " 件"
			if look.About != "" {
				subtitle += " · " + look.About
			}
			rows = append(rows, d.row(npcNameLabel(look.Name), subtitle, rowOptions{
				category: "look",
				metadata: map[string]any{
					"npcLook": map[string]any{
						"id":       look.ID,
						"name":     look.Name,
						"who":      look.Who,
						"faceHash": look.FaceHash,
					},
				},
				actions: []map[string]any{
					d.action(
						"npc_outfit",
						d.translated("套用到 "+charName, "Apply to "+charName),
						map[string]any{"char": int64(charHash), "npc": look.ID},
						[]map[string]any{
							d.editField("outfit", d.translated("目标穿搭", "Target outfit"), firstOutfit, d.withChoices(outfitChoices)),
						},
						true,
					),
				},
			}))
		}
	}
	return rows, []map[string]any{}, nil
}

func (ed *editor) setModel(id int64) error {
	if _, err := ed.active(); err != nil {
		return err
	}
	if id <= 0 || id > 0xffffffff {
		return newErr("bad_value")
	}
	payload, err := ed.tree.Payload(healthBlock)
	if err != nil {
		return err
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	root["$0x4e97df33"] = id
	block, err := ed.tree.Block(0xec2a7ce9)
	if err != nil {
		return err
	}
	targetRaw, err := at(block, playerB...)
	if err != nil {
		return err
	}
	target, ok := targetRaw.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	signed := id
	if id > 0x7fffffff {
		signed = id - 0x100000000
	}
	target["$0x72f469e2"] = signed
	return nil
}

func (ed *editor) applyActive(v map[string]any) error {
	name := toString(v["name"])
	if name != "Lucia" && name != "Jason" {
		return newErr("bad_request")
	}
	return ed.setModel(int64(hashName("player_" + strings.ToLower(name))))
}

func (ed *editor) applyPlayerModel(v map[string]any) error {
	id, err := intField(v, "model", nil, nil)
	if err != nil {
		return err
	}
	return ed.setModel(id)
}

// ---------- world / coords / clock ----------

func (ed *editor) coords() ([]any, error) {
	blockA, err := ed.tree.Block(healthBlock)
	if err != nil {
		return nil, err
	}
	pathA := []any{"$0x7a47cb05", "$0xe528fe31", "$0x0c928991"}
	aRaw, err := at(blockA, pathA...)
	if err != nil {
		return nil, err
	}
	a, ok := aRaw.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	blockB, err := ed.tree.Block(0xec2a7ce9)
	if err != nil {
		return nil, err
	}
	pathB := append(append([]any{}, playerB...), "$0x2118c848")
	bRaw, err := at(blockB, pathB...)
	if err != nil {
		return nil, err
	}
	b, ok := bRaw.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	result := make([]any, 0, 3)
	for _, key := range []string{"$x", "$y", "$z"} {
		av, aok := asNumber(a[key])
		bv, bok := asNumber(b[key])
		if !aok || !bok || math.IsInf(av, 0) || math.IsNaN(av) || math.Abs(av-bv) > 25 {
			return nil, newErr("layout_changed", "Coordinate copies disagree")
		}
		result = append(result, a[key])
	}
	return result, nil
}

func (ed *editor) position(xyz []float64) error {
	if _, err := ed.coords(); err != nil {
		return err
	}
	if len(xyz) != 3 {
		return newErr("bad_value")
	}
	for _, v := range xyz {
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return newErr("bad_value")
		}
	}
	blockA, err := ed.tree.Block(healthBlock)
	if err != nil {
		return err
	}
	valueA := map[string]any{"$x": xyz[0], "$y": xyz[1], "$z": xyz[2]}
	if err := putAt(blockA, []any{"$0x7a47cb05", "$0xe528fe31", "$0x0c928991"}, valueA); err != nil {
		return err
	}
	blockB, err := ed.tree.Block(0xec2a7ce9)
	if err != nil {
		return err
	}
	valueB := map[string]any{"$x": xyz[0], "$y": xyz[1], "$z": xyz[2]}
	pathB := append(append([]any{}, playerB...), "$0x2118c848")
	if err := putAt(blockB, pathB, valueB); err != nil {
		return err
	}
	return nil
}

func (ed *editor) applyPosition(v map[string]any) error {
	x, err := numberField(v, "x")
	if err != nil {
		return err
	}
	y, err := numberField(v, "y")
	if err != nil {
		return err
	}
	z, err := numberField(v, "z")
	if err != nil {
		return err
	}
	return ed.position([]float64{x, y, z})
}

func (ed *editor) setClock(text string) error {
	if _, err := ed.clockFields(); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(text)
	if !clockTextRe.MatchString(trimmed) {
		return newErr("bad_value")
	}
	datePart := strings.Replace(trimmed[:10], " ", "T", 1)
	timePart := strings.TrimLeft(trimmed[10:], " T")
	ymd := strings.Split(datePart, "-")
	hms := strings.Split(timePart, ":")
	if len(ymd) != 3 || len(hms) < 2 {
		return newErr("bad_value")
	}
	year, err1 := strconv.Atoi(ymd[0])
	month, err2 := strconv.Atoi(ymd[1])
	day, err3 := strconv.Atoi(ymd[2])
	hour, err4 := strconv.Atoi(hms[0])
	minute, err5 := strconv.Atoi(hms[1])
	second := 0
	var err6 error
	if len(hms) > 2 {
		second, err6 = strconv.Atoi(hms[2])
	}
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil {
		return newErr("bad_value")
	}
	if year < 1970 || year > 2037 {
		return newErr("bad_value")
	}
	date := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	normalized := strings.Replace(trimmed, " ", "T", 1)
	if date.Format("2006-01-02T15:04") != normalized[:16] {
		return newErr("bad_value")
	}
	values := []int64{int64(hour), int64(minute), int64(second), int64(day), int64(month - 1), int64(year)}
	keys := ed.data.List("world", "KEYS")
	for _, blockID := range []uint32{0x765fb4e3, 0x5399d3f4} {
		payload, err := ed.tree.Payload(blockID)
		if err != nil {
			return err
		}
		root, ok := payload.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		for i, rawKey := range keys {
			if i >= len(values) {
				break
			}
			root[toString(rawKey)] = values[i]
		}
	}
	if ed.tree.Has(0xec2a7ce9) {
		block, err := ed.tree.Block(0xec2a7ce9)
		if err != nil {
			return err
		}
		pRaw, err := at(block, playerB...)
		if err != nil {
			return err
		}
		if p, ok := pRaw.(map[string]any); ok {
			if _, isInt := p["$0x98775f68"].(int64); isInt {
				p["$0x98775f68"] = date.Unix()
			}
		}
	}
	return nil
}

func (ed *editor) applyClock(v map[string]any) error {
	return ed.setClock(toString(v["text"]))
}

func (ed *editor) applyHeat() error {
	if !ed.tree.Has(0x138c815f) {
		return nil
	}
	block, err := ed.tree.Block(0x138c815f)
	if err != nil {
		return err
	}
	rootRaw, err := at(block, "$0x24d043f2", "$0x138c815f", "$0x45a134ec")
	if err != nil {
		return err
	}
	root, ok := rootRaw.(map[string]any)
	idle := ed.data.Map("upkeep", "_HEAT_IDLE")
	if !ok || len(idle) == 0 || len(root) != len(idle) {
		return newErr("layout_changed")
	}
	for key := range root {
		if _, has := idle[key]; !has {
			return newErr("layout_changed")
		}
	}
	for key, value := range idle {
		root[key] = cloneValue(value)
	}
	return nil
}

func (ed *editor) applyDeath() error {
	stats, err := ed.statistics()
	if err != nil {
		return err
	}
	for _, row := range stats {
		if !deathStatRe.MatchString(toString(row["stat"])) {
			continue
		}
		if _, ok := asNumber(row["value"]); !ok {
			continue
		}
		index, _ := asInt(row["index"])
		if err := ed.setStat(toString(row["table"]), int(index), int64(0)); err != nil {
			return err
		}
	}
	return nil
}

func (ed *editor) viewWorld() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	rows := []map[string]any{}
	if xyz, err := ed.coords(); err == nil {
		parts := make([]string, 0, 3)
		for _, v := range xyz {
			parts = append(parts, dartNumString(v))
		}
		xFields := make([]map[string]any, 0, 3)
		for i, key := range []string{"x", "y", "z"} {
			xFields = append(xFields, d.editField(key, strings.ToUpper(key), xyz[i], withType("number")))
		}
		rows = append(rows, d.row(d.translated("玩家坐标", "Player position"), strings.Join(parts, " / "), rowOptions{
			actions: []map[string]any{
				d.action("position", d.translated("保存坐标", "Save position"), nil, xFields, false),
				d.action("bookmark_add", d.translated("保存书签", "Add bookmark"), nil, []map[string]any{
					d.editField("name", d.translated("书签名称", "Bookmark name"), ""),
				}, false),
			},
		}))
	}
	if date, err := ed.clock(); err == nil {
		rows = append(rows, d.row(d.translated("游戏日期时间", "In-game date & time"), date.Format("2006-01-02 15:04:05"), rowOptions{
			actions: []map[string]any{
				d.action("clock", d.translated("保存时间", "Save time"), nil, []map[string]any{
					d.editField("text", "YYYY-MM-DD HH:MM", date.Format("2006-01-02 15:04")),
				}, false),
			},
		}))
	}
	for _, bm := range ed.session.Bookmarks {
		body := map[string]any{"name": bm.Name}
		rows = append(rows, d.row(bm.Name, dartListString(bm.XYZ), rowOptions{
			actions: []map[string]any{
				d.action("position_bookmark", d.translated("前往", "Go there"), body, nil, false),
				d.action("bookmark_delete", d.translated("删除书签", "Delete bookmark"), map[string]any{"name": bm.Name}, nil, false),
			},
		}))
	}
	tools := []map[string]any{
		d.action("heat", d.translated("清除警方通缉", "Clear police heat"), nil, nil, false),
		d.action("death", d.translated("清除死亡与逮捕统计", "Clear death and arrest"), nil, nil, false),
	}
	return rows, tools, nil
}

func (ed *editor) applyBookmarkAdd(v map[string]any) error {
	name := strings.TrimSpace(toString(v["name"]))
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return newErr("bad_value")
	}
	xyz, err := ed.coords()
	if err != nil {
		return err
	}
	ed.session.setBookmark(name, xyz)
	return nil
}

func (ed *editor) applyBookmarkDelete(v map[string]any) error {
	name := strings.TrimSpace(toString(v["name"]))
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return newErr("bad_value")
	}
	ed.session.deleteBookmark(name)
	return nil
}

func (ed *editor) applyPositionBookmark(v map[string]any) error {
	xyz, ok := ed.session.bookmark(toString(v["name"]))
	if !ok {
		return newErr("bad_request")
	}
	nums := make([]float64, 0, 3)
	for _, raw := range xyz {
		f, ok := asNumber(raw)
		if !ok {
			return newErr("bad_request")
		}
		nums = append(nums, f)
	}
	if len(nums) != 3 {
		return newErr("bad_request")
	}
	return ed.position(nums)
}

// ---------- condition ----------

func (ed *editor) charactersByName() (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	payload, err := ed.tree.Payload(characterBlock)
	if err != nil {
		return nil, err
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	rows, _ := root["$0xdad204f6"].([]any)
	for _, name := range []string{"Lucia", "Jason"} {
		var matches []map[string]any
		for _, raw := range rows {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			refRaw, ok := row["$0xacec22be"].(map[string]any)
			if !ok {
				continue
			}
			if id, err := refID(refRaw); err == nil && id == hashName(name) {
				matches = append(matches, row)
			}
		}
		if len(matches) == 1 {
			out[name] = matches[0]
		}
	}
	return out, nil
}

func (ed *editor) conditionFields() ([]conditionField, error) {
	d := ed.data
	var fields []conditionField
	stats, statErr := ed.statistics()
	if statErr != nil {
		stats = nil
	}
	add := func(f conditionField) {
		switch f.Value.(type) {
		case int64, int, float64:
			fields = append(fields, f)
		}
	}
	if ed.tree.Has(healthBlock) {
		payload, err := ed.tree.Payload(healthBlock)
		if err != nil {
			return nil, err
		}
		root, _ := payload.(map[string]any)
		who := "Unknown"
		if active, err := ed.active(); err == nil {
			who = active
		}
		add(conditionField{
			Character: who, Key: "health", Label: "Health on load",
			Value: root["$0x0834e1d0"], Min: int64(0), Max: int64(240),
		})
	}
	if ed.tree.Has(wardrobeBlock) {
		chars, err := ed.wardrobeCharacters()
		if err != nil {
			chars = nil
		}
		for _, raw := range chars {
			ch, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			char, err := refID(ch["$key"])
			if err != nil {
				continue
			}
			who, ok := d.Map("outfits", "CHARACTERS")[idKey(char)].(string)
			if !ok {
				continue
			}
			armor, _ := ch["$0x5e8a4ee1"].([]any)
			var owned []map[string]any
			for _, aRaw := range armor {
				row, ok := aRaw.(map[string]any)
				if !ok {
					continue
				}
				if capV, ok := asNumber(row["$0x9f8e2fa0"]); ok && capV > 0 {
					owned = append(owned, row)
				}
			}
			if len(owned) == 1 {
				row := owned[0]
				capValue := row["$0x9f8e2fa0"]
				armorValue := row["$0x45b925e3"]
				add(conditionField{
					Character: who, Key: "armor", Label: "Body armor",
					Value: armorValue, Min: int64(0), Max: capValue,
				})
				add(conditionField{
					Character: who, Key: "armor_capacity", Label: "Vest capacity",
					Value: capValue, Min: dartMax(int64(1), armorValue), Max: dartMax(capValue, int64(150)),
				})
			}
		}
	}
	if ed.tree.Has(characterBlock) {
		payload, err := ed.tree.Payload(characterBlock)
		if err != nil {
			return nil, err
		}
		root, ok := payload.(map[string]any)
		if !ok {
			return nil, newErr("layout_changed")
		}
		add(conditionField{
			Character: "Jason and Lucia", Key: "relationship", Label: "Relationship score",
			Value: root["$0xab1347a3"], Min: int64(0), Max: int64(100),
		})
		add(conditionField{
			Character: "Jason and Lucia", Key: "relationship_level", Label: "Relationship level",
			Value: root["$0x650b110b"], Min: int64(0), Max: int64(3),
		})
		chars, err := ed.charactersByName()
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"Lucia", "Jason"} {
			ch, ok := chars[name]
			if !ok {
				continue
			}
			add(conditionField{
				Character: name, Key: "criminal_profile", Label: "Criminal profile progress",
				Value: ch["$0x177caa16"], Min: int64(-100), Max: int64(4),
			})
			attrs, ok := ch["$0x749dbb9e"].(map[string]any)
			if !ok || attrs["$content"] != "int_array" {
				continue
			}
			values, ok := attrs["$data"].([]any)
			if !ok || len(values) != 37 {
				continue
			}
			for _, capRow := range d.Names.ConditionCapacities {
				if len(capRow) < 4 {
					continue
				}
				capKey := toString(capRow[0])
				indexRaw, _ := asInt(capRow[1])
				index := int(indexRaw)
				statItem := strings.ToLower(toString(capRow[2]))
				label := toString(capRow[3])
				var mirrors []statRow
				for _, statName := range []string{"points", "rank"} {
					var found []statRow
					for _, r := range stats {
						if toString(r["table"]) != "$0x085ee24c" {
							continue
						}
						if strings.ToLower(toString(r["stat"])) == statName &&
							strings.ToLower(toString(r["item"])) == statItem &&
							strings.ToLower(toString(r["scope"])) == "char"+strings.ToLower(name) {
							found = append(found, r)
						}
					}
					if len(found) == 1 {
						mirrors = append(mirrors, found[0])
					}
				}
				if len(mirrors) != 2 || index < 0 || index+30 >= len(values) {
					continue
				}
				valid := true
				checkVal := func(v any) int64 {
					n, ok := v.(int64)
					if !ok || n < 0 || n > 100 {
						valid = false
						return 0
					}
					return n
				}
				v1 := checkVal(values[index])
				v2 := checkVal(values[index+30])
				m0, _ := asInt(mirrors[0]["value"])
				m1, _ := asInt(mirrors[1]["value"])
				if !isStrictInt(mirrors[0]["value"]) || !isStrictInt(mirrors[1]["value"]) || m0 < 0 || m0 > 100 || m1 < 0 || m1 > 100 {
					valid = false
				}
				if !valid {
					continue
				}
				_ = v2
				add(conditionField{
					Character: name, Key: capKey, Label: label,
					Value: v1, Min: int64(0), Max: int64(100),
					Mirrors: mirrors, Attribute: index, HasAttribute: true,
				})
			}
		}
	}
	if ed.tree.Has(physiqueBlock) {
		block, err := ed.tree.Block(physiqueBlock)
		if err != nil {
			return nil, err
		}
		rootRaw, err := at(block, "$0x24d043f2", "$0x46f14889", "$0x45a134ec")
		if err != nil {
			return nil, err
		}
		root, ok := rootRaw.(map[string]any)
		if ok {
			for _, owner := range d.Names.ConditionOwners {
				if len(owner) < 2 {
					continue
				}
				name := toString(owner[0])
				ownerRef := toString(owner[1])
				record, ok := root[ownerRef].(map[string]any)
				if !ok {
					continue
				}
				for _, fit := range d.Names.ConditionFitness {
					if len(fit) < 6 {
						continue
					}
					key := toString(fit[0])
					kind := toString(fit[1])
					label := toString(fit[2])
					levelKey := toString(fit[3])
					pointsKey := toString(fit[4])
					maxLevel, _ := asInt(fit[5])
					counters := []string{"currentlevel"}
					if kind != "muscle" {
						counters = []string{"currentlevel", "numlevelups", "numleveldowns"}
					}
					var mirrors []statRow
					for _, counter := range counters {
						var found []statRow
						for _, r := range stats {
							if toString(r["table"]) != "$0x085ee24c" {
								continue
							}
							if strings.ToLower(toString(r["stat"])) == counter &&
								strings.ToLower(toString(r["item"])) == strings.ToLower(kind) &&
								strings.ToLower(toString(r["scope"])) == "char"+strings.ToLower(name) {
								found = append(found, r)
							}
						}
						if len(found) == 1 {
							mirrors = append(mirrors, found[0])
						}
					}
					levelRaw, hasLevel := record[levelKey]
					pointsRaw, hasPoints := record[pointsKey]
					level, levelOK := levelRaw.(int64)
					points, pointsOK := pointsRaw.(int64)
					if !hasLevel || !hasPoints || !levelOK || !pointsOK || level < 0 || level > maxLevel || points < 0 || len(mirrors) != len(counters) {
						continue
					}
					add(conditionField{
						Character: name, Key: key, Label: label,
						Value: level + 1, Min: int64(1), Max: maxLevel + 1,
						Mirrors: mirrors, Owner: ownerRef, Fitness: fit,
					})
				}
			}
		}
	}
	return fields, nil
}

func (ed *editor) viewCondition() ([]map[string]any, []map[string]any, error) {
	d := ed.data
	fields, err := ed.conditionFields()
	if err != nil {
		return nil, nil, err
	}
	rows := make([]map[string]any, 0, len(fields))
	for _, f := range fields {
		fieldsUI := []map[string]any{
			d.editField("value", f.Label, f.Value, withRange(f.Min, f.Max)),
		}
		action := d.action("condition", d.translated("保存", "Save"), map[string]any{
			"name": f.Character,
			"key":  f.Key,
		}, fieldsUI, false)
		metadata := map[string]any{
			"conditionMetric": map[string]any{
				"key":       f.Key,
				"character": f.Character,
				"value":     f.Value,
				"min":       f.Min,
				"max":       f.Max,
			},
		}
		rows = append(rows, d.row(f.Label, f.Character+" · "+dartNumString(f.Value), rowOptions{
			actions:     []map[string]any{action},
			category:    f.Character,
			hasCategory: true,
			id:          "condition:" + f.Character + ":" + f.Key,
			hasID:       true,
			metadata:    metadata,
		}))
	}
	tools := []map[string]any{
		d.action("condition_max", d.translated("补满生命与已有护甲", "Refill health and owned armor"), nil, nil, false),
		d.action("death", d.translated("清除死亡与逮捕统计", "Clear death and arrest"), nil, nil, false),
	}
	return rows, tools, nil
}

func (ed *editor) setCondition(who, key string, value float64, integral bool, extended bool) error {
	fields, err := ed.conditionFields()
	if err != nil {
		return err
	}
	var matches []conditionField
	for _, f := range fields {
		if f.Character == who && f.Key == key {
			matches = append(matches, f)
		}
	}
	if len(matches) != 1 {
		return newErr("layout_changed")
	}
	f := matches[0]
	top := f.Max
	if extended && (key == "health" || key == "armor" || key == "armor_capacity") {
		top = int64(1000)
	}
	minV, _ := asNumber(f.Min)
	topV, _ := asNumber(top)
	if math.IsInf(value, 0) || math.IsNaN(value) || value < minV || value > topV {
		return newErr("bad_value")
	}
	fieldIsInt := isStrictInt(f.Value)
	if fieldIsInt && !integral {
		return newErr("bad_value")
	}
	var next any
	if fieldIsInt {
		next = int64(value)
	} else {
		next = value
	}
	switch {
	case key == "health":
		payload, err := ed.tree.Payload(healthBlock)
		if err != nil {
			return err
		}
		root, ok := payload.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		root["$0x0834e1d0"] = next
	case key == "relationship" || key == "relationship_level":
		payload, err := ed.tree.Payload(characterBlock)
		if err != nil {
			return err
		}
		root, ok := payload.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		fieldKey := "$0xab1347a3"
		if key == "relationship_level" {
			fieldKey = "$0x650b110b"
		}
		root[fieldKey] = next
	case key == "criminal_profile":
		chars, err := ed.charactersByName()
		if err != nil {
			return err
		}
		ch, ok := chars[who]
		if !ok {
			return newErr("layout_changed")
		}
		ch["$0x177caa16"] = next
	case key == "armor" || key == "armor_capacity":
		char := hashName("player_" + strings.ToLower(who))
		ch, err := ed.wardrobeCharacter(char)
		if err != nil {
			return err
		}
		list, ok := ch["$0x5e8a4ee1"].([]any)
		if !ok {
			return newErr("layout_changed")
		}
		var owned []map[string]any
		for _, raw := range list {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if capV, ok := asNumber(row["$0x9f8e2fa0"]); ok && capV > 0 {
				owned = append(owned, row)
			}
		}
		if len(owned) != 1 {
			return newErr("layout_changed")
		}
		row := owned[0]
		if key == "armor_capacity" {
			if armor, ok := asNumber(row["$0x45b925e3"]); ok && value < armor {
				return newErr("bad_value")
			}
			row["$0x9f8e2fa0"] = next
		} else {
			row["$0x45b925e3"] = next
		}
	case f.HasAttribute:
		chars, err := ed.charactersByName()
		if err != nil {
			return err
		}
		ch, ok := chars[who]
		if !ok {
			return newErr("layout_changed")
		}
		attrs, ok := ch["$0x749dbb9e"].(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		values, ok := attrs["$data"].([]any)
		if !ok || f.Attribute < 0 || f.Attribute+30 >= len(values) {
			return newErr("layout_changed")
		}
		values[f.Attribute] = next
		values[f.Attribute+30] = next
		for _, mirror := range f.Mirrors {
			idx, _ := asInt(mirror["index"])
			if err := ed.setStat(toString(mirror["table"]), int(idx), next); err != nil {
				return err
			}
		}
	case len(f.Fitness) > 0:
		spec := f.Fitness
		level := int64(value) - 1
		block, err := ed.tree.Block(physiqueBlock)
		if err != nil {
			return err
		}
		path := []any{"$0x24d043f2", "$0x46f14889", "$0x45a134ec", f.Owner}
		recordRaw, err := at(block, path...)
		if err != nil {
			return err
		}
		record, ok := recordRaw.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		levelKey := toString(spec[3])
		pointsKey := toString(spec[4])
		maxLevel, _ := asInt(spec[5])
		if cur, ok := asInt(record[levelKey]); !ok || cur != level {
			record[levelKey] = level
			record[pointsKey] = int64(0)
			if key == "strength_level" {
				if mass, ok := record["$0x98a91935"].(int64); ok {
					if mass < level*4 || mass >= level*4+4 || level == maxLevel {
						record["$0x98a91935"] = level * 4
					}
				}
			}
		}
		if len(f.Mirrors) > 0 {
			idx0, _ := asInt(f.Mirrors[0]["index"])
			if err := ed.setStat(toString(f.Mirrors[0]["table"]), int(idx0), level); err != nil {
				return err
			}
			if len(f.Mirrors) == 3 {
				idx1, _ := asInt(f.Mirrors[1]["index"])
				extra, _ := asInt(f.Mirrors[2]["value"])
				if err := ed.setStat(toString(f.Mirrors[1]["table"]), int(idx1), level+extra); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (ed *editor) applyCondition(v map[string]any) error {
	value, integral, err := numericInput(v, "value")
	if err != nil {
		return err
	}
	return ed.setCondition(toString(v["name"]), toString(v["key"]), value, integral, false)
}

func (ed *editor) applyConditionHealth(v map[string]any) error {
	value, _, err := numericInput(v, "value")
	if err != nil {
		return err
	}
	if value < 0 {
		value = 0
	}
	if value > 240 {
		value = 240
	}
	payload, err := ed.tree.Payload(healthBlock)
	if err != nil {
		return err
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return newErr("layout_changed")
	}
	root["$0x0834e1d0"] = value
	return nil
}

func (ed *editor) applyConditionMax(v map[string]any, extended bool) error {
	who := "Both"
	if raw, has := v["name"]; has && raw != nil {
		who = toString(raw)
	}
	fields, err := ed.conditionFields()
	if err != nil {
		return err
	}
	var selected []conditionField
	for _, f := range fields {
		if who == "Both" {
			if f.Character != "Lucia" && f.Character != "Jason" {
				continue
			}
		} else if f.Character != who {
			continue
		}
		if f.Key == "criminal_profile" {
			continue
		}
		selected = append(selected, f)
	}
	sort.SliceStable(selected, func(i, j int) bool {
		if selected[i].Key == "armor_capacity" {
			return true
		}
		if selected[j].Key == "armor_capacity" {
			return false
		}
		return false
	})
	for _, f := range selected {
		maxVal := f.Max
		if extended && (f.Key == "health" || f.Key == "armor" || f.Key == "armor_capacity") {
			maxVal = int64(1000)
		}
		value, integral, err := numericValueOf(maxVal)
		if err != nil {
			continue
		}
		if err := ed.setCondition(f.Character, f.Key, value, integral, extended); err != nil {
			return err
		}
	}
	return nil
}

func numericValueOf(v any) (float64, bool, error) {
	switch x := v.(type) {
	case int64:
		return float64(x), true, nil
	case int:
		return float64(x), true, nil
	case float64:
		return x, x == math.Trunc(x), nil
	}
	f, ok := asNumber(v)
	if !ok {
		return 0, false, newErr("bad_value")
	}
	return f, f == math.Trunc(f), nil
}
