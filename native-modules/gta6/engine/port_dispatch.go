package xcengine

// applyPorts routes actions owned by the legacy-port groups. The order mirrors
// the Dart GameEditor.apply order: combat, garage, updates, progress/misc,
// advanced/wardrobe. Actions not claimed by any group fall through to the
// existing Go handlers (applyExtras / switch in views.go).
func (ed *editor) applyPorts(v map[string]any, action string) (bool, error) {
	handlers := []func(map[string]any, string) (bool, error){
		ed.applyCombat,
		ed.applyGarage,
		ed.applyUpdates,
		ed.applyMisc,
		ed.applyAdvanced,
	}
	for _, handler := range handlers {
		if handled, err := handler(v, action); handled {
			return true, err
		}
	}
	return false, nil
}
