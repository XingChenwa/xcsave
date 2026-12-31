package modulehub

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEditorManifestAndCategoryBoundaries(t *testing.T) {
	entry := Entry{URL: "http://127.0.0.1:{port}/", OpenMode: "embedded"}
	if mode, err := ResolveModuleUI("editor", entry, "0.1.0"); err != nil || mode != "editor" {
		t.Fatal(mode, err)
	}
	if _, err := ResolveModuleUI("editor", entry, "0.0.9"); err == nil {
		t.Fatal("legacy host accepted")
	}
	if _, err := ModuleUI("editor", Entry{URL: "https://example.org/"}); err == nil {
		t.Fatal("remote editor accepted")
	}
	doc := func() FormDocument {
		return FormDocument{SchemaVersion: 1, Title: "Editor", Categories: []EditorCategory{
			{ID: "a", Name: "Profile", Fields: []FormField{{ID: "name", Type: "text", Label: "Name"}}, Actions: []EditorAction{{Label: "Reset", Set: map[string]any{"name": "Default"}}}},
			{ID: "b", Name: "Options", Fields: []FormField{{ID: "tips", Type: "boolean", Label: "Hints"}}},
		}}
	}
	ok := doc()
	if err := PrepareEditor(&ok); err != nil || len(ok.Fields) != 2 {
		t.Fatal(err)
	}
	for _, change := range []func([]EditorCategory){
		func(c []EditorCategory) { c[0].Fields[0].ReadOnly = true },
		func(c []EditorCategory) { c[0].Actions[0].Set["tips"] = true },
		func(c []EditorCategory) { c[0].Actions[0].Set["name"] = true },
		func(c []EditorCategory) { c[1].ID = "a" },
		func(c []EditorCategory) { c[1].Fields[0].ID = "name" },
	} {
		bad := doc()
		change(bad.Categories)
		if err := PrepareEditor(&bad); err == nil {
			t.Fatal("accepted invalid editor")
		}
	}
}

func TestEmbeddedUIContractAndLegacyBrowserAlias(t *testing.T) {
	for _, entry := range []Entry{{URL: "http://127.0.0.1:{port}/"}, {URL: "http://127.0.0.1:8080/", OpenMode: "browser"}, {URL: "https://example.com/ui", OpenMode: "embedded"}} {
		mode, err := ModuleUI("external", entry)
		if err != nil || mode != "web" {
			t.Fatalf("embedded: %s %v", mode, err)
		}
	}
	if mode, err := ModuleUI("form", Entry{URL: "http://127.0.0.1:8080"}); err != nil || mode != "form" {
		t.Fatalf("form: %s %v", mode, err)
	}
	for _, entry := range []Entry{{URL: "file:///C:/Windows/calc.exe"}, {URL: "javascript:alert(1)"}, {URL: "http://example.com"}, {URL: "https://example.com", OpenMode: "system"}} {
		if _, err := ModuleUI("web", entry); err == nil {
			t.Fatalf("unsafe browser entry accepted: %#v", entry)
		}
	}
	if _, err := ModuleUI("form", Entry{URL: "https://example.com"}); err == nil {
		t.Fatal("remote native form interface accepted")
	}
}
func TestNativeFormValidationPreventsInvalidAndReadOnlyWrites(t *testing.T) {
	numeric := FormDocument{Fields: []FormField{{ID: "count", Type: "number", ReadOnly: true}}, Values: map[string]any{"count": json.Number("1.0")}}
	if err := ValidateFormValues(numeric, map[string]any{"count": float64(1)}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFormValues(numeric, map[string]any{"count": float64(2)}); err == nil {
		t.Fatal("read-only numeric edit accepted")
	}
	var document FormDocument
	if err := json.Unmarshal([]byte(`{"schemaVersion":1,"title":"Stats","fields":[{"id":"money","label":"Money","type":"integer","min":0,"max":1000,"required":true},{"id":"mode","label":"Mode","type":"select","options":[{"label":"Normal","value":"normal"}]},{"id":"enabled","label":"Enabled","type":"boolean","required":true},{"id":"account","label":"Account","type":"text","readOnly":true}],"values":{"money":10,"mode":"normal","enabled":false,"account":"fixed"}}`), &document); err != nil {
		t.Fatal(err)
	}
	if err := ValidateForm(document); err != nil {
		t.Fatal(err)
	}
	valid := map[string]any{"money": float64(100), "mode": "normal", "enabled": false, "account": "fixed"}
	if err := ValidateFormValues(document, valid); err != nil {
		t.Fatal(err)
	}
	for _, change := range []map[string]any{{"money": float64(-1)}, {"money": 1.5}, {"money": "100"}, {"money": float64(9007199254740992)}, {"mode": "injected"}, {"enabled": "false"}, {"account": "changed"}, {"account": nil}, {"extra": "unknown"}} {
		values := map[string]any{}
		for key, value := range valid {
			values[key] = value
		}
		for key, value := range change {
			values[key] = value
		}
		if err := ValidateFormValues(document, values); err == nil {
			t.Fatalf("invalid update accepted: %#v", change)
		}
	}
	delete(valid, "account")
	if err := ValidateFormValues(document, valid); err == nil || !strings.Contains(err.Error(), "只读") {
		t.Fatal("omitting a read-only value was accepted")
	}
}

func TestConditionalChoiceProtocol(t *testing.T) {
	doc := FormDocument{SchemaVersion: 1, Title: "demo", Values: map[string]any{"show": false, "pick": `["a"]`}, Categories: []EditorCategory{
		{ID: "section", Name: "Section", Summary: []string{"pick"}, Layout: "table", Fields: []FormField{
			{ID: "show", Type: "boolean", Label: "Show"},
			{ID: "pick", Type: "text", Label: "Pick", Control: "multiselect", Options: []FormOption{{Label: "A", Value: "a"}}, VisibleWhen: &FieldCondition{Field: "show", Equals: true}},
		}},
	}}
	if e := PrepareEditor(&doc); e != nil {
		t.Fatal(e)
	}
	for _, v := range []map[string]any{{"show": false, "pick": "[]"}, {"show": true, "pick": `["a","a"]`}, {"show": true, "pick": `["z"]`}} {
		if ValidateFormValues(doc, v) == nil {
			t.Fatal("accepted invalid or hidden change", v)
		}
	}
	if e := ValidateFormValues(doc, map[string]any{"show": true, "pick": "[]"}); e != nil {
		t.Fatal(e)
	}
	doc.Fields[1].Options[0].Image = "https://example.invalid/avatar.png"
	if ValidateForm(doc) == nil {
		t.Fatal("remote image accepted")
	}
}
