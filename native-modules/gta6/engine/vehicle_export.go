package xcengine

import "encoding/json"

// VehicleJSON exports through the same schema/validator as garage_import. It
// deliberately rejects records that cannot be imported without losing data.
func (e *Engine) VehicleJSON(slot string, request map[string]any) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ed, err := e.stateFor(slot)
	if err != nil {
		return nil, err
	}
	cars, err := ed.garageCars()
	if err != nil {
		return nil, err
	}
	all, _ := request["all"].(bool)
	if !all {
		car, err := ed.garageCar(request)
		if err != nil {
			return nil, err
		}
		cars = []InvRecord{car}
	}
	spots, err := ed.garageSpots()
	if err != nil {
		return nil, err
	}
	result := []any{}
	for _, car := range cars {
		_, parked, err := ed.garageSpotOf(car, spots)
		if err != nil {
			return nil, err
		}
		if !parked {
			if all {
				continue
			}
			return nil, newErr("bad_value", "此车辆没有可导出的车位")
		}
		record, err := ed.garageRecordOf(car)
		if err != nil {
			return nil, err
		}
		if record == nil {
			if all {
				continue
			}
			return nil, newErr("bad_value", "此车辆缺少完整配置")
		}
		plate, ok := record.plate()
		if !ok {
			return nil, newErr("layout_changed")
		}
		children, err := ed.garageChildren(car.Group, car.UID)
		if err != nil {
			return nil, err
		}
		rows := []any{}
		for _, child := range children {
			table, err := ed.garageTableFor(child)
			if err != nil {
				return nil, err
			}
			flags, err := column(table, flagCol)
			if err != nil || child.Index < 0 || child.Index >= len(flags) {
				return nil, newErr("layout_changed")
			}
			flag, ok := flags[child.Index].(bool)
			if !ok {
				return nil, newErr("layout_changed")
			}
			rows = append(rows, []any{int64(child.Item), int64(child.Slot), flag, child.Amount})
		}
		words := []any{}
		for _, word := range record.parts() {
			words = append(words, int64(word))
		}
		preset, err := ed.garageValue(car, garageNamedPresetKey)
		if err != nil {
			return nil, err
		}
		first, err := ed.garageValue(car, garageNameOpt1Key)
		if err != nil {
			return nil, err
		}
		last, err := ed.garageValue(car, garageNameOpt2Key)
		if err != nil {
			return nil, err
		}
		shared := map[string]any{"model": int64(record.model()), "preset": int64(preset), "plate": plate, "words": words, "rows": rows, "name": []any{int64(first), int64(last)}}
		if err = ed.garageValidateShared(shared); err != nil {
			return nil, err
		}
		result = append(result, shared)
	}
	if len(result) == 0 {
		return nil, newErr("bad_value", "没有可导出的车辆")
	}
	raw, err := json.MarshalIndent(map[string]any{"format": "xcsaveps5-vehicles", "version": 1, "vehicles": result}, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(raw) > garageVehicleFileMax {
		return nil, newErr("bad_value", "车辆文件超过 1 MiB，请分别导出")
	}
	return raw, nil
}
