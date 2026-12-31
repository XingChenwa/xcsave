package modulehub

import "testing"

func TestPagedEditorValidatesPerPageInsteadOfEntireDataSet(t *testing.T) {
	doc := FormDocument{SchemaVersion: 2, Title: "Large editor", State: &EditorState{Revision: "1"}, Categories: []EditorCategory{{ID: "stats", Name: "统计"}}}
	if err := PrepareEditor(&doc); err != nil {
		t.Fatal(err)
	}
	q := EditorQuery{CategoryID: "stats", Offset: 23720, Limit: 40}
	p := EditorPage{CategoryID: q.CategoryID, Offset: q.Offset, Limit: 40, Total: 23760, State: EditorState{Revision: "1"}, Rows: []EditorRow{{ID: "last", Title: "最后一页", Actions: []EditorCommand{{ID: "unlock", Label: "解锁全部", Mutates: true}}}}}
	if err := ValidateEditorPage(p, q); err != nil {
		t.Fatal(err)
	}
	p.Rows[0].Actions[0].Fields = []EditorParameter{{FormField: FormField{ID: "file", Label: "文件", Type: "text", Required: true}, Picker: "file"}, {FormField: FormField{ID: "model", Label: "车型", Type: "select"}, Picker: "catalog"}}
	if err := ValidateEditorPage(p, q); err != nil {
		t.Fatal(err)
	}
	a, err := FindEditorCommand(p, "last", "unlock")
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidateEditorArguments(a, map[string]any{"file": "chosen.json", "model": "1234"}); err != nil {
		t.Fatal(err)
	}
	for _, values := range []map[string]any{{"file": "chosen.json"}, {"file": "chosen.json", "model": "1234", "forged": true}, {"file": 7, "model": "1"}} {
		if ValidateEditorArguments(a, values) == nil {
			t.Fatal("accepted bad arguments", values)
		}
	}
	if _, err = FindEditorCommand(p, "forged", "unlock"); err == nil {
		t.Fatal("forged row accepted")
	}
	q.Params = map[string]string{"_unpaged": "1"}
	if ValidateEditorQuery(q) == nil {
		t.Fatal("unbounded query accepted")
	}
	q.Params = map[string]string{"offset": "0"}
	if ValidateEditorQuery(q) == nil {
		t.Fatal("reserved parameter accepted")
	}
}
