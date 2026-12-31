package sackboy

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func i32(n int32) []byte   { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, uint32(n)); return b }
func text(s string) []byte { return append(append(i32(int32(len([]byte(s))+1)), []byte(s)...), 0) }
func wide(s string) []byte {
	u := append(utf16.Encode([]rune(s)), 0)
	b := i32(-int32(len(u)))
	for _, c := range u {
		v := make([]byte, 2)
		binary.LittleEndian.PutUint16(v, c)
		b = append(b, v...)
	}
	return b
}
func join(parts ...[]byte) []byte {
	b := []byte{}
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}
func property(name, kind string, payload, extra []byte) []byte {
	return join(text(name), text(kind), i32(int32(len(payload))), i32(0), extra, []byte{0}, payload)
}
func structure(name, subtype string, children ...[]byte) []byte {
	return property(name, "StructProperty", join(join(children...), text("None")), join(text(subtype), make([]byte, 16)))
}
func flagProperty(name string, v bool) []byte {
	value := byte(0)
	if v {
		value = 1
	}
	return property(name, "BoolProperty", nil, []byte{value})
}
func header(class string) []byte {
	return join([]byte("GVAS"), i32(2), i32(518), []byte{4, 0, 25, 0, 1, 0}, i32(123), text("++UE4+Release-4.25"), i32(3), i32(0), text(class))
}
func fixture() []byte {
	stored := join(wide("CollectabellsStored"), text("IntProperty"), i32(4), i32(0), []byte{0}, i32(123))
	wallet := structure("CollectabellSaveData", "Wallet", stored, property("TotalCollectabellsCollected", "IntProperty", i32(456), nil))
	host := structure("PersistentPlayerData", "Player", structure("HostReplicatedData", "Host", flagProperty("bIsCostumeShopLocked", true), flagProperty("bIsKnittedKnightTrialLocked", false)))
	mapping := join(i32(0), i32(3), text("OutOfBounds"), i32(7), text("IconOfStyle"), i32(1), text("UnknownCounter"), i32(999))
	achievement := structure("AchievementLoadSaveData", "Achievement", property("AchievementActionCountMap", "MapProperty", mapping, join(text("NameProperty"), text("IntProperty"))))
	unknown := property("UnknownArray", "ArrayProperty", join(i32(1), []byte{0x92, 0x15, 0x44}), text("UnrecognizedProperty"))
	checksum := property("Checksum", "StrProperty", []byte{0x91, 0x55, 0x22, 0x33}, nil)
	root := structure("Data", "LoadSaveData", property("Version", "IntProperty", i32(1), nil), wallet, host, achievement, unknown, checksum)
	return join(header(gameClass), root, text("None"), make([]byte, 4))
}
func TestFixedWidthGameEditsAndReferenceFixture(t *testing.T) {
	raw := fixture()
	d, e := Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(d.fields) != 6 {
		t.Fatal(d.fields)
	}
	changes := map[string]editorhost.Mutation{"CollectabellsStored": {"set", map[string]any{"value": 7654321.0}}, "TotalCollectabellsCollected": {"set", map[string]any{"value": 9000000.0}}, "bIsCostumeShopLocked": {"set", map[string]any{"value": false}}, "bIsKnittedKnightTrialLocked": {"set", map[string]any{"value": true}}, "OutOfBounds": {"set", map[string]any{"value": 29.0}}, "IconOfStyle": {"set", map[string]any{"value": 0.0}}}
	out, e := d.Updated(changes)
	if e != nil {
		t.Fatal(e)
	}
	expected := bytes.Clone(raw)
	for key, m := range changes {
		f := d.fields[key]
		if f.Kind == "bool" {
			expected[f.Entry.Start] = 0
			if m.Values["value"].(bool) {
				expected[f.Entry.Start] = 1
			}
		} else {
			binary.LittleEndian.PutUint32(expected[f.Entry.Start:], uint32(m.Values["value"].(float64)))
		}
	}
	if !bytes.Equal(expected, out.Bytes()) || !bytes.Equal(raw, d.raw) {
		t.Fatal("nonselected bytes or input changed")
	}
	s, e := parseGVAS(out.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	unknown := s.Entries["Data\x00UnknownArray"]
	if unknown.Kind != "opaque" || unknown.Reason == "" {
		t.Fatal(unknown)
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), raw, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), out.Bytes(), 0600)
		meta := map[string]map[string]any{}
		for k, f := range d.fields {
			meta[k] = map[string]any{"kind": f.Kind, "value": f.Entry.Value, "start": f.Entry.Start, "end": f.Entry.End, "min": f.Minimum, "max": f.Maximum}
		}
		b, _ := json.Marshal(meta)
		os.WriteFile(filepath.Join(dir, "native-fields.json"), b, 0600)
	}
}
func TestGVASVersionsTruncationTypesAndReadonlyImages(t *testing.T) {
	raw := fixture()
	for n := 0; n < len(raw); n += 31 {
		if _, e := parseGVAS(raw[:n]); e == nil {
			t.Fatal(n)
		}
	}
	for _, o := range []int{0, 4, 8, 12, 14, 16} {
		b := bytes.Clone(raw)
		b[o] ^= 255
		if _, e := Parse(b); e == nil {
			t.Fatal(o)
		}
	}
	images := join(header(imageClass), text("None"), make([]byte, 4))
	s, e := parseGVAS(images)
	if e != nil || s.Role != "images" {
		t.Fatal(e)
	}
	if _, e = Parse(images); e == nil {
		t.Fatal("image set editable")
	}
	d, _ := Parse(raw)
	for _, a := range []struct {
		key   string
		value any
	}{{"CollectabellsStored", -1.0}, {"CollectabellsStored", 10000000.0}, {"CollectabellsStored", 1.5}, {"bIsCostumeShopLocked", "true"}, {"OutOfBounds", 31.0}, {"UnknownCounter", 1.0}} {
		if _, e = d.Updated(map[string]editorhost.Mutation{a.key: {"set", map[string]any{"value": a.value}}}); e == nil {
			t.Fatal(a)
		}
	}
}
func TestDuplicateCounterAndInvalidUtf16(t *testing.T) {
	b := fixture()
	a := bytes.Index(b, text("IconOfStyle"))
	replacement := text("OutOfBounds")
	bad := join(b[:a], replacement, b[a+len(text("IconOfStyle")):])
	if _, e := Parse(bad); e == nil {
		t.Fatal("bad container length accepted")
	}
	r := &reader{data: join(i32(-2), []byte{0, 0xd8, 0, 0}), end: 8}
	defer func() {
		p := recover()
		if _, ok := p.(*formatError); !ok {
			t.Fatalf("invalid surrogate: %v", p)
		}
	}()
	r.text()
	t.Fatal("invalid UTF-16 accepted")
}
func TestWorkspaceBooleanHeaderAndWalletSave(t *testing.T) {
	s := Spec()
	c, file := hosttest.Setup(t, s, fixture())
	h := editorhost.New(s, c, "secret")
	rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
	p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "progress", "offset": 0, "limit": 5}, "rowId": "bIsCostumeShopLocked", "actionId": "set", "values": map[string]any{"value": false}}
	r := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	p["query"] = map[string]any{"categoryId": "wallet", "offset": 0, "limit": 5}
	p["rowId"] = "CollectabellsStored"
	p["values"] = map[string]any{"value": 99999.0}
	r = hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
	p["revision"] = r["revision"]
	hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
	b, _ := os.ReadFile(file)
	d, e := Parse(b)
	if e != nil || d.fields["CollectabellsStored"].Entry.Value != int64(99999) || d.fields["bIsCostumeShopLocked"].Entry.Value != false {
		t.Fatal(e)
	}
	backups, _ := filepath.Glob(filepath.Join(c.Private, "backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
}
func FuzzBoundedGVASParser(f *testing.F) {
	f.Add(fixture())
	f.Add([]byte("GVAS"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > MaxFile {
			return
		}
		_, _ = parseGVAS(b)
	})
}
func BenchmarkParseGeneral(b *testing.B) {
	raw := fixture()
	b.SetBytes(int64(len(raw)))
	for i := 0; i < b.N; i++ {
		if _, e := Parse(raw); e != nil {
			b.Fatal(fmt.Sprint(e))
		}
	}
}
