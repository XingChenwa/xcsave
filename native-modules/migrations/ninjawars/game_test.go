package ninjawars

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func fixture() []byte {
	b := make([]byte, Size)
	le := binary.LittleEndian
	le.PutUint32(b[4:], usedEnd)
	le.PutUint32(b[8:], 10)
	b[0x400] = 0x92
	for _, g := range []gem{{0, 1}, {0, 2}, {1, 1}} {
		le.PutUint16(b[stockOffset(g):], 2)
	}
	for i := 0; i < 15; i++ {
		o := 0xf58 + boardSize*(i-10)
		if i < 10 {
			o = boardOffset(i)
		}
		for j := 0; j < 25; j++ {
			le.PutUint16(b[o+j*16:], 0xffff)
			le.PutUint16(b[o+j*16+2:], 1)
		}
		if i < 10 {
			le.PutUint16(b[o:], 0)
			le.PutUint16(b[o+16:], 1)
		}
	}
	return b
}
func sequence(t *testing.T, d *document) map[string]editorhost.Mutation {
	t.Helper()
	draft := map[string]editorhost.Mutation{}
	for _, a := range []struct {
		row string
		m   editorhost.Mutation
	}{{"gem00-2", editorhost.Mutation{"stockCount", map[string]any{"count": float64(7)}}}, {"board01-slot1", editorhost.Mutation{"equipLevel", map[string]any{"rank": "level2"}}}, {"board01-slot1", editorhost.Mutation{"swap", map[string]any{"destination": "slot2"}}}} {
		var e error
		draft, e = d.Plan(draft, a.row, a.m)
		if e != nil {
			t.Fatal(e)
		}
	}
	return draft
}
func TestCompoundBoardEditsAndParity(t *testing.T) {
	raw := fixture()
	d, e := Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	draft := sequence(t, d)
	updated, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	after := updated.(*document)
	if after.boards[0][0] != (gem{1, 1}) || after.boards[0][1] != (gem{0, 2}) || after.stock[gem{0, 2}] != 7 {
		t.Fatal(after.boards[0])
	}
	if !bytes.Equal(raw, d.Bytes()) || after.raw[0x400] != 0x92 {
		t.Fatal("original or opaque bytes changed")
	}
	for i := 1; i < 10; i++ {
		if after.boards[i] != d.boards[i] {
			t.Fatal("other character edited")
		}
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), raw, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), after.Bytes(), 0600)
	}
}
func TestRejectedBoardAndInventoryChanges(t *testing.T) {
	d, _ := Parse(fixture())
	for _, key := range []string{"gem49-10", "gem0-1junk", "gem00-1"} {
		if _, e := d.Plan(map[string]editorhost.Mutation{}, key, editorhost.Mutation{"stockCount", map[string]any{"count": float64(1)}}); e == nil {
			t.Fatal(key)
		}
	}
	for _, a := range []editorhost.Mutation{{"swap", map[string]any{"destination": "slot3"}}, {"equipLevel", map[string]any{"rank": "level10"}}, {"swap", map[string]any{"destination": "slot999999"}}} {
		if _, e := d.Plan(map[string]editorhost.Mutation{}, "board01-slot1", a); e == nil {
			t.Fatal(a)
		}
	}
	b := d.boards[0]
	b[2] = gem{0, 1}
	if _, e := d.Updated(map[string]editorhost.Mutation{"board01": {"board", map[string]any{"gems": b}}}); e == nil {
		t.Fatal("empty slot filled")
	}
	for _, offset := range []int{0, 4, 8, usedEnd, boardOffset(0) + 4, stockOffset(gem{0, 11})} {
		b := fixture()
		b[offset] ^= 1
		if _, e := Parse(b); e == nil {
			t.Fatalf("accepted corruption %x", offset)
		}
	}
}
func TestHTTPCompoundActionsUndoSave(t *testing.T) {
	s := Spec()
	c, file := hosttest.Setup(t, s, fixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "board01", "offset": 0, "limit": 25}, "rowId": "board01-slot1", "actionId": "equipLevel", "values": map[string]any{"rank": "level2"}}
	res := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = res["revision"]
	p["actionId"] = "swap"
	p["values"] = map[string]any{"destination": "slot2"}
	res = hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = res["revision"]
	p["operation"] = "undo"
	res = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	page := hosttest.Call(t, h, "/xcsave/editor/page?categoryId=board01&limit=2", nil, 200)
	if page["rows"].([]any)[0].(map[string]any)["description"] != "灵珠 00 · Lv.2" {
		t.Fatal(page)
	}
	p["revision"] = res["revision"]
	p["operation"] = "redo"
	res = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	p["revision"] = res["revision"]
	hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	b, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	d, e := Parse(b)
	if e != nil || d.boards[0][0] != (gem{1, 1}) || d.boards[0][1] != (gem{0, 2}) {
		t.Fatal(e)
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	original, _ := os.ReadFile(backups[0])
	if !bytes.Equal(original, fixture()) {
		t.Fatal("backup differs")
	}
}

func TestSavedInventoryBecomesNewMinimum(t *testing.T) {
	s := Spec()
	c, _ := hosttest.Setup(t, s, fixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "stock", "offset": 0, "limit": 10}, "rowId": "gem00-2", "actionId": "stockCount", "values": map[string]any{"count": 7.0}}
	r := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	r = hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	p["revision"] = r["revision"]
	p["values"] = map[string]any{"count": 6.0}
	hosttest.Call(t, h, "/xcsave/editor/action", p, 400)
}
