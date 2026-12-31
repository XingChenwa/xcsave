package xcengine

import (
	"fmt"
	"sort"
	"strings"
)

// Garage views ported from legacy-src/lib/src/game_garage_view.dart and the
// vehicle fallback rows in game_editor.dart.

func (ed *editor) garageHasData() bool { return len(ed.garageData()) > 0 }

func (ed *editor) garageAction(id, zh, en string, body map[string]any, fields []map[string]any, experimental, readOnly bool) map[string]any {
	if body == nil {
		body = map[string]any{}
	}
	bodyCopy := map[string]any{}
	for k, v := range body {
		bodyCopy[k] = v
	}
	if experimental {
		bodyCopy["experimental"] = true
	}
	out := ed.data.action(id, ed.data.translated(zh, en), bodyCopy, fields, experimental)
	if len(fields) > 0 {
		out["submitDefaults"] = true
	}
	if readOnly {
		out["readOnly"] = true
	}
	return out
}

func (ed *editor) garagePropertyLabel(id int64) string {
	spec := garageObj(ed.garageProperties()[fmt.Sprintf("%d", id)])
	if label := toString(spec["label"]); label != "" {
		return label
	}
	return ed.data.itemDisplayEnglish(toUint32(id))
}

func (ed *editor) garageModelLabel(model map[string]any) string {
	if label := toString(model["label"]); label != "" {
		return label
	}
	if item, ok := garageInt(model["item"]); ok {
		return ed.data.itemDisplayEnglish(toUint32(item))
	}
	return ""
}

func (ed *editor) garageOwnerLabel(car InvRecord) (string, error) {
	value, err := ed.garageValue(car, garageGVOwner)
	if err != nil {
		return "", err
	}
	switch value {
	case hashName("player_jason"):
		return "Jason", nil
	case hashName("player_lucia"):
		return "Lucia", nil
	}
	return "共享 / Shared", nil
}

func (ed *editor) garageOwnerChoices() []any {
	return []any{
		map[string]any{"value": int64(0), "label": ed.data.translated("共享", "Shared")},
		map[string]any{"value": int64(hashName("player_jason")), "label": "Jason"},
		map[string]any{"value": int64(hashName("player_lucia")), "label": "Lucia"},
	}
}

func (ed *editor) garageModelChoices() []any {
	choices := make([]any, 0, len(ed.garageModels()))
	for _, entry := range ed.garageOrderedEntries("models") {
		model := entry.value
		id, _ := garageInt(model["id"])
		if toUint32(id) == 0x5e2e6cb6 {
			continue
		}
		choices = append(choices, map[string]any{
			"value": id,
			"label": fmt.Sprintf("%s · %s", toString(model["label"]), toString(model["category"])),
			"image": ed.combatVisualItem("vehicle", id, false)["image"],
		})
	}
	return choices
}

func (ed *editor) garageSpotChoices(cars []InvRecord, spots []garageSpot, car *InvRecord) ([]any, error) {
	choices := []any{map[string]any{"value": "", "label": ed.data.translated("自动选择空车位", "First free garage space")}}
	for _, spot := range spots {
		occupant, occupied, err := ed.garageOccupant(spot, cars, spots)
		if err != nil {
			return nil, err
		}
		if occupied && (car == nil || occupant.UID != car.UID || occupant.Group != car.Group) {
			continue
		}
		label := fmt.Sprintf("%s · ", ed.garagePropertyLabel(int64(spot.Property)))
		if spot.Ambient {
			label += "停车场 / Parking · "
		}
		label += fmt.Sprintf("%d", spot.Index+1)
		choices = append(choices, map[string]any{"value": spot.id(), "label": label})
	}
	return choices, nil
}

func (ed *editor) garageAddFields(cars []InvRecord, spots []garageSpot, withModel, withRecord bool) ([]map[string]any, error) {
	replaceChoices := []any{map[string]any{"value": "", "label": ed.data.translated("添加为独立车辆", "Add as a new vehicle")}}
	for _, car := range cars {
		_, ok, err := ed.garageSpotOf(car, spots)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		model, err := ed.garageModelOf(car)
		if err != nil {
			return nil, err
		}
		label := ed.garageModelLabel(model)
		if label == "" {
			label = ed.data.itemDisplayEnglish(car.Item)
		}
		record, err := ed.garageRecordOf(car)
		if err != nil {
			return nil, err
		}
		plate := fmt.Sprintf("#%d", car.UID)
		if record != nil {
			if p, ok := record.plate(); ok {
				// Dart uses plate.trim() (whitespace only; NUL bytes are
				// preserved) for the replace-target label.
				plate = strings.TrimSpace(p)
			}
		}
		replaceChoices = append(replaceChoices, map[string]any{
			"value": fmt.Sprintf("%d:%d", car.Group, car.UID),
			"label": fmt.Sprintf("替换 / Replace · %s · %s", label, plate),
		})
	}
	spotChoices, err := ed.garageSpotChoices(cars, spots, nil)
	if err != nil {
		return nil, err
	}
	fields := []map[string]any{
		ed.data.editField("replaceTarget", ed.data.translated("添加或替换", "Add or replace"), "", ed.data.withChoices(replaceChoices)),
	}
	if withModel {
		var defaultModel int64
		for _, entry := range ed.garageOrderedEntries("models") {
			if entry.value["road"] == true {
				defaultModel, _ = garageInt(entry.value["id"])
				break
			}
		}
		fields = append(fields, ed.data.editField("model", ed.data.translated("车型", "Model"), defaultModel, ed.data.withChoices(ed.garageModelChoices())))
	}
	fields = append(fields,
		ed.data.editField("spot", ed.data.translated("目标车位", "Garage space"), "", ed.data.withChoices(spotChoices)),
		ed.data.editField("owner", ed.data.translated("使用角色", "Owner"), int64(0), ed.data.withChoices(ed.garageOwnerChoices())),
		ed.data.editField("plate", ed.data.translated("自定义车牌（可留空）", "Custom plate (optional)"), ""),
	)
	if withRecord {
		fields = append(fields, ed.data.editField("record", ed.data.translated("车辆配置", "Vehicle build"), "auto", ed.data.withChoices([]any{
			map[string]any{"value": "auto", "label": ed.data.translated("完整配置（推荐）", "Complete configuration (recommended)")},
			map[string]any{"value": "none", "label": ed.data.translated("不写入配置（实验，车辆可能不完整）", "Without a record (experimental)")},
		})))
	}
	return fields, nil
}

