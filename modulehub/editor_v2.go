package modulehub

// Version 2 transports a catalog and bounded pages, never a complete data set.
import (
	"fmt"
	"strings"
)

type EditorState struct {
	Revision    string `json:"revision"`
	Dirty       bool   `json:"dirty"`
	ChangeCount int    `json:"changeCount"`
	UndoCount   int    `json:"undoCount"`
	RedoCount   int    `json:"redoCount"`
	Message     string `json:"message,omitempty"`
}
type EditorQuery struct {
	CategoryID string            `json:"categoryId"`
	Offset     int               `json:"offset"`
	Limit      int               `json:"limit"`
	Search     string            `json:"search,omitempty"`
	Filter     string            `json:"filter,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
}
type EditorParameter struct {
	FormField
	// catalog loads choices from /options. The other three controls invoke OS dialogs.
	Picker string `json:"picker,omitempty"`
}
type EditorCommand struct {
	ID       string            `json:"id"`
	Label    string            `json:"label"`
	Confirm  string            `json:"confirm,omitempty"`
	Disabled string            `json:"disabled,omitempty"`
	Mutates  bool              `json:"mutates"`
	Target   *EditorQuery      `json:"target,omitempty"`
	Fields   []EditorParameter `json:"fields"`
	Values   map[string]any    `json:"values"`
}
type EditorProperty struct {
	Label string `json:"label"`
	Value string `json:"value"`
}
type EditorRow struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Description string           `json:"description,omitempty"`
	Properties  []EditorProperty `json:"properties,omitempty"`
	Actions     []EditorCommand  `json:"actions"`
}
type EditorPage struct {
	CategoryID string          `json:"categoryId"`
	State      EditorState     `json:"state"`
	Offset     int             `json:"offset"`
	Limit      int             `json:"limit"`
	Total      int             `json:"total"`
	Rows       []EditorRow     `json:"rows"`
	Actions    []EditorCommand `json:"actions"`
	Filters    []FormOption    `json:"filters,omitempty"`
	Note       string          `json:"note,omitempty"`
}
type EditorInvocation struct {
	WorkspaceID string         `json:"workspaceId"`
	Revision    string         `json:"revision"`
	Query       EditorQuery    `json:"query"`
	RowID       string         `json:"rowId"`
	ActionID    string         `json:"actionId"`
	Values      map[string]any `json:"values"`
	Operation   string         `json:"operation,omitempty"`
	FieldID     string         `json:"fieldId,omitempty"`
	Search      string         `json:"search,omitempty"`
	Offset      int            `json:"offset,omitempty"`
}
type EditorOptions struct {
	Options []FormOption `json:"options"`
	Total   int          `json:"total"`
	Offset  int          `json:"offset"`
}

func ValidateEditorState(s EditorState) error {
	if s.Revision == "" || len(s.Revision) > 128 || s.ChangeCount < 0 || s.UndoCount < 0 || s.RedoCount < 0 {
		return fmt.Errorf("编辑器状态无效")
	}
	return nil
}
func ValidateEditorCatalog(d FormDocument) error {
	if d.State == nil || d.Title == "" || len(d.Title) > 512 || len(d.Categories) == 0 || len(d.Categories) > 4096 || len(d.Fields) != 0 || len(d.Values) != 0 {
		return fmt.Errorf("第二版标准编辑器需要目录和状态，字段须按页返回")
	}
	if err := ValidateEditorState(*d.State); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, c := range d.Categories {
		if !formFieldID.MatchString(c.ID) || seen[c.ID] || c.Name == "" || len(c.Name) > 512 || len(c.Fields) != 0 || len(c.Actions) != 0 {
			return fmt.Errorf("编辑器目录无效或重复：%s", c.ID)
		}
		seen[c.ID] = true
	}
	return nil
}
func ValidateEditorQuery(q EditorQuery) error {
	if !formFieldID.MatchString(q.CategoryID) || q.Offset < 0 || q.Offset > 100000000 || q.Limit < 1 || q.Limit > 100 || len(q.Search) > 512 || len(q.Filter) > 512 || len(q.Params) > 24 {
		return fmt.Errorf("分页查询无效")
	}
	for k, v := range q.Params {
		if len(k) > 64 || len(v) > 1024 || strings.HasPrefix(k, "_") || k == "offset" || k == "limit" || k == "q" || k == "category" || k == "filter" || k == "categoryId" {
			return fmt.Errorf("查询参数无效")
		}
	}
	return nil
}
func ValidateEditorPage(p EditorPage, q EditorQuery) error {
	if p.CategoryID != q.CategoryID || p.Offset != q.Offset || p.Limit < 1 || p.Limit > 100 || p.Total < 0 || len(p.Rows) > p.Limit || len(p.Actions) > 64 || len(p.Filters) > 500 {
		return fmt.Errorf("编辑器分页响应无效")
	}
	if err := ValidateEditorState(p.State); err != nil {
		return err
	}
	check := func(actions []EditorCommand) error {
		seen := map[string]bool{}
		for _, a := range actions {
			if !formFieldID.MatchString(a.ID) || seen[a.ID] || a.Label == "" || len(a.Label) > 512 || len(a.Fields) > 128 || len(a.Confirm) > 2000 {
				return fmt.Errorf("编辑器动作定义无效")
			}
			seen[a.ID] = true
			if a.Target != nil {
				if a.Mutates || len(a.Fields) > 0 {
					return fmt.Errorf("导航动作不能写入数据")
				}
				if err := ValidateEditorQuery(*a.Target); err != nil {
					return err
				}
			}
			fs := []FormField{}
			for _, f := range a.Fields {
				g := f.FormField
				switch f.Picker {
				case "":
				case "catalog":
					if g.Type != "select" {
						return fmt.Errorf("目录选择器需要 select")
					}
					g.Options = []FormOption{{Label: "目录", Value: "placeholder"}}
				case "file", "directory", "save-file":
					if g.Type != "text" {
						return fmt.Errorf("文件选择器需要 text")
					}
				default:
					return fmt.Errorf("不支持的选择器")
				}
				fs = append(fs, g)
			}
			if len(fs) > 0 {
				if err := ValidateForm(FormDocument{SchemaVersion: 1, Title: a.Label, Fields: fs}); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := check(p.Actions); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, r := range p.Rows {
		if !formFieldID.MatchString(r.ID) || seen[r.ID] || len(r.Actions) > 64 || len(r.Title) > 4096 || len(r.Properties) > 64 {
			return fmt.Errorf("编辑器数据行无效")
		}
		seen[r.ID] = true
		if err := check(r.Actions); err != nil {
			return err
		}
	}
	return nil
}
func FindEditorCommand(p EditorPage, row, id string) (EditorCommand, error) {
	actions := p.Actions
	if row != "" {
		actions = nil
		for _, r := range p.Rows {
			if r.ID == row {
				actions = r.Actions
				break
			}
		}
	}
	for _, a := range actions {
		if a.ID == id && a.Target == nil && a.Disabled == "" {
			return a, nil
		}
	}
	return EditorCommand{}, fmt.Errorf("动作已变化或不可用，请刷新当前页")
}
func ValidateEditorArguments(a EditorCommand, values map[string]any) error {
	if len(values) != len(a.Fields) {
		return fmt.Errorf("动作参数不完整或包含未知字段")
	}
	fs := []FormField{}
	for _, p := range a.Fields {
		f := p.FormField
		v, ok := values[f.ID]
		if !ok {
			return fmt.Errorf("缺少参数 %s", f.Label)
		}
		if p.Picker == "catalog" {
			s, ok := v.(string)
			if !ok || len(s) > 1024 || s == "" {
				return fmt.Errorf("请选择 %s", f.Label)
			}
			f.Options = []FormOption{{Label: s, Value: s}}
		}
		fs = append(fs, f)
	}
	return ValidateFormValues(FormDocument{Fields: fs, Values: a.Values}, values)
}
