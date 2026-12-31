package gta6

// Standard editor protocol structures (schemaVersion 1).

type editorCategory struct {
	ID          string           `json:"id"`
	Slot        string           `json:"slot,omitempty"`
	Group       string           `json:"group,omitempty"`
	Name        string           `json:"name"`
	Icon        string           `json:"icon,omitempty"`
	Layout      string           `json:"layout,omitempty"`
	Description string           `json:"description,omitempty"`
	Fields      []map[string]any `json:"fields"`
}

type editorDocument struct {
	SchemaVersion int              `json:"schemaVersion"`
	Title         string           `json:"title"`
	Description   string           `json:"description,omitempty"`
	Message       string           `json:"message,omitempty"`
	Categories    []editorCategory `json:"categories"`
	Values        map[string]any   `json:"values"`
}

// builtDoc pairs the wire document with lookup tables used by POST validation.
type builtDoc struct {
	Doc          editorDocument
	Fields       map[string]*fieldRec
	Bindings     []*binding
	Workspace    *workspaceState
	NoSlotReason string
}
