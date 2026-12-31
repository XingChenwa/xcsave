package modulehub

import (
	"fmt"
	"testing"
)

func TestOptionalLibraryFeatures(t *testing.T) {
	ids := []string{"PPSA12345"}
	f := ModuleFeatures{Capabilities: []string{"inspect", "edit", "verify"}, WorkspaceMode: "required", GameNames: map[string]string{ids[0]: "标题"}}
	if err := f.Validate([]string{"ps5", "switch"}, ids); err != nil {
		t.Fatal(err)
	}
	if f.Validate([]string{"pc"}, ids) == nil {
		t.Fatal("PC-only cannot require a PS5 workspace")
	}
	for _, mode := range []string{"required", "optional"} {
		pc := ModuleFeatures{WorkspaceMode: mode}
		for _, titles := range [][]string{{"GTA6"}, {"gtavi"}, nil} {
			if err := pc.Validate([]string{"pc"}, titles); err != nil {
				t.Fatalf("PC %v %v: %v", mode, titles, err)
			}
		}
		if pc.Validate([]string{"pc"}, []string{"PPSA12345"}) == nil || pc.Validate([]string{"xbox"}, []string{"GTA6"}) == nil {
			t.Fatal("unsupported platform/title accepted")
		}
	}
	for _, b := range []ModuleFeatures{{Capabilities: []string{"other"}}, {Capabilities: []string{"verify", "verify"}}, {WorkspaceMode: "last"}, {GameNames: map[string]string{"UNKNOWN": "A"}}} {
		if b.Validate([]string{"ps5"}, ids) == nil {
			t.Fatal("invalid capabilities accepted", b)
		}
	}
}
func TestEditorGroupsControlsAndSync(t *testing.T) {
	min, max, step := 0.0, 10.0, 0.5
	sample := func() FormDocument {
		doc := FormDocument{SchemaVersion: 1, Title: "Editor"}
		for i := 0; i < 2; i++ {
			id := fmt.Sprintf("slot%d", i)
			doc.Categories = append(doc.Categories, EditorCategory{ID: id, Name: "Stats", Slot: id, Layout: "rows", Fields: []FormField{
				{ID: id + ".scale", Label: "Scale", Type: "number", Control: "slider", Min: &min, Max: &max, Step: &step, SyncKey: "scale"},
				{ID: id + ".text", Label: "Note", Type: "text", Control: "textarea", MaxLength: 2},
			}})
		}
		return doc
	}
	d := sample()
	if err := PrepareEditor(&d); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFormValues(d, map[string]any{"slot0.scale": 1.5, "slot1.text": "游戏"}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []map[string]any{{"slot0.scale": 1.25}, {"slot0.text": "游戏库"}} {
		if ValidateFormValues(d, v) == nil {
			t.Fatal("invalid field accepted", v)
		}
	}
	for _, edit := range []func(*EditorCategory){
		func(c *EditorCategory) { c.Fields[0].Max = nil },
		func(c *EditorCategory) { c.Fields[0].ReadOnly = true },
		func(c *EditorCategory) { c.Fields[0].Step = nil },
		func(c *EditorCategory) { c.Fields[1].Control = "segments" },
		func(c *EditorCategory) { c.Layout = "unknown" },
		func(c *EditorCategory) { c.Slot = "slot1" },
	} {
		bad := sample()
		edit(&bad.Categories[0])
		if PrepareEditor(&bad) == nil {
			t.Fatal("invalid grouping or control accepted")
		}
	}
}
func TestExpandedEditorLimits(t *testing.T) {
	doc := FormDocument{SchemaVersion: 1, Title: "Large", Categories: []EditorCategory{{ID: "large", Name: "Many"}}}
	for i := 0; i < 4096; i++ {
		doc.Categories[0].Fields = append(doc.Categories[0].Fields, FormField{ID: fmt.Sprintf("n%d", i), Type: "integer", Label: "Value"})
	}
	if err := PrepareEditor(&doc); err != nil {
		t.Fatal(err)
	}
	doc.Fields = nil
	doc.Categories[0].Fields = append(doc.Categories[0].Fields, FormField{ID: "extra", Type: "integer", Label: "More"})
	if PrepareEditor(&doc) == nil {
		t.Fatal("oversized editor accepted")
	}
}
