package xcengine

import "math"

// Row/action/field builders mirroring the Dart helpers in game_editor.dart.
// The frontend renders the view JSON generically, so the shapes must match:
//   editorLabel("wallet")        -> {"zh":"钱包现金","en":"wallet"}
//   editorLabel("Lucia")         -> "Lucia"
//   editField(...).min / .max    -> omitted when null
//   action(...).fields           -> always present ([] when empty)

const (
	minInt64 = int64(-0x8000000000000000)
	maxInt64 = int64(0x7fffffffffffffff)
	minFloat = -3.4028234663852886e38
	maxFloat = 3.4028234663852886e38
	maxInt32 = int64(0x7fffffff)
)

func (d *Data) translated(zh, en string) map[string]any {
	return map[string]any{"zh": zh, "en": en}
}

type fieldOption func(map[string]any)

func withRange(min, max any) fieldOption {
	return func(m map[string]any) {
		if min != nil {
			m["min"] = min
		}
		if max != nil {
			m["max"] = max
		}
	}
}

func (d *Data) withChoices(choices []any) fieldOption {
	return func(m map[string]any) {
		labelled := make([]any, 0, len(choices))
		for _, choice := range choices {
			if cm, ok := choice.(map[string]any); ok {
				copied := make(map[string]any, len(cm))
				for k, v := range cm {
					copied[k] = v
				}
				if label, has := copied["label"]; has {
					copied["label"] = d.EditorLabel(label)
				} else if value, has := copied["value"]; has {
					copied["label"] = d.EditorLabel(value)
				}
				labelled = append(labelled, copied)
			} else {
				labelled = append(labelled, choice)
			}
		}
		m["choices"] = labelled
	}
}

func withType(kind string) fieldOption {
	return func(m map[string]any) {
		m["type"] = kind
	}
}

func fieldType(value any) string {
	switch value.(type) {
	case bool:
		return "bool"
	case int64, int:
		return "int"
	case float64:
		return "number"
	default:
		return "text"
	}
}

func (d *Data) editField(key string, label any, value any, opts ...fieldOption) map[string]any {
	kind := fieldType(value)
	field := map[string]any{
		"key":   key,
		"label": d.EditorLabel(label),
		"value": value,
		"type":  kind,
	}
	for _, opt := range opts {
		opt(field)
	}
	if _, hasType := field["type"]; hasType && field["type"] != kind {
		// explicit type wins; ranges below only apply to the value's own kind
	}
	if _, has := field["min"]; !has {
		switch value.(type) {
		case int64, int:
			field["min"] = int64(-9223372036854775808)
		case float64:
			field["min"] = minFloat
		}
	}
	if _, has := field["max"]; !has {
		switch value.(type) {
		case int64, int:
			field["max"] = int64(9223372036854775807)
		case float64:
			field["max"] = maxFloat
		}
	}
	return field
}

// editFieldExplicit lets callers pass explicit min/max/type without the
// default value-derived range (used for string fields with choices).
func (d *Data) editFieldTyped(key string, label any, value any, kind string, min, max any, choices []any) map[string]any {
	field := map[string]any{
		"key":   key,
		"label": d.EditorLabel(label),
		"value": value,
		"type":  kind,
	}
	if min != nil {
		field["min"] = min
	}
	if max != nil {
		field["max"] = max
	}
	if choices != nil {
		labelled := make([]any, 0, len(choices))
		for _, choice := range choices {
			if cm, ok := choice.(map[string]any); ok {
				copied := make(map[string]any, len(cm))
				for k, v := range cm {
					copied[k] = v
				}
				copied["label"] = d.EditorLabel(copied["label"])
				labelled = append(labelled, copied)
			} else {
				labelled = append(labelled, choice)
			}
		}
		field["choices"] = labelled
	}
	return field
}

func (d *Data) action(id string, label any, body map[string]any, fields []map[string]any, experimental bool) map[string]any {
	if body == nil {
		body = map[string]any{}
	}
	if fields == nil {
		fields = []map[string]any{}
	}
	out := map[string]any{
		"action": id,
		"label":  d.EditorLabel(label),
		"body":   body,
		"fields": fields,
	}
	if experimental {
		out["experimental"] = true
	}
	return out
}

type rowOptions struct {
	actions     []map[string]any
	category    string
	hasCategory bool
	id          string
	hasID       bool
	literal     bool
	metadata    map[string]any
}

func (d *Data) row(title, subtitle any, opts rowOptions) map[string]any {
	if opts.actions == nil {
		opts.actions = []map[string]any{}
	}
	out := map[string]any{
		"title":    title,
		"subtitle": subtitle,
		"actions":  opts.actions,
	}
	if !opts.literal {
		out["title"] = d.EditorLabel(title)
		out["subtitle"] = d.EditorLabel(subtitle)
	} else {
		out["literal"] = true
	}
	if opts.hasCategory {
		out["category"] = opts.category
	}
	if opts.hasID {
		out["id"] = opts.id
	}
	for k, v := range opts.metadata {
		out[k] = v
	}
	return out
}

func (d *Data) jump(section string, label any, body map[string]any) map[string]any {
	if body == nil {
		body = map[string]any{}
	}
	return map[string]any{
		"go":    section,
		"label": d.EditorLabel(label),
		"body":  body,
	}
}

func (d *Data) scopeField() map[string]any {
	return d.editFieldTyped("scope", d.translated("应用范围", "Apply to"), "current", "text", nil, nil, []any{
		map[string]any{"value": "current", "label": d.translated("当前槽", "Current slot")},
		map[string]any{"value": "all", "label": d.translated("全部槽", "All slots")},
	})
}

func maxInt64Of(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minInt64Of(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func minFloat64Of(a, b float64) float64 { return math.Min(a, b) }