func trimPlate(plate string) string {
	out := make([]rune, 0, len(plate))
	for _, r := range plate {
		if r != 0 {
			out = append(out, r)
		}
	}
	return trimSpaceString(string(out))
}

func trimSpaceString(text string) string {
	start, end := 0, len(text)
	for start < end && (text[start] == ' ' || text[start] == '\t' || text[start] == '\n' || text[start] == '\r') {
		start++
	}
	for end > start && (text[end-1] == ' ' || text[end-1] == '\t' || text[end-1] == '\n' || text[end-1] == '\r') {
		end--
	}
	return text[start:end]
}

func (ed *editor) garageUpgradeFields() []map[string]any {
	return []map[string]any{
		ed.data.editField("turbo", ed.data.translated("涡轮", "Turbo"), true),
		ed.data.editField("transmission", ed.data.translated("变速箱", "Transmission"), true),
		ed.data.editField("nitrous", ed.data.translated("氮气", "Nitrous"), true),
		ed.data.editField("overwrite", ed.data.translated("替换已安装的性能配件", "Replace existing performance parts"), false),
	}
}

func (ed *editor) garagePartLabel(part uint32) string {
	if label := toString(ed.garagePartLabels()[fmt.Sprintf("%d", part)]); label != "" {
		return label
	}
	return fmt.Sprintf("%08x", part)
}

func (ed *editor) garageFit(modelID, part uint32) string {
	mounts, ok := ed.garageMounts()[fmt.Sprintf("%d", part)].([]any)
	skeleton, ok2 := ed.garageSkeletons()[fmt.Sprintf("%d", modelID)].([]any)
	if !ok || !ok2 {
		return "unknown"
	}
	contains := map[any]bool{}
	for _, item := range skeleton {
		contains[item] = true
	}
	for _, mount := range mounts {
		if !contains[mount] {
			return "mayNotShow"
		}
	}
	return "fits"
}

func (ed *editor) garageTools(section string, cars []InvRecord, spots []garageSpot) ([]map[string]any, error) {
	tools := []map[string]any{}
	if section == "vehicles" || section == "scooter" {
		tools = append(tools,
			ed.data.jump("vehicleadd", ed.data.translated("添加车辆", "Add vehicles"), nil),
			ed.data.jump("garages", ed.data.translated("车库与房产", "Garages & properties"), nil),
			ed.garageAction("garage_fill", "填满空车位", "Fill free spaces", nil, []map[string]any{
				ed.data.editField("duplicates", ed.data.translated("允许重复车型", "Allow duplicate models"), false),
			}, true, false),
			ed.garageAction("garage_upgrade_all", "批量补装性能升级", "Upgrade parked vehicles", nil, ed.garageUpgradeFields(), true, false),
			ed.garageAction("garage_untag_all", "清除全部红色标记", "Clear red tags", nil, nil, true, false),
			ed.garageAction("garage_untrack_all", "移除车库车辆追踪器", "Remove garage trackers", nil, nil, true, false),
		)
	}
	if section == "garagecustom" || section == "garageparts" {
		tools = append(tools, ed.data.jump("vehicles", ed.data.translated("返回我的车辆", "Back to your vehicles"), nil))
	}
	if section == "vehicleshare" {
		importTool := ed.garageAction("garage_import_file", "导入车辆文件", "Import vehicle file", nil, nil, false, true)
		exportTool := ed.garageAction("garage_export_file", "导出全部可导出车辆", "Export parked vehicles", map[string]any{"all": true}, nil, false, true)
		tools = append(tools, importTool, exportTool)
	}
	return tools, nil
}

