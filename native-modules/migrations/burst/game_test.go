package burst

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
)

func fixture() []byte {
	b := make([]byte, Size)
	copy(b, []byte{14, 0, 1, 0})
	le := binary.LittleEndian
	le.PutUint32(b[0x14:], 25)
	copy(b[0x18:], bytes.Repeat([]byte{255}, 8))
	le.PutUint32(b[8:], 10000000)
	le.PutUint32(b[12:], 17)
	for _, i := range roster {
		o := 0x20 + i*stride
		le.PutUint32(b[o:], 17)
		le.PutUint32(b[o+4:], 3)
		le.PutUint32(b[o+12:], 42)
		le.PutUint32(b[o+16:], 51)
	}
	b[0x100] = 0x92
	return b
}
func TestResourcesGrowthAndParity(t *testing.T) {
	b := fixture()
	d, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	changes := map[string]editorhost.Mutation{"money": {"set", map[string]any{"value": float64(7654321)}}, "elixir": {"set", map[string]any{"value": float64(999)}}, "rank35": {"max", map[string]any{}}, "yin01": {"set", map[string]any{"value": float64(40000)}}, "yang26": {"set", map[string]any{"value": float64(0)}}}
	after, e := d.Updated(changes)
	if e != nil {
		t.Fatal(e)
	}
	out := after.Bytes()
	if out[0x100] != 0x92 || !bytes.Equal(b, d.Bytes()) {
		t.Fatal("unrelated bytes or source changed")
	}
	expected := bytes.Clone(b)
	le := binary.LittleEndian
	le.PutUint32(expected[8:], 7654321)
	le.PutUint32(expected[12:], 999)
	le.PutUint32(expected[0x20+34*stride:], 99999999)
	le.PutUint32(expected[0x24+34*stride:], 49)
	le.PutUint32(expected[0x2c:], 40000)
	le.PutUint32(expected[0x30+25*stride:], 0)
	if !bytes.Equal(out, expected) {
		t.Fatal("unexpected byte difference")
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		if e = os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "input.bin"), b, 0600); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "native.bin"), out, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestRejectUnsupportedAndInvalidValues(t *testing.T) {
	for _, offset := range []int{0, 0x14, 0x18, 0x28, 0x20 + stride - 0x1c} {
		b := fixture()
		b[offset] ^= 1
		if _, e := Parse(b); e == nil {
			t.Fatalf("accepted corruption at %x", offset)
		}
	}
	d, _ := Parse(fixture())
	for _, m := range []editorhost.Mutation{{"set", map[string]any{"value": 1.5}}, {"set", map[string]any{"value": -1.0}}, {"set", map[string]any{"value": 1000.0}}, {"max", map[string]any{}}, {"set", map[string]any{"value": true}}, {"set", map[string]any{"value": 1.0, "extra": 1}}} {
		if _, e := d.Updated(map[string]editorhost.Mutation{"elixir": m}); e == nil {
			t.Fatal(m)
		}
	}
	b := fixture()
	for j := 0; j < 20; j++ {
		b[0x20+j] = 0
	}
	inactive, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := inactive.fields["rank01"]; ok {
		t.Fatal("inactive character exposed")
	}
	if _, e = inactive.Updated(map[string]editorhost.Mutation{"rank01": {"max", map[string]any{}}}); e == nil {
		t.Fatal("inactive character edited")
	}
}
