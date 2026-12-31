package modulehub

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
)

type FieldCondition struct {
	Field  string `json:"field"`
	Equals any    `json:"equals"`
}
type FormOption struct {
	Image string `json:"image,omitempty"`
	Label string `json:"label"`
	Value string `json:"value"`
}
type FormField struct {
	VisibleWhen *FieldCondition `json:"visibleWhen,omitempty"`
	EnabledWhen *FieldCondition `json:"enabledWhen,omitempty"`
	Section     string          `json:"section,omitempty"`
	Unit        string          `json:"unit,omitempty"`
	Control     string          `json:"control,omitempty"`
	Step        *float64        `json:"step,omitempty"`
	SyncKey     string          `json:"syncKey,omitempty"`
	MaxLength   int             `json:"maxLength,omitempty"`
	ID          string          `json:"id"`
	Label       string          `json:"label"`
	Type        string          `json:"type"`
	Help        string          `json:"help,omitempty"`
	Required    bool            `json:"required,omitempty"`
	ReadOnly    bool            `json:"readOnly,omitempty"`
	Min         *float64        `json:"min,omitempty"`
	Max         *float64        `json:"max,omitempty"`
	Options     []FormOption    `json:"options,omitempty"`
}
type FormDocument struct {
	State         *EditorState     `json:"state,omitempty"`
	Categories    []EditorCategory `json:"categories,omitempty"`
	SchemaVersion int              `json:"schemaVersion"`
	Title         string           `json:"title"`
	Description   string           `json:"description,omitempty"`
	Message       string           `json:"message,omitempty"`
	Fields        []FormField      `json:"fields"`
	Values        map[string]any   `json:"values"`
}

type EditorCategory struct {
	Summary     []string       `json:"summary,omitempty"`
	Layout      string         `json:"layout,omitempty"`
	Description string         `json:"description,omitempty"`
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Group       string         `json:"group,omitempty"`
	Slot        string         `json:"slot,omitempty"`
	Icon        string         `json:"icon,omitempty"`
	Fields      []FormField    `json:"fields"`
	Actions     []EditorAction `json:"actions,omitempty"`
}
type EditorAction struct {
	Confirm string         `json:"confirm,omitempty"`
	Label   string         `json:"label"`
	Set     map[string]any `json:"set"`
}

// PrepareEditor builds one validated field list for the whole editing session.
// Presets are literal edits within one category, never executable commands.
func PrepareEditor(doc *FormDocument) error {
	if doc.SchemaVersion == 2 {
		return ValidateEditorCatalog(*doc)
	}
	if len(doc.Categories) == 0 || len(doc.Categories) > 512 || len(doc.Fields) != 0 {
		return fmt.Errorf("标准编辑器需要 1～512 个分类，字段须放在各自的分类中")
	}
	seen := map[string]bool{}
	fields := make([]FormField, 0)
	byKey := map[string]FormField{}
	used := map[[2]string]bool{}
	for _, cat := range doc.Categories {
		if !formFieldID.MatchString(cat.ID) || seen[cat.ID] || strings.TrimSpace(cat.Name) == "" || len(cat.Fields) == 0 || len(cat.Actions) > 12 {
			return fmt.Errorf("分类 %q 的标识、名称、字段或操作数量无效", cat.ID)
		}
		seen[cat.ID] = true
		fields = append(fields, cat.Fields...)
		if len(fields) > 4096 {
			return fmt.Errorf("所有分类合计最多 4096 个字段")
		}
		if cat.Layout != "" && cat.Layout != "cards" && cat.Layout != "rows" && cat.Layout != "table" {
			return fmt.Errorf("分类 %s 的布局无效", cat.Name)
		}
		writable := map[string]bool{}
		for _, field := range cat.Fields {
			writable[field.ID] = !field.ReadOnly
			if k := field.SyncKey; k != "" {
				slot := cat.Slot
				if slot == "" {
					slot = "默认存档"
				}
				pair := [2]string{slot, k}
				if used[pair] || !formFieldID.MatchString(k) || field.ReadOnly {
					return fmt.Errorf("同一存档槽的 syncKey 必须唯一且对应可写字段")
				}
				used[pair] = true
				// Bulk edits must have identical input constraints across slots.
				signature := FormField{Type: field.Type, Min: field.Min, Max: field.Max, Step: field.Step, Required: field.Required, Options: field.Options, MaxLength: field.MaxLength, Unit: field.Unit}
				if field.Control == "multiselect" {
					signature.Control = field.Control
				}
				if other, ok := byKey[k]; ok && !reflect.DeepEqual(other, signature) {
					return fmt.Errorf("跨槽位字段 %s 的约束不一致", k)
				}
				byKey[k] = signature
			}
		}
		if len(cat.Summary) > 8 {
			return fmt.Errorf("概览最多放置 8 个字段")
		}
		summary := map[string]bool{}
		for _, id := range cat.Summary {
			if _, ok := writable[id]; !ok || summary[id] {
				return fmt.Errorf("概览需要本分类内不重复的字段 ID")
			}
			summary[id] = true
		}
		for _, action := range cat.Actions {
			if len(action.Confirm) > 800 || strings.TrimSpace(action.Label) == "" || len(action.Set) == 0 {
				return fmt.Errorf("分类 %s 的操作缺少名称或预设值", cat.Name)
			}
			for key, value := range action.Set {
				if !writable[key] || value == nil {
					return fmt.Errorf("操作 %s 只能修改本分类的可写字段且值不能为空", action.Label)
				}
			}
			if err := validateFormValues(FormDocument{Fields: cat.Fields}, action.Set, false); err != nil {
				return fmt.Errorf("操作 %s：%w", action.Label, err)
			}
		}
	}
	doc.Fields = fields
	return ValidateForm(*doc)
}