func (ed *editor) viewGarage(section string, query map[string]string) ([]map[string]any, []map[string]any, error) {
	if !ed.garageHasData() {
		return []map[string]any{ed.data.row(
			ed.data.translated("车辆目录未加载", "Vehicle catalogue unavailable"),
			ed.data.translated("请重新打开应用后重试。", "Restart the app and try again."),
			rowOptions{},
		)}, []map[string]any{}, nil
	}
	cars, err := ed.garageCars()
	if err != nil {
		return nil, nil, err
	}
	spots, err := ed.garageSpots()
	if err != nil {
		return nil, nil, err
	}
	page := section
	tools, err := ed.garageTools(page, cars, spots)
	if err != nil {
		return nil, nil, err
	}
	var rows []map[string]any
	switch page {
	case "vehicleadd":
		rows, err = ed.garageCatalogueRows(cars, spots)
	case "police", "specialvehicles":
		rows, err = ed.garageConfigurationRows(page == "police", cars, spots)
	case "vehicleshare":
		rows, err = ed.garageShareRows(cars, spots)
	case "garagecustom", "garageparts":
		rows, err = ed.garageWorkshopRows(query, cars, spots)
	case "vehicle":
		// With garage data present, `vehicle` uses the garage rows filtered by
		// group/uid (game_editor.dart 1073-1079).
		rows, err = ed.garageRows(query, cars, spots, "vehicles")
	default:
		rows, err = ed.garageRows(query, cars, spots, page)
	}
	if err != nil {
		return nil, nil, err
	}
	return rows, tools, nil
}

func (ed *editor) garageRows(query map[string]string, cars []InvRecord, spots []garageSpot, page string) ([]map[string]any, error) {
	rows := []map[string]any{}
	uidFilter, hasUID := query["uid"]
	groupFilter, hasGroup := query["group"]
	var propertyFilter int64
	hasPropertyFilter := false
	if raw := query["property"]; raw != "" {
		if parsed, err := garageParseInt(raw); err == nil {
			propertyFilter = parsed
			hasPropertyFilter = true
		}
	}
	if !hasUID {
		freeIndoor := 0
		for _, spot := range spots {
			if spot.Ambient {
				continue
			}
			_, occupied, err := ed.garageOccupant(spot, cars, spots)
			if err != nil {
				return nil, err
			}
			if !occupied {
				freeIndoor++
			}
		}
		rows = append(rows, ed.data.row(
			ed.data.translated("我的车库", "Your garages"),
			ed.data.translated(
				fmt.Sprintf("%d / 40 辆 · %d 个室内空车位", len(cars), freeIndoor),
				fmt.Sprintf("%d / 40 vehicles · %d free indoor spaces", len(cars), freeIndoor),
			),
			rowOptions{actions: []map[string]any{
				ed.data.jump("vehicleadd", ed.data.translated("浏览车型", "Browse vehicles"), nil),
				ed.data.jump("police", ed.data.translated("警用与应急", "Police & emergency"), nil),
			}},
		))
	}
	for _, car := range cars {
		if hasUID && fmt.Sprintf("%d", car.UID) != uidFilter {
			continue
		}
		if hasGroup && fmt.Sprintf("%d", car.Group) != groupFilter {
			continue
		}
		model, err := ed.garageModelOf(car)
		if err != nil {
			return nil, err
		}
		record, err := ed.garageRecordOf(car)
		if err != nil {
			return nil, err
		}
		spot, hasSpot, err := ed.garageSpotOf(car, spots)
		if err != nil {
			return nil, err
		}
		if hasPropertyFilter && (!hasSpot || int64(spot.Property) != propertyFilter) {
			continue
		}
		impound, err := ed.garageValue(car, garageGVImpound)
		if err != nil {
			return nil, err
		}
		where := "个人存放 / Storage"
		if hasSpot {
			kind := "车位 / Space"
			if spot.Ambient {
				kind = "Parking"
			}
			where = fmt.Sprintf("%s · %s %d", ed.garagePropertyLabel(int64(spot.Property)), kind, spot.Index+1)
		} else if impound != 0 {
			where = "扣押车场 / Impound"
		}
		ownerLabel, err := ed.garageOwnerLabel(car)
		if err != nil {
			return nil, err
		}
		plateText := "无配置 / No record"
		var plate any
		if record != nil {
			if p, ok := record.plate(); ok {
				plateText = p
				plate = p
			} else {
				plateText = ""
			}
		}
		detail := hasUID
		title := ed.garageModelLabel(model)
		if title == "" {
			title = ed.data.itemDisplayEnglish(car.Item)
		}
		modelID, _ := garageInt(model["id"])
		actions := []map[string]any{}
		if detail {
			actions, err = ed.garageCarActions(car, model, record, spot, hasSpot, cars, spots)
			if err != nil {
				return nil, err
			}
		} else {
			actions = []map[string]any{
				ed.data.jump("vehicle", ed.data.translated("编辑这辆车", "Edit vehicle"), map[string]any{"group": car.Group, "uid": car.UID}),
				ed.data.jump("garagecustom", ed.data.translated("改装与配件", "Customize"), map[string]any{"group": car.Group, "uid": car.UID}),
			}
		}
		visual := ed.combatVisualItem("vehicle", modelID, detail)
		visual["owner"] = ownerLabel
		visual["location"] = where
		visual["plate"] = plate
		category := "存放 / Storage"
		if hasSpot {
			category = ed.garagePropertyLabel(int64(spot.Property))
		}
		rows = append(rows, ed.data.row(
			title,
			fmt.Sprintf("%s · %s · %s", plateText, where, ownerLabel),
			rowOptions{
				actions:     actions,
				category:    category,
				hasCategory: true,
				id:          fmt.Sprintf("garage:%d:%d", car.Group, car.UID),
				hasID:       true,
				metadata: map[string]any{
					"garageVehicle": true,
					"visual":        visual,
					"model":         modelID,
					"plate":         plate,
					"owner":         ownerLabel,
				},
			},
		))
		if detail {
			partsText := "缺少配置，可重建车辆"
			if record != nil {
				partsText = fmt.Sprintf("%d 个配置部件 · CRC 已校验", len(record.parts()))
				active, err := ed.garageActive(car)
				if err != nil {
					return nil, err
				}
				if active {
					partsText += " · 正在游戏中使用"
				}
			}
			bits, err := ed.garageValue(car, garageGVBits)
			if err != nil {
				return nil, err
			}
			if record != nil && bits&0x10 != 0 {
				partsText += " · 带有红色标记"
			}
			rows = append(rows, ed.data.row(
				ed.data.translated("车辆配置状态", "Configuration"),
				ed.data.translated(partsText, partsText),
				rowOptions{},
			))
			if record != nil {
				trackers := 0
				for _, part := range record.parts() {
					if garageTrackerParts[part] {
						trackers++
					}
				}
				subtitle := ed.data.translated("未安装追踪器", "No tracker installed")
				trackerActions := []map[string]any{}
				if trackers > 0 {
					subtitle = ed.data.translated(
						fmt.Sprintf("已安装 %d 个追踪器部件", trackers),
						fmt.Sprintf("%d tracker part(s)", trackers),
					)
					trackerActions = append(trackerActions, ed.garageAction(
						"garage_untrack", "移除追踪器", "Remove tracker",
						map[string]any{"group": car.Group, "uid": car.UID}, nil, true, false,
					))
				}
				rows = append(rows, ed.data.row(ed.data.translated("追踪器", "Tracker"), subtitle, rowOptions{actions: trackerActions}))
			}
		}
	}
	return rows, nil
}

