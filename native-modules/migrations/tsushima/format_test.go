package tsushima

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func fixture(version uint32) []byte {
	b := make([]byte, Size)
	le := binary.LittleEndian
	le.PutUint32(b, magic)
	le.PutUint32(b[4:], 12000)
	le.PutUint32(b[12:], version)
	tail := []string{"Supplies", "Hide", "Flowers", "TestItem", "SurvivalCurrency", "NGPFlowers"}
	names := []string{"ArrowNormal"}
	for _, k := range cat.AmmoOrder {
		if k != "ArrowNormal" {
			names = append(names, k)
		}
	}
	for _, k := range cat.ResourceOrder {
		skip := false
		for _, t := range tail {
			skip = skip || k == t
		}
		if !skip {
			names = append(names, k)
		}
	}
	for i := 0; len(names) < 42; i++ {
		names = append(names, fmt.Sprintf("Unknown%02d", i))
	}
	names = append(names, tail...)
	o := 64
	copy(b[o:], pack32(48))
	o += 4
	words := 3
	if version == 47 {
		words = 5
	}
	for _, k := range names {
		copy(b[o:], pack32(uint32(len(k))))
		o += 4
		copy(b[o:], k)
		o += len(k)
		qty := uint32(50)
		if _, ok := cat.Ammo[k]; ok {
			qty = 2
		}
		v := []uint32{1, qty, qty, 0x12, 0x34}
		copy(b[o:], pack32(v[:words]...))
		o += 4 * words
	}
	b[o] = 255
	b[4000] = 0x92
	g, first, final, artifact := uint16(0x1fe8), uint16(0x269), uint16(0x1de), uint16(0x277)
	if version == 47 {
		g, first, final, artifact = 0x2873, 0x301, 0x2a1, 0x30f
	}
	starts := map[string]int{"banners": 5000, "artifacts": 6205, "records": 7000, "crickets": 7600}
	for _, raw := range cat.Groups {
		var a []json.RawMessage
		json.Unmarshal(raw, &a)
		var key string
		var count int
		var group, id uint16
		json.Unmarshal(a[0], &key)
		json.Unmarshal(a[2], &count)
		j := 3
		if version == 47 {
			j = 5
		}
		json.Unmarshal(a[j], &group)
		json.Unmarshal(a[j+1], &id)
		start := starts[key]
		for i := 0; i < count; i++ {
			copy(b[start+i*13:], concat(pack8(3), pack16(group, group+1, id+uint16(i))))
			b[start+i*13+7] = 1
		}
		copy(b[start+count*13:], concat(pack8(2), pack16(group)))
	}
	for i := 0; i < 15; i++ {
		group, id := g, first+uint16(i)
		if i == 14 {
			group, id = g+2, final
		}
		copy(b[6040+i*11:], concat(pack8(2), pack16(group, id)))
		b[6040+i*11+5] = 1
	}
	copy(b[6205:], concat(pack8(3), pack16(g+2, g+3, artifact)))
	ids := []uint32{}
	for n := uint32(0x53); n < 0x76; n++ {
		ids = append(ids, n)
	}
	ids = append(ids, cat.GearIds...)
	for i, group := range cat.GearGroups {
		delta, idDelta := uint32(0), uint32(0)
		if version == 47 {
			delta, idDelta = 0x7e6, 0x3b
			if i >= 53 {
				delta++
			}
		}
		copy(b[8000+i*11:], concat(pack8(2), pack16(uint16(0x1f00+group+delta), uint16(ids[i]+idDelta))))
		b[8000+i*11+5] = 1
	}
	index := 0
	for _, raw := range cat.Gear {
		var a []json.RawMessage
		json.Unmarshal(raw, &a)
		var tiers int
		json.Unmarshal(a[3], &tiers)
		if index == 32 {
			index += 3
		}
		b[8000+index*11+5] = 2
		index += tiers
	}
	if version == 10 {
		for i := range cat.Vanity {
			copy(b[9000+i*11:], concat(pack8(2), pack16(0x1fe6, 0x1b0+uint16(i))))
			b[9000+i*11+5] = 1
		}
		copy(b[9000+len(cat.Vanity)*11:], concat(pack8(2), pack16(0x1fe6, 0x1b0+uint16(len(cat.Vanity)))))
		for i := 0; i < 136; i++ {
			copy(b[10000+i*9:], concat(pack8(1), pack16(0x888+uint16(i))))
			b[10000+i*9+3] = 1
		}
		copy(b[10000+136*9:], []byte{2, 0x89, 0x20, 0x10, 9})
	}
	b[11999] = 0x92
	le.PutUint32(b[8:], checksum(b, 12000, version))
	return b
}
func mutations(version uint32) map[string]editorhost.Mutation {
	values := map[string]uint32{"Supplies": 12345, "Flowers": 100, "records.01": 2, "artifacts.02": 2, "gear.TravelerAttire": 2}
	if version == 47 {
		values["ArrowNormal"] = 8
	} else {
		values["vanity.PatchworkStrawHat"] = 2
		values["travel.001"] = 2
	}
	out := map[string]editorhost.Mutation{}
	for k, v := range values {
		out[k] = editorhost.Mutation{"value", map[string]any{"value": v}}
	}
	return out
}
func TestBothStoryLayoutsAndByteParity(t *testing.T) {
	for _, version := range []uint32{10, 47} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			raw := fixture(version)
			d, e := Parse(raw)
			if e != nil {
				t.Fatal(e)
			}
			changes := mutations(version)
			after, e := d.Updated(changes)
			if e != nil {
				t.Fatal(e)
			}
			out := after.(*document)
			want := bytes.Clone(raw)
			for k, m := range changes {
				f := d.fields[k]
				v := m.Values["value"].(uint32)
				if f.Group == "supplies" || f.Group == "ammo" {
					binary.LittleEndian.PutUint32(want[f.Offset:], v)
					if f.Mirror >= 0 {
						binary.LittleEndian.PutUint32(want[f.Mirror:], v)
					}
				} else {
					want[f.Offset] = 2
				}
			}
			binary.LittleEndian.PutUint32(want[8:], checksum(want, d.Length, version))
			if !bytes.Equal(want, out.raw) || !bytes.Equal(raw, d.raw) {
				t.Fatal("scope or original changed")
			}
			if version == 47 && out.fields["ArrowNormal"].Value != 8 {
				t.Fatal("ammo")
			}
			if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
				dir = filepath.Join(dir, fmt.Sprint(version))
				os.MkdirAll(dir, 0700)
				os.WriteFile(filepath.Join(dir, "input.bin"), raw, 0600)
				os.WriteFile(filepath.Join(dir, "native.bin"), out.raw, 0600)
				meta := map[string]map[string]any{}
				for k, f := range d.fields {
					var offset, mirror any
					if f.Offset >= 0 {
						offset = f.Offset
					}
					if f.Mirror >= 0 {
						mirror = f.Mirror
					}
					meta[k] = map[string]any{"group": f.Group, "value": f.Value, "offset": offset, "mirror": mirror, "max": f.Maximum}
				}
				b, _ := json.Marshal(meta)
				os.WriteFile(filepath.Join(dir, "native-fields.json"), b, 0600)
			}
		})
	}
}
func TestAmmoPolicyAndMalformedContainers(t *testing.T) {
	d, _ := Parse(fixture(10))
	if _, e := d.Updated(map[string]editorhost.Mutation{"ArrowNormal": {"value", map[string]any{"value": uint32(8)}}}); e == nil {
		t.Fatal("PS4 ammo writable")
	}
	for _, o := range []int{0, 4, 8, 12, Size - 1} {
		b := fixture(47)
		b[o] ^= 255
		if _, e := Parse(b); e == nil {
			t.Fatal(o)
		}
	}
	b := fixture(47)
	s, _ := Parse(b)
	f := s.fields["ArrowNormal"]
	binary.LittleEndian.PutUint32(b[f.Mirror:], 1)
	binary.LittleEndian.PutUint32(b[8:], checksum(b, s.Length, 47))
	a, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	if a.fields["ArrowNormal"].Offset >= 0 {
		t.Fatal("divergent ammo copies made editable")
	}
	if _, e = a.Updated(map[string]editorhost.Mutation{"ArrowNormal": {"value", map[string]any{"value": uint32(8)}}}); e == nil {
		t.Fatal("divergent ammo modified")
	}
}
func TestReserveCollectionAndResourcePresets(t *testing.T) {
	d, _ := Parse(fixture(47))
	draft, e := d.Plan(map[string]editorhost.Mutation{}, "records.01", editorhost.Mutation{"reserve", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	a, e := d.Updated(draft)
	if e != nil {
		t.Fatal(e)
	}
	n := 0
	for _, f := range a.(*document).fields {
		if f.Group == "records" && f.Value == 2 {
			n++
		}
	}
	if n != 19 || a.(*document).fields["records.01"].Value != 1 {
		t.Fatal(n)
	}
	draft, e = d.Plan(draft, "bulk:supplies:katana", editorhost.Mutation{"katana", map[string]any{}})
	if e != nil {
		t.Fatal(e)
	}
	a, e = d.Updated(draft)
	if e != nil || a.(*document).fields["Supplies"].Value != 3250 {
		t.Fatal(e)
	}
	if d.fields["Supplies"].Value != 50 {
		t.Fatal("original changed")
	}
}
func TestTitleIdentityAndSequentialGearSave(t *testing.T) {
	s := Spec()
	s.Titles = []string{"PPSA02225"}
	c, file := hosttest.Setup(t, s, fixture(47))
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "gear", "offset": 0, "limit": 20}, "rowId": "gear.TravelerAttire", "actionId": "upgrade", "values": map[string]any{}}
	for i := 0; i < 2; i++ {
		r := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
		p["revision"] = r["revision"]
		r = hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
		p["revision"] = r["revision"]
	}
	raw, _ := os.ReadFile(file)
	d, e := Parse(raw)
	if e != nil || d.fields["gear.TravelerAttire"].Value != 3 {
		t.Fatal(e)
	}
	s.Titles = []string{"CUSA11456"}
	wrong, _ := hosttest.Setup(t, s, fixture(47))
	bad := editorhost.New(s, wrong, "secret")
	cat := hosttest.Call(t, bad, "/xcsave/editor", nil, 200)
	categories := cat["categories"].([]any)
	if len(categories) != 1 || categories[0].(map[string]any)["id"] != "diagnostics" {
		t.Fatal(cat)
	}
}