var imageOption = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,[A-Za-z0-9+/]+=*$`)
var formFieldID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$`)

func ValidateForm(document FormDocument) error {
	limit := 200
	if len(document.Categories) > 0 {
		limit = 4096
	}
	if document.SchemaVersion != 1 || strings.TrimSpace(document.Title) == "" || len(document.Fields) == 0 || len(document.Fields) > limit {
		return fmt.Errorf("表单需要 schemaVersion=1、标题和 1～%d 个字段", limit)
	}
	seen := map[string]bool{}
	for _, field := range document.Fields {
		if !formFieldID.MatchString(field.ID) || seen[field.ID] || strings.TrimSpace(field.Label) == "" {
			return fmt.Errorf("表单字段标识重复、无效或缺少标签")
		}
		seen[field.ID] = true
		switch field.Type {
		case "text", "number", "integer", "boolean", "select":
		default:
			return fmt.Errorf("字段 %s 的类型不受支持", field.ID)
		}
		if field.Min != nil && (math.IsNaN(*field.Min) || math.IsInf(*field.Min, 0)) || field.Max != nil && (math.IsNaN(*field.Max) || math.IsInf(*field.Max, 0)) {
			return fmt.Errorf("字段范围无效")
		}
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
			return fmt.Errorf("字段最小值不能大于最大值")
		}
		if field.MaxLength < 0 || field.MaxLength > 65536 || (field.MaxLength > 0 && field.Type != "text") || len(field.Unit) > 48 || len(field.Section) > 180 {
			return fmt.Errorf("字段 %s 的长度、单位或分组无效", field.ID)
		}
		numeric := field.Type == "integer" || field.Type == "number"
		if field.Step != nil && (!numeric || !(*field.Step > 0) || math.IsInf(*field.Step, 0) || (field.Type == "integer" && math.Trunc(*field.Step) != *field.Step)) {
			return fmt.Errorf("%s 的步长无效", field.Label)
		}
		switch field.Control {
		case "":
		case "slider":
			if !numeric || field.Min == nil || field.Max == nil || *field.Min >= *field.Max || (field.Type == "integer" && (math.Trunc(*field.Min) != *field.Min || math.Trunc(*field.Max) != *field.Max)) {
				return fmt.Errorf("滑块 %s 需要有效的数值范围", field.Label)
			}
		case "textarea":
			if field.Type != "text" {
				return fmt.Errorf("多行控件需要文本字段")
			}
		case "search", "images":
			if field.Type != "select" {
				return fmt.Errorf("搜索和图像控件需要选择字段")
			}
		case "multiselect":
			if field.Type != "text" || field.MaxLength != 0 {
				return fmt.Errorf("多选需要不设长度限制的文本字段")
			}
		case "segments":
			if field.Type != "select" || len(field.Options) > 8 {
				return fmt.Errorf("分段选择需要不超过 8 个选项")
			}
		default:
			return fmt.Errorf("字段 %s 的控件无效", field.ID)
		}
		if field.Type == "select" || field.Control == "multiselect" {
			if len(field.Options) == 0 || len(field.Options) > 500 {
				return fmt.Errorf("选择字段需要 1～500 个选项")
			}
			options := map[string]bool{}
			for _, option := range field.Options {
				if option.Label == "" || strings.TrimSpace(option.Value) == "" || options[option.Value] {
					return fmt.Errorf("选择字段的选项无效或重复")
				}
				if option.Image != "" && (len(option.Image) > 128<<10 || !imageOption.MatchString(option.Image)) {
					return fmt.Errorf("选项图片只允许内嵌 PNG、JPEG、WebP")
				}
				options[option.Value] = true
			}
		}
	}
	for _, f := range document.Fields {
		for _, rule := range []*FieldCondition{f.VisibleWhen, f.EnabledWhen} {
			if rule == nil {
				continue
			}
			if rule.Field == f.ID || !seen[rule.Field] {
				return fmt.Errorf("%s 的联动字段无效", f.Label)
			}
			switch rule.Equals.(type) {
			case nil, string, bool, float64, json.Number, int:
			default:
				return fmt.Errorf("条件值必须是单值")
			}
		}
	}
	return validateFormValues(document, document.Values, false)
}
func ValidateFormValues(document FormDocument, values map[string]any) error {
	return validateFormValues(document, values, true)
}
func validateFormValues(document FormDocument, values map[string]any, saving bool) error {
	fields := map[string]FormField{}
	for _, field := range document.Fields {
		fields[field.ID] = field
	}
	for id := range values {
		if _, ok := fields[id]; !ok {
			return fmt.Errorf("未知表单字段 %s", id)
		}
	}
	for _, field := range document.Fields {
		value, exists := values[field.ID]
		active := true
		for _, rule := range []*FieldCondition{field.VisibleWhen, field.EnabledWhen} {
			if rule != nil && !reflect.DeepEqual(formScalar(values[rule.Field]), formScalar(rule.Equals)) {
				active = false
			}
		}
		if saving && !active && !reflect.DeepEqual(formScalar(document.Values[field.ID]), formScalar(value)) {
			return fmt.Errorf("%s 已隐藏或不可用，请先撤销修改", field.Label)
		}
		if saving && field.ReadOnly {
			if previous, ok := document.Values[field.ID]; ok && previous != nil && (!exists || value == nil) {
				return fmt.Errorf("%s 为只读字段", field.Label)
			}
		}
		if !exists || value == nil {
			if field.Required && saving && active {
				return fmt.Errorf("请填写 %s", field.Label)
			}
			continue
		}
		if saving && field.ReadOnly {
			// JSON 1.0 is returned as 1 by JavaScript. Compare the decoded
			// scalar values rather than the lexical spelling of the number.
			if formScalar(document.Values[field.ID]) != formScalar(value) {
				return fmt.Errorf("%s 为只读字段", field.Label)
			}
		}
		switch field.Type {
		case "text", "select":
			text, ok := value.(string)
			if !ok || len(text) > 65536 {
				return fmt.Errorf("%s 需要文本值", field.Label)
			}
			if field.Control == "multiselect" {
				var selected []string
				if json.Unmarshal([]byte(text), &selected) != nil || selected == nil || len(selected) == 0 && saving && active && field.Required {
					return fmt.Errorf("%s 需要有效的多选值", field.Label)
				}
				valid := map[string]bool{}
				for _, o := range field.Options {
					valid[o.Value] = true
				}
				for _, v := range selected {
					if !valid[v] {
						return fmt.Errorf("%s 多选项无效或重复", field.Label)
					}
					delete(valid, v)
				}
			}
			if field.MaxLength > 0 && len([]rune(text)) > field.MaxLength {
				return fmt.Errorf("%s 最多 %d 个字符", field.Label, field.MaxLength)
			}
			if field.Required && saving && active && strings.TrimSpace(text) == "" {
				return fmt.Errorf("请填写 %s", field.Label)
			}
			if field.Type == "select" {
				valid := false
				for _, option := range field.Options {
					if text == option.Value {
						valid = true
						break
					}
				}
				if !valid {
					return fmt.Errorf("%s 的选择值无效", field.Label)
				}
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("%s 需要开关值", field.Label)
			}
		case "number", "integer":
			var number float64
			switch typed := value.(type) {
			case float64:
				number = typed
			case json.Number:
				var err error
				number, err = typed.Float64()
				if err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s 需要数值", field.Label)
			}
			if math.IsNaN(number) || math.IsInf(number, 0) || (field.Type == "integer" && (math.Trunc(number) != number || math.Abs(number) > 9007199254740991)) {
				return fmt.Errorf("%s 的数值或整数精度无效", field.Label)
			}
			if field.Min != nil && number < *field.Min || field.Max != nil && number > *field.Max {
				return fmt.Errorf("%s 超出允许范围", field.Label)
			}
			if field.Step != nil {
				origin := 0.0
				if field.Min != nil {
					origin = *field.Min
				}
				n := (number - origin) / *field.Step
				if math.IsInf(n, 0) || math.Abs(n-math.Round(n)) > 1e-7 {
					return fmt.Errorf("%s 与步长不符", field.Label)
				}
			}
		}
	}
	return nil
}

func formScalar(value any) any {
	if number, ok := value.(json.Number); ok {
		if n, err := number.Float64(); err == nil {
			return n
		}
	}
	return value
}