func garageParseInt(text string) (int64, error) {
	var value int64
	_, err := fmt.Sscanf(text, "%d", &value)
	return value, err
}

func (ed *editor) garageCarActions(car InvRecord, model map[string]any, record *garageRecord, spot garageSpot, hasSpot bool, cars []InvRecord, spots []garageSpot) ([]map[string]any, error) {
	body := map[string]any{"group": car.Group, "uid": car.UID}
	actions := []map[string]any{}
	names := []any{map[string]any{"value": int64(0), "label": ed.data.translated("不设置", "None")}}
	for _, n := range ed.garageNameRows() {
		names = append(names, map[string]any{"value": n["hash"], "label": n["label"]})
	}
	modelID, _ := garageInt(model["id"])
	if record != nil {
		if plate, ok := record.plate(); ok {
			actions = append(actions, ed.garageAction("garage_plate", "修改车牌", "Edit plate", body, []map[string]any{
				ed.data.editField("text", ed.data.translated("车牌（如 XCS AVE）", "Plate (e.g. XCS AVE)"), trimPlate(plate)),
			}, false, false))
		}
	}
	owner, err := ed.garageValue(car, garageGVOwner)
	if err != nil {
		return nil, err
	}
	actions = append(actions,
		ed.garageAction("garage_owner", "设置使用角色", "Change owner", body, []map[string]any{
			ed.data.editField("owner", ed.data.translated("使用角色", "Owner"), int64(owner), ed.data.withChoices(ed.garageOwnerChoices())),
		}, false, false),
		ed.garageAction("garage_name", "设置车辆名称", "Rename in phone app", body, []map[string]any{
			ed.data.editField("first", ed.data.translated("名称前半", "First name"), int64(mustGarageValue(ed, car, garageNameOpt1Key)), ed.data.withChoices(names)),
			ed.data.editField("last", ed.data.translated("名称后半", "Last name"), int64(mustGarageValue(ed, car, garageNameOpt2Key)), ed.data.withChoices(names)),
		}, false, false),
	)
	spotChoices, err := ed.garageSpotChoices(cars, spots, &car)
	if err != nil {
		return nil, err
	}
	currentSpot := ""
	if hasSpot {
		currentSpot = spot.id()
	}
	actions = append(actions,
		ed.garageAction("garage_move", "移动车位 / 解除扣押", "Move / recover vehicle", body, []map[string]any{
			ed.data.editField("spot", ed.data.translated("目标空车位", "Destination space"), currentSpot, ed.data.withChoices(spotChoices)),
		}, true, false),
		ed.data.jump("garagecustom", ed.data.translated("改装配件、警灯与性能", "Parts, lights & performance"), body),
		ed.data.jump("garageparts", ed.data.translated("安装其他车型配件", "Parts from another model"), body),
		ed.garageAction("garage_upgrade", "补装性能升级", "Install performance upgrades", body, ed.garageUpgradeFields(), true, false),
	)
	if hasSpot {
		actions = append(actions, ed.garageAction("garage_replace", "原位替换车辆", "Replace in this space", body, []map[string]any{
			ed.data.editField("model", ed.data.translated("新车型", "New model"), modelID, ed.data.withChoices(ed.garageModelChoices())),
			ed.data.editField("plate", ed.data.translated("新车牌（留空保留原车牌）", "Plate (blank keeps current)"), ""),
		}, true, false))
		if _, ok := ed.garageBuilds()[fmt.Sprintf("%d:stock", modelID)]; ok {
			actions = append(actions, ed.garageAction("garage_rebuild", "重建完整原厂配置", "Rebuild stock configuration", body, nil, true, false))
		}
	}
	if record != nil && hasSpot {
		actions = append(actions,
			ed.garageAction("garage_import_file", "从车辆文件原位替换", "Replace from vehicle file", map[string]any{"group": car.Group, "uid": car.UID, "replace": true}, nil, false, true),
			ed.garageAction("garage_export_file", "导出车辆文件", "Export vehicle file", body, nil, false, true),
			ed.garageAction("garage_import", "导入车辆文件并原位替换", "Replace from vehicle file", map[string]any{"group": car.Group, "uid": car.UID, "replace": true}, []map[string]any{
				ed.data.editField("text", ed.data.translated("车辆 JSON 文件内容", "Vehicle JSON file contents"), "", withType("multiline")),
			}, true, false),
		)
	}
	bits, err := ed.garageValue(car, garageGVBits)
	if err != nil {
		return nil, err
	}
	if bits&0x10 != 0 {
		actions = append(actions, ed.garageAction("garage_untag", "清除红色标记", "Clear red tag", body, nil, true, false))
	}
	actions = append(actions, ed.garageAction("garage_remove", "删除这辆车及车内物品", "Delete vehicle and its cargo", body, nil, true, false))
	return actions, nil
}

