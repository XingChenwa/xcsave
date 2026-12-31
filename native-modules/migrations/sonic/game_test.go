package sonic

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func sonicFixture() []byte {
	b := make([]byte, SonicSize)
	copy(b, []byte{'S', 'G', 'D', '1', 0x70, 0xa5, 0, 0, 0x80, 1, 0, 0, 0xb4, 1, 0, 0})
	le := binary.LittleEndian
	d := &document{}
	for slot := 0; slot < 3; slot++ {
		base := slot * slotStep
		le.PutUint32(b[base+0x20:], 17)
		if slot == 2 {
			continue
		}
		le.PutUint16(b[base+0x28:], 2026)
		le.PutUint16(b[base+0x2a:], 12)
		copy(b[base+0x2c:], []byte{30, 12, 34, 56})
		for _, i := range d.indices("all") {
			o := base + 0x284 + 0x120*i
			le.PutUint32(b[o+4:], uint32(1234+i))
			time := float32(12.5)
			if i == 27 {
				time = 0
			}
			le.PutUint32(b[o+8:], math.Float32bits(time))
			le.PutUint32(b[o+0x14:], 2)
		}
	}
	b[SonicSize-4] = 0x92
	return b
}
func shadowFixture() []byte {
	b := make([]byte, ShadowSize)
	copy(b, []byte{'E', 'V', 'A', 'S', 0x85, 1})
	b[7] = 2
	b[0x18] = 1
	le := binary.LittleEndian
	for n := 0; n < 50; n++ {
		o := 0xe0 + 0x44*n
		le.PutUint32(b[o+4:], 12345)
		le.PutUint32(b[o+8:], 23456)
		le.PutUint32(b[o+0x14:], 2222)
		b[o+0x2c] = 4
		b[o+0x2d] = 4
	}
	le.PutUint16(b[0x80:], 20)
	b[0x8d] = 2
	b[0x8e] = 3
	b[0x8f] = 1
	b[0x87] = 7
	b[ShadowSize-4] = 0x92
	return b
}
func TestSonicAndShadowByteParityFixtures(t *testing.T) {
	for _, campaign := range []string{"sonic", "shadow"} {
		t.Run(campaign, func(t *testing.T) {
			raw := sonicFixture()
			changes := map[string]editorhost.Mutation{"s1-r0": {"grade", map[string]any{"value": "S"}}, "s1-r28": {"grade", map[string]any{"value": "D"}}}
			if campaign == "shadow" {
				raw = shadowFixture()
				changes = map[string]editorhost.Mutation{"s2-r2": {"grade", map[string]any{"value": "S"}}, "s2-r40": {"grade", map[string]any{"value": "B"}}, "s2-item:numRings": {"quantity", map[string]any{"value": 50.0}}, "s2-item:numTreasureChestGear.0": {"quantity", map[string]any{"value": 15.0}}, "s2-item:numTreasureChestGear.2": {"quantity", map[string]any{"value": 8.0}}}
			}
			d, e := Parse(raw)
			if e != nil {
				t.Fatal(e)
			}
			out, e := d.Updated(changes)
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(d.raw, raw) || out.Bytes()[len(raw)-4] != 0x92 {
				t.Fatal("source or opaque bytes changed")
			}
			want := bytes.Clone(raw)
			if campaign == "sonic" {
				binary.LittleEndian.PutUint32(want[0x284+0x14:], 4)
				binary.LittleEndian.PutUint32(want[0x284+0x120*28+0x14:], 0)
			} else {
				want[0xe0+0x44+0x2c] = 0
				want[0xe0+0x44*20+0x2c] = 2
				binary.LittleEndian.PutUint16(want[0x80:], 50)
				want[0x8d] = 15
				want[0x8f] = 8
			}
			if !bytes.Equal(want, out.Bytes()) {
				t.Fatal("nonselected bytes modified")
			}
			if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
				dir = filepath.Join(dir, campaign)
				os.MkdirAll(dir, 0700)
				os.WriteFile(filepath.Join(dir, "input.bin"), raw, 0600)
				os.WriteFile(filepath.Join(dir, "native.bin"), out.Bytes(), 0600)
			}
		})
	}
}
func TestUnclearedInactiveAndLowerKeysRejected(t *testing.T) {
	d, _ := Parse(sonicFixture())
	for _, k := range []string{"s1-r27", "s3-r0", "s1-r19", "s1-r0junk"} {
		if _, e := d.Updated(map[string]editorhost.Mutation{k: {"grade", map[string]any{"value": "S"}}}); e == nil {
			t.Fatal(k)
		}
	}
	shadow, _ := Parse(shadowFixture())
	for _, v := range []any{1.0, 33.0, 2.5, "5", true} {
		if _, e := shadow.Updated(map[string]editorhost.Mutation{"s2-item:numTreasureChestGear.0": {"quantity", map[string]any{"value": v}}}); e == nil {
			t.Fatal(v)
		}
	}
	if e := Spec().ValidateSlot("game0", shadow.raw); e == nil {
		t.Fatal("wrong SFO slot accepted")
	}
	for _, offset := range []int{0, 7, 0x18, 0xe0 + 0x2c} {
		b := shadowFixture()
		b[offset] = 255
		if _, e := Parse(b); e == nil {
			t.Fatal(offset)
		}
	}
}
func TestPresetsNearAndOneDraftSlot(t *testing.T) {
	d, _ := Parse(sonicFixture())
	draft, e := d.Plan(map[string]editorhost.Mutation{}, "bulk:s1-near:overview", editorhost.Mutation{"near", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	after, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	a := after.(*document)
	if a.record(0, 0).Grade != 4 || a.record(0, 17).Grade != 2 || a.record(1, 0).Grade != 2 {
		t.Fatal("near preset did not preserve final act/other slot")
	}
	if _, e = d.Plan(draft, "s2-r0", editorhost.Mutation{"grade", map[string]any{"value": "S"}}); e == nil {
		t.Fatal("second slot draft accepted")
	}
	s, _ := Parse(shadowFixture())
	draft, e = s.Plan(map[string]editorhost.Mutation{}, "bulk:s2-boxes:inventory", editorhost.Mutation{"boxes", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	after, e = s.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	a = after.(*document)
	if a.item(0) != 20 || a.item(1) != 32 || a.item(2) != 54 || a.item(3) != 10 {
		t.Fatal("key preset scope")
	}
}
func TestShadowSaveRebasesMinimumAndWrongContainer(t *testing.T) {
	s := Spec()
	s.Directory = "game1"
	s.Filename = "gamedata"
	c, file := hosttest.Setup(t, s, shadowFixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "s2-inventory", "offset": 0, "limit": 10}, "rowId": "s2-item:numTreasureChestGear.0", "actionId": "quantity", "values": map[string]any{"value": 15.0}}
	r := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	r = hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	p["revision"] = r["revision"]
	p["values"] = map[string]any{"value": 14.0}
	hosttest.Call(t, h, "/xcsave/editor/action", p, 400)
	raw, _ := os.ReadFile(file)
	if raw[0x8d] != 15 {
		t.Fatal("saved value changed")
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	s.Directory = "game0"
	cfg, _ := hosttest.Setup(t, s, shadowFixture())
	bad := editorhost.New(s, cfg, "secret")
	catalog := hosttest.Call(t, bad, "/xcsave/editor", nil, 200)
	cats := catalog["categories"].([]any)
	if len(cats) != 1 || cats[0].(map[string]any)["id"] != "diagnostics" {
		t.Fatal(catalog)
	}
}

func TestRatingFiltersAndActionPageBoundary(t *testing.T) {
	s := Spec()
	c, _ := hosttest.Setup(t, s, sonicFixture())
	h := editorhost.New(s, c, "secret")
	page := hosttest.Call(t, h, "/xcsave/editor/page?categoryId=s1-challenge&filter=uncleared&limit=100", nil, 200)
	if page["total"] != float64(1) || page["rows"].([]any)[0].(map[string]any)["id"] != "s1-r27" {
		t.Fatal(page)
	}
	rev := page["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "s1-challenge", "offset": 0, "limit": 100, "filter": "uncleared"}, "rowId": "s1-r28", "actionId": "grade", "values": map[string]any{"value": "S"}}
	hosttest.Call(t, h, "/xcsave/editor/action", p, 400)
}
