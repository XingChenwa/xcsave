package cricket

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func plainFixture() []byte {
	le := binary.LittleEndian
	goalSize := 264
	playerSize := 14 + goalSize*3
	rootSize := 2 + playerSize + 8
	types := []uint32{0x11111111, 0x22222222, 0x6c99ab07, 0x3070705d}
	members := [][]member{
		{{0x4671ae97, 0, 0xffff, 2}, {careerRoot, 2, 1, 1}}, {{playerRecord, 0, 2, 1}}, {{scalarSpecs[0].Key, 0, 0xfdef, 1}, {scalarSpecs[1].Key, 4, 0xfdef, 1}, {scalarSpecs[2].Key, 8, 0xfdef, 1}, {0x14e95da8, 12, 0xfded, 1}, {goalRecord, 14, 3, 3}}, {{goalText, 0, 0xfdeb, 128}, {goalTarget, 128, 0xfded, 1}, {goalProgress, 130, 0xfded, 1}, {goalCopy, 132, 0xfded, 1}, {0x258c4bd2, 134, 0xfde8, 1}, {0x9d2bb37e, 135, 0xfde8, 1}, {0x768bda56, 136, 0xfdeb, 128}}}
	sizes := []int{rootSize, playerSize, playerSize, goalSize}
	raw := []byte{0xbc, 0xed, 0x34, 0x12, 1, 0, 4, 0}
	for i, id := range types {
		b := make([]byte, 6)
		le.PutUint32(b, id)
		le.PutUint16(b[4:], uint16(i))
		raw = append(raw, b...)
	}
	for i, fields := range members {
		header := make([]byte, 6)
		le.PutUint16(header, uint16(len(fields)))
		le.PutUint32(header[2:], uint32(sizes[i]))
		raw = append(raw, header...)
		for _, m := range fields {
			b := make([]byte, 12)
			le.PutUint32(b, m.Key)
			le.PutUint32(b[4:], m.Offset)
			le.PutUint16(b[8:], m.Kind)
			le.PutUint16(b[10:], m.Count)
			raw = append(raw, b...)
		}
	}
	body := make([]byte, rootSize)
	le.PutUint16(body, 21)
	le.PutUint32(body[2:], 25)
	le.PutUint32(body[6:], 50)
	le.PutUint32(body[10:], 600)
	le.PutUint16(body[14:], 3)
	for i, s := range []struct {
		title, group    string
		target, current uint16
	}{{"Score 350 runs", "batting", 350, 40}, {"Hit 20 fours", "batting", 20, 2}, {"Bowl 300 dot balls", "bowling", 300, 29}} {
		o := 16 + i*goalSize
		copy(body[o:], s.title)
		le.PutUint16(body[o+128:], s.target)
		le.PutUint16(body[o+130:], s.current)
		le.PutUint16(body[o+132:], s.current)
		copy(body[o+136:], "ui/textures/objectives/obj_"+s.group+".dds")
	}
	body[len(body)-1] = 0x92
	return append(raw, body...)
}
func fixture() []byte {
	b, e := compress(plainFixture())
	if e != nil {
		panic(e)
	}
	return b
}
func sequence(t *testing.T, d *document) map[string]editorhost.Mutation {
	t.Helper()
	draft := map[string]editorhost.Mutation{}
	for _, a := range []struct {
		row, action string
		v           map[string]any
	}{{"r0", "editTarget", map[string]any{"value": 50.0}}, {"r0", "edit", map[string]any{"value": 49.0}}, {"battingAP", "editScalar", map[string]any{"value": 199.0}}, {"bowlingAP", "editScalar", map[string]any{"value": 200.0}}, {"fieldingAP", "editScalar", map[string]any{"value": 100.0}}, {"bulk:goals:batting", "batting", map[string]any{}}} {
		var e error
		draft, e = d.Plan(draft, a.row, editorhost.Mutation{a.action, a.v})
		if e != nil {
			t.Fatal(a.row, e)
		}
		if _, e = d.Updated(draft); e != nil {
			t.Fatal(e)
		}
	}
	return draft
}
func TestFixedWidthEditsAndReferencePayload(t *testing.T) {
	source := fixture()
	d, e := Parse(source)
	if e != nil {
		t.Fatal(e)
	}
	draft := sequence(t, d)
	out, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	a := out.(*document)
	if a.values["target0"] != 50 || a.values["goal0"] != 49 || a.values["goal1"] != 19 || a.values["battingAP"] != 199 || !bytes.Equal(source, d.source) || a.raw[len(a.raw)-1] != 0x92 {
		t.Fatal(a.values)
	}
	for _, g := range a.goals {
		if binary.LittleEndian.Uint16(a.raw[g.Offsets[0]:]) != binary.LittleEndian.Uint16(a.raw[g.Offsets[1]:]) {
			t.Fatal("mirrored progress diverged")
		}
	}
	if a.goals[0].Original != "Score 50 runs" {
		t.Fatal(a.goals[0])
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), source, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), a.source, 0600)
		os.WriteFile(filepath.Join(dir, "native-plain.bin"), a.raw, 0600)
	}
}
func TestMalformedSchemasCompressionAndBounds(t *testing.T) {
	for _, o := range []int{0, 6, 8 + 4, 8 + 4*6 + 2} {
		b := plainFixture()
		b[o] ^= 255
		source, _ := compress(b)
		if _, e := Parse(source); e == nil {
			t.Fatal(fmt.Sprintf("accepted corruption %x", o))
		}
	}
	source := fixture()
	if _, e := Parse(append(source, 1)); e == nil {
		t.Fatal("trailing compressed bytes")
	}
	for _, n := range []int{0, 4, 8, len(source) - 1} {
		if _, e := Parse(source[:n]); e == nil {
			t.Fatal(n)
		}
	}
	d, _ := Parse(fixture())
	for _, a := range []struct {
		row, action string
		v           any
	}{{"r0", "edit", 350.0}, {"r0", "editTarget", 40.0}, {"r0", "editTarget", 351.0}, {"battingAP", "editScalar", 201.0}, {"fieldingAP", "editScalar", 600.5}} {
		if _, e := d.Plan(map[string]editorhost.Mutation{}, a.row, editorhost.Mutation{a.action, map[string]any{"value": a.v}}); e == nil {
			t.Fatal(a)
		}
	}
	raw := plainFixture()
	g := d.goals[0]
	raw[g.Offsets[1]] ^= 1
	bad, _ := compress(raw)
	closed, e := Parse(bad)
	if e != nil {
		t.Fatal(e)
	}
	if closed.goals[0].Writable {
		t.Fatal("mismatched progress made writable")
	}
}
func TestWorkspaceTargetProgressUndoAndSave(t *testing.T) {
	s := Spec()
	c, file := hosttest.Setup(t, s, fixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "goals", "offset": 0, "limit": 3}, "rowId": "r0", "actionId": "editTarget", "values": map[string]any{"value": 50.0}}
	r := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	p["actionId"] = "edit"
	p["values"] = map[string]any{"value": 49.0}
	r = hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	p["operation"] = "undo"
	r = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	p["revision"] = r["revision"]
	p["operation"] = "redo"
	r = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	p["revision"] = r["revision"]
	hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	raw, _ := os.ReadFile(file)
	d, e := Parse(raw)
	if e != nil || d.values["goal0"] != 49 || d.values["target0"] != 50 {
		t.Fatal(e)
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	old, _ := os.ReadFile(backups[0])
	if !bytes.Equal(old, fixture()) {
		t.Fatal("backup differs")
	}
}