func mustGarageValue(ed *editor, car InvRecord, key string) uint32 {
	value, err := ed.garageValue(car, key)
	if err != nil {
		return 0
	}
	return value
}

func (ed *editor) garageCatalogueRows(cars []InvRecord, spots []garageSpot) ([]map[string]any, error) {
	rows := []map[string]any{}
	for _, entry := range ed.garageOrderedEntries("models") {
		model := entry.value
		modelID, _ := garageInt(model["id"])
		buildLabel := "暂无完整配置，需在游戏中验证"
		buildLabelEN := "No complete build"
		if _, ok := ed.garageBuilds()[fmt.Sprintf("%d:stock", modelID)]; ok {
			buildLabel = "有完整车辆配置"
			buildLabelEN = "Complete build available"
		}
		subtitleZh := fmt.Sprintf("%s · %s%s", toString(model["category"]), buildLabel, garageTrunkSuffix(model))
		subtitleEN := fmt.Sprintf("%s · %s", toString(model["category"]), buildLabelEN)
		actions := []map[string]any{}
		if toUint32(modelID) != 0x5e2e6cb6 {
			fields, err := ed.garageAddFields(cars, spots, false, true)
			if err != nil {
				return nil, err
			}
			actions = append(actions, ed.garageAction("garage_add", "添加到空车位", "Add to garage", map[string]any{"model": modelID}, fields, true, false))
		}
		if garageSpecialModelCategory(toString(model["category"])) {
			if _, ok := ed.garageBuilds()[fmt.Sprintf("%d:stock", modelID)]; ok {
				fields, err := ed.garageAddFields(cars, spots, false, false)
				if err != nil {
					return nil, err
				}
				roadChoices := []any{}
				for _, m := range ed.garageOrderedMaps("models") {
					if m["road"] != true {
						continue
					}
					id, _ := garageInt(m["id"])
					roadChoices = append(roadChoices, map[string]any{"value": id, "label": m["label"]})
				}
				fields = append(fields, ed.data.editField("slotModel", ed.data.translated("手机中显示的车型", "Model listed in phone app"), int64(0xc1e908d2), ed.data.withChoices(roadChoices)))
				actions = append(actions, ed.garageAction("garage_add", "使用道路车辆槽位呼叫", "Call through a road-car slot", map[string]any{"model": modelID}, fields, true, false))
			}
		}
		actions = append(actions, ed.data.jump("specialvehicles", ed.data.translated("查找特殊配置", "Find configurations"), map[string]any{"q": toString(model["label"])}))
		rows = append(rows, ed.data.row(
			model["label"],
			ed.data.translated(subtitleZh, subtitleEN),
			rowOptions{
				actions:     actions,
				category:    toString(model["category"]),
				hasCategory: true,
				id:          fmt.Sprintf("model:%d", modelID),
				hasID:       true,
				metadata:    map[string]any{"visual": ed.combatVisualItem("vehicle", modelID, false)},
			},
		))
	}
	return rows, nil
}

func garageTrunkSuffix(model map[string]any) string {
	if trunk, ok := garageInt(model["trunk"]); ok {
		return fmt.Sprintf(" · %d 格后备箱", trunk)
	}
	return ""
}

func garageSpecialModelCategory(category string) bool {
	switch category {
	case "Aircraft", "Military", "Trucks", "Industrial", "Transport Vehicles", "Other land vehicles":
		return true
	}
	return false
}

