package berserk

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func fixture() []byte {
	b := make([]byte, Size)
	b[4] = 2
	b[0x18] = 0x70
	le := binary.LittleEndian
	for _, c := range characters() {
		base := 0x90 + c.Index*0x180
		b[base+2] = byte(c.Index)
		b[base+0x6f] = 98
		le.PutUint32(b[base+0x60:], 3000000)
		for _, o := range []int{0x64, 0x66, 0x68, 0x6a} {
			le.PutUint16(b[base+o:], 100)
		}
		copy(b[base+13:], []byte{255, 255, 255})
	}
	b[0x90+0x6f] = 49
	le.PutUint32(b[0x90+0x60:], 12345)
	for base := 0x1d10; base < 0x3610; base += 0x20 {
		le.PutUint16(b[base:], 0xffff)
	}
	for i, id := range []uint16{0, 85, 1} {
		base := 0x1d10 + i*0x20
		le.PutUint16(b[base:], id)
		b[base+9] = 1
		copy(b[base+16:], []byte{0, 0xc9, 0xc9, 0xc9})
		b[base+20] = 2
	}
	b[0x1090] = 9
	for i := 0; i < 3; i++ {
		le.PutUint16(b[0x1090+10+i*2:], uint16(250+50*i))
	}
	copy(b[0x90+13:], []byte{1, 0, 255})
	b[Size-4] = 0x92
	return b
}
func sequence(t *testing.T, d *document) map[string]editorhost.Mutation {
	t.Helper()
	draft := map[string]editorhost.Mutation{}
	for _, a := range []struct {
		row, action string
		values      map[string]any
	}{
		{"gold", "edit", map[string]any{"value": 98765432.0}},
		{"character0", "nearLevel", map[string]any{}},
		{"character1", "edit", map[string]any{"vitality": 7000.0, "attack": 500.0, "defense": 600.0, "technique": 700.0}},
		{"accessory001", "edit", map[string]any{"attack": 77.0, "technique": 88.0, "defense": 99.0, "skill1": 70.0}},
		{"loadout0", "edit", map[string]any{"horse": "0", "accessory1": "0", "accessory2": "1", "accessory3": "255"}},
		{"horse01", "edit", map[string]any{"charge": 900.0, "speed": 800.0, "stamina": 700.0}},
		{"material01", "edit", map[string]any{"quantity": 95.0}},
		{"character1.attack", "edit", map[string]any{"attack": 900.0}},
	} {
		var e error
		draft, e = d.Plan(draft, a.row, editorhost.Mutation{Action: a.action, Values: a.values})
		if e != nil {
			t.Fatal(a.row, e)
		}
		if _, e = d.Updated(draft); e != nil {
			t.Fatal(e)
		}
	}
	return draft
}
func TestAllDictionaryGroupsAndByteParity(t *testing.T) {
	b := fixture()
	d, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	if len(d.rows) != 56 {
		t.Fatalf("rows=%d", len(d.rows))
	}
	draft := sequence(t, d)
	out, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	raw := out.Bytes()
	if raw[Size-4] != 0x92 || !bytes.Equal(b, d.raw) {
		t.Fatal("input or opaque bytes modified")
	}
	if binary.LittleEndian.Uint32(raw[0x90+0x60:]) != nearCap || binary.LittleEndian.Uint16(raw[0x90+0x180+0x66:]) != 900 || !bytes.Equal(raw[0x90+13:0x90+16], []byte{0, 1, 255}) {
		t.Fatal("compound changes lost")
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), b, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), raw, 0600)
		fields := []map[string]any{}
		for _, r := range d.rows {
			for _, f := range r.Fields {
				opts := []any{}
				for _, o := range f.Options {
					opts = append(opts, []any{o.Value, o.Label})
				}
				fields = append(fields, map[string]any{"row": r.Key, "key": f.Key, "offset": f.Offset, "value": f.Value, "min": f.Minimum, "max": f.Maximum, "writable": f.Writable, "options": opts})
			}
		}
		meta, _ := json.MarshalIndent(fields, "", "  ")
		os.WriteFile(filepath.Join(dir, "native-fields.json"), meta, 0600)
	}
}
func TestReadOnlyUnownedAndDuplicateEquipmentRejected(t *testing.T) {
	d, e := Parse(fixture())
	if e != nil {
		t.Fatal(e)
	}
	for _, a := range []struct {
		row    string
		values map[string]any
	}{
		{"character0", map[string]any{"xp": 2999998.0, "attack": 900.0}},
		{"loadout0", map[string]any{"horse": "0", "accessory1": "0", "accessory2": "0", "accessory3": "255"}},
		{"horse02", map[string]any{"charge": 900.0, "speed": 800.0, "stamina": 700.0}},
		{"loadout1", map[string]any{"horse": "0", "accessory1": "1", "accessory2": "255", "accessory3": "255"}},
		{"gold", map[string]any{"value": 1.5}},
	} {
		draft, e := d.Plan(map[string]editorhost.Mutation{}, a.row, editorhost.Mutation{"edit", a.values})
		if e == nil {
			_, e = d.Updated(draft)
		}
		if e == nil {
			t.Fatal(a)
		}
	}
	// An unchanged invalid old loadout remains read-only and must not block currency edits.
	b := fixture()
	copy(b[0x90+13:], []byte{0, 0, 255})
	old, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	p, e := old.Plan(map[string]editorhost.Mutation{}, "gold", editorhost.Mutation{"edit", map[string]any{"value": 15.0}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = old.Updated(p); e != nil {
		t.Fatal(e)
	}
	for _, o := range []int{4, 0x18, 0x90 + 2, 0x90 + 0x6f, 0x1d10 + 9} {
		b := fixture()
		b[o] ^= 255
		if _, e := Parse(b); e == nil {
			t.Fatalf("malformed %x accepted", o)
		}
	}
}
func TestPresetsKeepTypesLoadoutsAndOpaqueBytes(t *testing.T) {
	d, _ := Parse(fixture())
	draft, e := d.Plan(map[string]editorhost.Mutation{}, "preset.overview.prepare", editorhost.Mutation{"prepare", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	out, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	raw := out.Bytes()
	if binary.LittleEndian.Uint32(raw[0x3774:]) != 99999999 || raw[0x3690] != 99 || raw[0x1d10+20] != 99 || !bytes.Equal(raw[0x90+12:0x90+16], d.raw[0x90+12:0x90+16]) || raw[Size-4] != 0x92 {
		t.Fatal("preset scope mismatch")
	}
}
func TestWorkspaceDraftDictionaryAndSave(t *testing.T) {
	s := Spec()
	c, file := hosttest.Setup(t, s, fixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "characters", "offset": 0, "limit": 8}, "rowId": "character0", "actionId": "nearLevel", "values": map[string]any{}}
	r := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	p["operation"] = "undo"
	r = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	if r["dirty"] != false {
		t.Fatal(r)
	}
	p["revision"] = r["revision"]
	p["operation"] = "redo"
	r = hosttest.Call(t, h, "/xcsave/editor/history", p, 200)
	p["revision"] = r["revision"]
	hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	raw, _ := os.ReadFile(file)
	if binary.LittleEndian.Uint32(raw[0x90+0x60:]) != nearCap {
		t.Fatal("xp not persisted")
	}
	page := hosttest.Call(t, h, "/xcsave/editor/page?categoryId=characters&limit=1", nil, 200)
	if len(page["rows"].([]any)[0].(map[string]any)["actions"].([]any)) != 0 {
		t.Fatal("saved experience did not become the new baseline")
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
