package blades

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func floating(v float32) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, math.Float32bits(v))
	return b
}
func extend(n int) []byte {
	b := []byte{}
	for n >= 255 {
		b = append(b, 255)
		n -= 255
	}
	return append(b, byte(n))
}
func fixture() []byte {
	prefix := concat([]byte{15, 0, 0, 0}, []byte("Blades savegame"), []byte{8, 0, 0, 0}, []byte("AutoSave"), []byte{14, 0, 0, 0}, []byte("Blades Of Fire"), tagged("Values"), []byte{1, 2, 1}, tagged("Health"), []byte{5}, floating(100), []byte{2}, tagged("GemsInventory"), []byte{1, 2, 1}, tagged("StaminaGems"), []byte{5}, floating(2), tagged("HealthGems"), []byte{5}, floating(2), []byte{2}, tagged("GoodsInventory"), []byte{1, 2, 1})
	for i, k := range []string{"Wood", "Iron", "Coal", "Ingredient_001", "Unmapped"} {
		prefix = concat(prefix, tagged(k), []byte{1, 2, 1}, tagged("IsKnown"), []byte{7, 1}, tagged("Amount"), []byte{5}, floating(float32(123+111*i)), []byte{2})
	}
	prefix = append(prefix, 2, 0x92)
	match := plainSize - len(prefix) - 8
	block := []byte{0xff}
	block = append(block, extend(len(prefix)-15)...)
	block = append(block, prefix...)
	block = append(block, 1, 0)
	block = append(block, extend(match-4-15)...)
	block = append(block, 0x80, 0, 0, 0, 0, 0, 0, 0, 0)
	raw := make([]byte, Size)
	copy(raw, "0002")
	binary.LittleEndian.PutUint32(raw[4:], uint32(len(block)))
	copy(raw[8:], block)
	raw[Size-5] = 0xa7
	return raw
}
func TestTrackedCompressionEditingAndByteParity(t *testing.T) {
	raw := fixture()
	d, e := Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(d.fields) != 6 {
		t.Fatal(d.fields)
	}
	changes := map[string]editorhost.Mutation{}
	for k, v := range map[string]float64{"health": 9999, "gems": 80, "Wood": 4321, "Iron": 1111, "Coal": 9999, "Ingredient_001": 5678} {
		changes[k] = editorhost.Mutation{"set", map[string]any{"value": v}}
	}
	after, e := d.Updated(changes)
	if e != nil {
		t.Fatal(e)
	}
	out := after.(*document)
	if !bytes.Equal(raw, d.raw) || out.raw[Size-5] != 0xa7 || !bytes.Equal(raw[d.blockEnd:], out.raw[d.blockEnd:]) {
		t.Fatal("source or untouched frame changed")
	}
	for k, m := range changes {
		if out.fields[k].Value != int(m.Values["value"].(float64)) {
			t.Fatal(k)
		}
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), raw, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), out.raw, 0600)
		f := map[string]map[string]int{}
		for k, v := range d.fields {
			f[k] = map[string]int{"value": v.Value, "min": v.Minimum, "max": v.Maximum}
		}
		b, _ := json.Marshal(f)
		os.WriteFile(filepath.Join(dir, "native-fields.json"), b, 0600)
	}
}
func TestLZ4MalformedBounds(t *testing.T) {
	for _, b := range [][]byte{nil, {0xff}, {0xf0, 255}, {0x10, 4, 0}, {0x10, 4, 0, 0}, {0x10, 4, 1, 0}, {0x50, 1, 2, 3, 4, 5}, {0x20, 1, 2, 3, 0}} {
		if _, _, e := decode(b, 16, true); e == nil {
			t.Fatal(b)
		}
	}
	b := []byte{0x15, 'A', 1, 0, 0x50, 'B', 'C', 'D', 'E', 'F'}
	data, origins, e := decode(b, 15, true)
	if e != nil || string(data) != "AAAAAAAAAABCDEF" || origins[9] != 1 {
		t.Fatal(string(data), origins, e)
	}
}
func TestUnsupportedAndOutOfRangeRejected(t *testing.T) {
	for _, o := range []int{0, 4, 8} {
		b := fixture()
		b[o] ^= 0xff
		if _, e := Parse(b); e == nil {
			t.Fatal(o)
		}
	}
	d, _ := Parse(fixture())
	for _, v := range []any{-1.0, 10000.0, 1.5, true, "5"} {
		if _, e := d.Updated(map[string]editorhost.Mutation{"health": {"set", map[string]any{"value": v}}}); e == nil {
			t.Fatal(v)
		}
	}
	if _, e := d.Updated(map[string]editorhost.Mutation{"Unmapped": {"set", map[string]any{"value": 1.0}}}); e == nil {
		t.Fatal("unknown field edited")
	}
}

func TestSharedLiteralsRestrictIndependentWrites(t *testing.T) {
	d, err := Parse(fixture())
	if err != nil {
		t.Fatal(err)
	}
	f := d.fields["health"]
	uses := make([]uint32, len(d.block))
	for _, origin := range d.sources {
		uses[origin]++
	}
	// A second unrelated record uses all four bytes of this float.
	for _, origin := range d.sources[f.Offsets[0] : f.Offsets[0]+4] {
		uses[origin]++
	}
	delete(d.fields, "health")
	d.add(uses, "health", f.Group, f.Title, f.Detail, f.Offsets, 1, 9999)
	if _, ok := d.fields["health"]; ok {
		t.Fatal("aliased field offered an independent write")
	}
}
func TestPS5WorkspaceSaveAndReopen(t *testing.T) {
	s := Spec()
	c, file := hosttest.Setup(t, s, fixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "growth", "offset": 0, "limit": 5}, "rowId": "gems", "actionId": "set", "values": map[string]any{"value": 80.0}}
	result := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = result["revision"]
	hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	b, _ := os.ReadFile(file)
	d, e := Parse(b)
	if e != nil || d.fields["gems"].Value != 80 {
		t.Fatal(e)
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	b, _ = os.ReadFile(backups[0])
	if !bytes.Equal(b, fixture()) {
		t.Fatal("backup differs")
	}
	fresh := editorhost.New(s, c, "secret")
	hosttest.Call(t, fresh, "/xcsave/editor/page?categoryId=growth&limit=5", nil, 200)
}