func (ed *editor) garageConfigurationRows(police bool, cars []InvRecord, spots []garageSpot) ([]map[string]any, error) {
	rows := []map[string]any{}
	fieldsNoRecord, err := ed.garageAddFields(cars, spots, false, false)
	if err != nil {
		return nil, err
	}
	if !police {
		for _, entry := range ed.garageOrderedEntries("editions") {
			model := garageObj(ed.garageModels()[entry.key])
			edition := entry.value
			modelID, _ := garageInt(model["id"])
			rows = append(rows, ed.data.row(
				fmt.Sprintf("%s · %s", toString(model["label"]), toString(edition["edition"])),
				ed.data.translated("建立专属车库与完整车辆配置。", "Create the edition garage and complete vehicle configuration."),
				rowOptions{
					actions: []map[string]any{
						ed.garageAction("garage_edition", "添加版本专属车辆", "Add edition vehicle", map[string]any{"model": modelID}, []map[string]any{
							ed.data.editField("owner", ed.data.translated("使用角色", "Owner"), int64(0), ed.data.withChoices(ed.garageOwnerChoices())),
							ed.data.editField("plate", ed.data.translated("车牌（可留空）", "Plate (optional)"), ""),
						}, true, false),
					},
					category:    "edition",
					hasCategory: true,
				},
			))
		}
	}
	for _, entry := range ed.garageOrderedEntries("builds") {
		build := entry.value
		model := garageObj(ed.garageModels()[fmt.Sprintf("%d", toUint32(mustInt64(build["model"])))])
		if len(model) == 0 {
			continue
		}
		category := toString(build["category"])
		if police {
			if category != "police" {
				continue
			}
		} else if category == "stock" || category == "police" {
			continue
		}
		modelID, _ := garageInt(model["id"])
		parts := build["parts"].([]any)
		rows = append(rows, ed.data.row(
			build["label"],
			fmt.Sprintf("%s · %s · %d parts", toString(model["label"]), category, len(parts)),
			rowOptions{
				actions: []map[string]any{
					ed.garageAction("garage_add", "添加此配置", "Add configuration", map[string]any{"model": modelID, "build": entry.key}, fieldsNoRecord, true, false),
				},
				category:    category,
				hasCategory: true,
				id:          entry.key,
				hasID:       true,
				metadata:    map[string]any{"visual": ed.combatVisualItem("vehicle", modelID, false)},
			},
		))
	}
	if police {
		for _, key := range ed.garageTableOrder("policeSpecs") {
			model := garageObj(ed.garageModels()[key])
			if len(model) == 0 {
				continue
			}
			modelID, _ := garageInt(model["id"])
			if _, ok := ed.garageBuilds()[fmt.Sprintf("%d:stock", modelID)]; !ok {
				continue
			}
			rows = append(rows, ed.data.row(
				fmt.Sprintf("%s · Police spec", toString(model["label"])),
				ed.data.translated("以警用规格建立车辆，可在改装页切回普通规格。", "Build with police specifications; switch back in Customize."),
				rowOptions{
					actions: []map[string]any{
						ed.garageAction("garage_add", "添加警用规格", "Add police specification", map[string]any{"model": modelID, "policeSpec": true}, fieldsNoRecord, true, false),
					},
					category:    "police_spec",
					hasCategory: true,
				},
			))
		}
	}
	return rows, nil
}

func mustInt64(value any) int64 {
	n, _ := asInt(value)
	return n
}

func (ed *editor) garageShareRows(cars []InvRecord, spots []garageSpot) ([]map[string]any, error) {
	spotChoices, err := ed.garageSpotChoices(cars, spots, nil)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{
		ed.data.row(
			ed.data.translated("导入车辆文件", "Import vehicle files"),
			ed.data.translated(
				"导入车辆文件或粘贴文件中的 JSON 内容，将作为独立车辆加入空车位。车辆身份会重新生成，不会覆盖现有车辆；如需替换，请从那辆车的编辑页操作。",
				"Import a vehicle file or paste its JSON contents. Imports get fresh identities and free spaces. To replace a vehicle, open that vehicle first.",
			),
			rowOptions{actions: []map[string]any{
				ed.garageAction("garage_import", "导入为新车辆", "Import as new vehicles", nil, []map[string]any{
					ed.data.editField("text", ed.data.translated("车辆文件 JSON 内容", "Vehicle JSON file contents"), "", withType("multiline")),
					ed.data.editField("spot", ed.data.translated("目标车位（多辆时自动分配）", "Space (multiple vehicles use free spaces)"), "", ed.data.withChoices(spotChoices)),
					ed.data.editField("owner", ed.data.translated("使用角色", "Owner"), int64(0), ed.data.withChoices(ed.garageOwnerChoices())),
				}, true, false),
			}},
		),
	}
	for _, car := range cars {
		spot, hasSpot, err := ed.garageSpotOf(car, spots)
		if err != nil {
			return nil, err
		}
		if !hasSpot {
			continue
		}
		record, err := ed.garageRecordOf(car)
		if err != nil {
			return nil, err
		}
		if record == nil {
			continue
		}
		model, err := ed.garageModelOf(car)
		if err != nil {
			return nil, err
		}
		title := ed.garageModelLabel(model)
		if title == "" {
			title = ed.data.itemDisplayEnglish(car.Item)
		}
		plate, _ := record.plate()
		_ = spot
		rows = append(rows, ed.data.row(
			title,
			plate,
			rowOptions{actions: []map[string]any{
				ed.garageAction("garage_export_file", "导出车辆文件", "Export vehicle file", map[string]any{"group": car.Group, "uid": car.UID}, nil, false, true),
			}},
		))
	}
	return rows, nil
}

func (ed *editor) garageWorkshopRows(query map[string]string, cars []InvRecord, spots []garageSpot) ([]map[string]any, error) {
	groupRaw, hasGroup := query["group"]
	uidRaw, hasUID := query["uid"]
	if !hasGroup || !hasUID {
		return nil, newErr("bad_request")
	}
	group, err := garageParseInt(groupRaw)
	if err != nil {
		return nil, newErr("bad_request")
	}
	uid, err := garageParseInt(uidRaw)
	if err != nil {
		return nil, newErr("bad_request")
	}
	car, err := ed.garageRecord(group, uid)
	if err != nil {
		return nil, err
	}
	if car.Table != inventoryTables[garageVehicleTableIdx] {
		return nil, newErr("bad_request")
	}
	model, err := ed.garageModelOf(car)
	if err != nil {
		return nil, err
	}
	record, err := ed.garageRecordOf(car)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"group": car.Group, "uid": car.UID}
	if record == nil {
		return []map[string]any{ed.data.row(
			ed.data.translated("该车辆缺少配置记录", "No configuration record"),
			ed.data.translated("返回车辆编辑页，先重建完整原厂配置。", "Rebuild the stock configuration from the vehicle page first."),
			rowOptions{},
		)}, nil
	}
	modelID, _ := garageInt(model["id"])
	ownSlots := garageObj(ed.garageSlots()[fmt.Sprintf("%d", modelID)])
	force := query["force"] == "1"
	page := query["page"]
	if page == "" {
		page = "garagecustom"
	}
	if page == "garageparts" && query["donor"] == "" {
		rows := []map[string]any{ed.data.row(
			ed.data.translated("选择配件来源车型", "Choose a donor model"),
			ed.data.translated(
				"其他车型的外观配件可能无法显示。此操作保留原车身份、车位和其他配件。",
				"Parts from another model may not display. The car keeps its identity, space and other parts.",
			),
			rowOptions{actions: []map[string]any{
				func() map[string]any {
					label := ed.data.translated("显示强制安装选项", "Show forced fitting")
					extra := map[string]any{}
					if force {
						label = ed.data.translated("仅显示共有槽位", "Show shared slots")
					} else {
						extra["force"] = "1"
					}
					for k, v := range extra {
						body[k] = v
					}
					return ed.data.jump("garageparts", label, body)
				}(),
			}},
		)}
		for _, entry := range ed.garageOrderedEntries("models") {
			donor := entry.value
			donorID, _ := garageInt(donor["id"])
			if donorID == modelID {
				continue
			}
			if !force {
				shared := false
				for key := range garageObj(ed.garageSlots()[fmt.Sprintf("%d", donorID)]) {
					if _, ok := ownSlots[key]; ok {
						shared = true
						break
					}
				}
				if !shared {
					continue
				}
			}
			jumpBody := map[string]any{"group": car.Group, "uid": car.UID, "donor": donorID}
			if force {
				jumpBody["force"] = "1"
			}
			rows = append(rows, ed.data.row(
				donor["label"],
				donor["category"],
				rowOptions{
					actions:     []map[string]any{ed.data.jump("garageparts", ed.data.translated("选择配件", "Choose parts"), jumpBody)},
					category:    toString(donor["category"]),
					hasCategory: true,
				},
			))
		}
		return rows, nil
	}
	donorID := modelID
	if raw := query["donor"]; raw != "" {
		if parsed, err := garageParseInt(raw); err == nil {
			donorID = parsed
		}
	}
	slots := garageObj(ed.garageSlots()[fmt.Sprintf("%d", donorID)])
	foreign := donorID != modelID
	titleZh := fmt.Sprintf("%s · 改装", toString(model["label"]))
	titleEN := fmt.Sprintf("%s · Customize", toString(model["label"]))
	if foreign {
		titleZh = fmt.Sprintf("%s · 跨车型配件", toString(model["label"]))
		titleEN = fmt.Sprintf("%s · Donor parts", toString(model["label"]))
	}
	headerActions := []map[string]any{ed.data.jump("vehicle", ed.data.translated("返回车辆详情", "Vehicle details"), body)}
	if !foreign {
		headerActions = append(headerActions, ed.data.jump("garageparts", ed.data.translated("使用其他车型配件", "Parts from another model"), body))
	}
	rows := []map[string]any{ed.data.row(
		ed.data.translated(titleZh, titleEN),
		ed.data.translated(
			"改装会同时更新车辆配置与配件物品。选择后点击「保存全部」，所有修改都写入存档副本。",
			"Edits update the configuration and shop items together. Choose Save all to write your changes to the working copy.",
		),
		rowOptions{actions: headerActions, metadata: map[string]any{"visual": ed.combatVisualItem("vehicle", modelID, true)}},
	)}
	if force {
		rows = append(rows, ed.data.row(
			ed.data.translated("强制安装 · 仅限本地编辑", "Forced fitting · local files only"),
			ed.data.translated(
				"允许使用本车型没有的配件槽位。可能出现悬空、缺失或无效果，保存前请检查配置。",
				"Allows slots absent from this model. Parts may float, disappear or have no effect. Review the configuration before saving.",
			),
			rowOptions{},
		))
	}
	partLabels := ed.garagePartLabels()
	for _, key := range ed.garageCatalogueOrder().slotOrder[fmt.Sprintf("%d", donorID)] {
		spec := garageObj(slots[key])
		if len(spec) == 0 {
			continue
		}
		if foreign && !force {
			if _, ok := ownSlots[key]; !ok {
				continue
			}
			switch key {
			case "engine", "transmission", "boost", "induction":
				continue
			}
		}
		allowedRaw := spec["options"].([]any)
		current := uint32(0)
		for _, raw := range record.parts() {
			for _, option := range allowedRaw {
				if n, ok := garageInt(option); ok && toUint32(n) == raw {
					current = raw
				}
			}
		}
		label := toString(partLabels[key])
		if label == "" {
			label = key
		}
		var subtitle any = ed.data.translated("未安装 / 原厂状态", "Not fitted / stock")
		if current != 0 {
			subtitle = ed.garagePartLabel(current)
		}
		choices := []any{}
		if spec["nullable"] == true && !foreign {
			choices = append(choices, map[string]any{"value": int64(0), "label": ed.data.translated("移除 / 恢复空槽", "Remove / empty slot")})
		}
		for _, option := range allowedRaw {
			part, _ := garageInt(option)
			choiceLabel := ed.garagePartLabel(toUint32(part))
			if foreign {
				fit := "显示效果待验证 / Check fit"
				if ed.garageFit(toUint32(modelID), toUint32(part)) == "fits" {
					fit = "安装点匹配 / Fits"
				}
				choiceLabel += " · " + fit
			}
			choices = append(choices, map[string]any{"value": part, "label": choiceLabel})
		}
		actionBody := map[string]any{"group": car.Group, "uid": car.UID, "suffix": key}
		if foreign {
			actionBody["donor"] = donorID
		}
		if force {
			actionBody["force"] = true
		}
		actionLabelZh, actionLabelEN := "修改配件", "Set part"
		if foreign {
			actionLabelZh, actionLabelEN = "安装来源车型配件", "Fit donor part"
		}
		rows = append(rows, ed.data.row(
			label,
			subtitle,
			rowOptions{
				actions: []map[string]any{
					ed.garageAction("garage_mod", actionLabelZh, actionLabelEN, actionBody, []map[string]any{
						ed.data.editField("part", ed.data.translated("配件", "Part"), int64(current), ed.data.withChoices(choices)),
					}, true, false),
				},
				category:    "parts",
				hasCategory: true,
				id:          "garage-mod:" + key,
				hasID:       true,
			},
		))
	}
	if foreign {
		return rows, nil
	}
	equipment := garageObj(ed.garagePoliceEquip()[fmt.Sprintf("%d", modelID)])
	if len(equipment) > 0 {
		for _, kind := range []string{"bar", "livery", "lights"} {
			var options []any
			if kind == "bar" {
				options = ed.garageRoofBars()
			} else {
				field := "lights"
				if kind == "livery" {
					field = "liveries"
				}
				options, _ = equipment[field].([]any)
			}
			choices := []any{map[string]any{"value": int64(0), "label": ed.data.translated("移除", "Remove")}}
			for _, raw := range options {
				row, ok := raw.([]any)
				if !ok || len(row) < 2 {
					continue
				}
				value, _ := garageInt(row[0])
				label := ed.garagePartLabel(toUint32(value))
				if kind == "bar" {
					label = fmt.Sprintf("%v", row[1])
				}
				choices = append(choices, map[string]any{"value": value, "label": label})
			}
			names := map[string][2]string{
				"bar":    {"车顶警灯", "Roof light bar"},
				"livery": {"警用涂装", "Police livery"},
				"lights": {"灯光组合", "Light pattern"},
			}
			rows = append(rows, ed.data.row(
				ed.data.translated(names[kind][0], names[kind][1]),
				"",
				rowOptions{
					actions: []map[string]any{
						ed.garageAction("garage_siren", "设置", "Set", map[string]any{"group": car.Group, "uid": car.UID, "kind": kind}, []map[string]any{
							ed.data.editField("part", ed.data.translated("配置", "Configuration"), int64(0), ed.data.withChoices(choices)),
						}, true, false),
					},
					category:    "police",
					hasCategory: true,
				},
			))
		}
		soundRaw, _ := equipment["sound"].([]any)
		soundEnabled := false
		for _, raw := range soundRaw {
			if part, ok := garageInt(raw); ok {
				for _, have := range record.parts() {
					if toUint32(part) == have {
						soundEnabled = true
					}
				}
			}
		}
		rows = append(rows, ed.data.row(
			ed.data.translated("警笛声音", "Siren sound"),
			"",
			rowOptions{
				actions: []map[string]any{
					ed.garageAction("garage_siren", "设置警笛声音", "Set siren sound", map[string]any{"group": car.Group, "uid": car.UID, "kind": "sound"}, []map[string]any{
						ed.data.editField("enabled", ed.data.translated("启用警笛", "Enable siren"), soundEnabled),
					}, true, false),
				},
				category:    "police",
				hasCategory: true,
			},
		))
	}
	if specRaw, ok := ed.garagePoliceSpecs()[fmt.Sprintf("%d", modelID)]; ok {
		spec, _ := garageInt(specRaw)
		rows = append(rows, ed.data.row(
			ed.data.translated("警用规格", "Police specifications"),
			ed.data.translated(
				"切换整车的普通 / 警用规格，保留其他配件。",
				"Switch between regular and police specifications while retaining parts.",
			),
			rowOptions{
				actions: []map[string]any{
					ed.garageAction("garage_police_spec", "切换警用规格", "Set police specifications", body, []map[string]any{
						ed.data.editField("enabled", ed.data.translated("使用警用规格", "Police specifications"), uint32(record.spec()) == toUint32(spec)),
					}, true, false),
				},
				category:    "police",
				hasCategory: true,
			},
		))
	}
	return rows, nil
}

// keep sort imported for deterministic helper usage in future edits.
var _ = sort.Strings
