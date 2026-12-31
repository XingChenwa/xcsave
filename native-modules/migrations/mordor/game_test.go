package mordor

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"xcsave/native-modules/editorhost"
	"xcsave/native-modules/editorhost/hosttest"
)

func chunk(tag string, v uint32, p []byte) []byte {
	b := make([]byte, 20)
	copy(b, tag)
	le := binary.LittleEndian
	le.PutUint32(b[4:], v)
	le.PutUint32(b[8:], uint32(len(p)+4))
	le.PutUint32(b[16:], uint32(len(p)))
	return append(b, p...)
}
func fixture() []byte {
	b := make([]byte, 28)
	le := binary.LittleEndian
	le.PutUint32(b, Size-8)
	copy(b[8:], "SAVE")
	le.PutUint32(b[12:], 1)
	le.PutUint32(b[24:], uint32(len(tags)))
	for _, tag := range tags {
		b = append(b, chunk(tag, 1, []byte{0x18, 0x62})...)
	}
	b = append(b, 2, 0, 0, 0)
	for i := 0; i < 2; i++ {
		weapons := make([]byte, 20)
		for j, v := range []uint32{1, 2, 3, 1} {
			weapons[j*5] = 4
			le.PutUint32(weapons[j*5+1:], v)
		}
		tail := chunk("IVGD", 1, nil)
		tail = append(tail, chunk("WEAP", 5, weapons)...)
		tail = append(tail, chunk("ENT2", 7, []byte{0x92, 0x14})...)
		data := chunk("SAVE", 22, []byte{0x3b})
		size := make([]byte, 4)
		le.PutUint32(size, uint32(len(tail)))
		data = append(data, size...)
		data = append(data, tail...)
		header := make([]byte, 12)
		le.PutUint32(header, 2)
		le.PutUint32(header[4:], uint32(len(data)))
		b = append(b, header...)
		b = append(b, data...)
	}
	le.PutUint32(b[20:], uint32(len(b)-12))
	checksum := sum(b[24:])
	le.PutUint32(b[4:], checksum)
	le.PutUint32(b[16:], checksum)
	return append(b, make([]byte, Size-len(b))...)
}
func TestRuneUpdateAndReferenceFixture(t *testing.T) {
	b := fixture()
	d, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	a, e := d.Updated(map[string]editorhost.Mutation{"slot2": {"set", map[string]any{"value": float64(4)}}})
	if e != nil {
		t.Fatal(e)
	}
	out := a.(*document)
	if out.slots[1].values != ([3]uint32{4, 4, 4}) || out.slots[0].values != d.slots[0].values {
		t.Fatal(out.slots)
	}
	want := bytes.Clone(b)
	for _, o := range d.slots[1].offsets {
		binary.LittleEndian.PutUint32(want[o:], 4)
	}
	checksum := sum(want[24:d.end])
	binary.LittleEndian.PutUint32(want[4:], checksum)
	binary.LittleEndian.PutUint32(want[16:], checksum)
	if !bytes.Equal(want, out.raw) || !bytes.Equal(b, d.raw) {
		t.Fatal("unrelated bytes or input changed")
	}
	if dir := os.Getenv("XCSAVE_PARITY_DIR"); dir != "" {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "input.bin"), b, 0600)
		os.WriteFile(filepath.Join(dir, "native.bin"), out.raw, 0600)
	}
}
func TestMalformedAndLoweringRejected(t *testing.T) {
	for _, o := range []int{0, 4, 8, 12, 16, 20, 24, 28, 36} {
		b := fixture()
		b[o] ^= 255
		if o == 20 {
			binary.LittleEndian.PutUint32(b[o:], 0xffffffff)
		}
		if _, e := Parse(b); e == nil {
			t.Fatalf("accepted malformed header %d", o)
		}
	}
	d, _ := Parse(fixture())
	for _, m := range []editorhost.Mutation{{"set", map[string]any{"value": 2.0}}, {"set", map[string]any{"value": 3.5}}, {"set", map[string]any{"value": 6.0}}, {"maxRunes", map[string]any{"extra": 1}}, {"reset", map[string]any{}}} {
		if _, e := d.Updated(map[string]editorhost.Mutation{"slot1": m}); e == nil {
			t.Fatal(m)
		}
	}
	for n := 0; n < 32; n++ {
		if _, e := Parse(fixture()[:n]); e == nil {
			t.Fatal(n)
		}
	}
}
func TestWorkspaceSaveBothSupportedContainers(t *testing.T) {
	for _, dir := range []string{"GameData", "sce_sdmemory"} {
		t.Run(dir, func(t *testing.T) {
			s := Spec()
			s.Directory = dir
			s.Filename = s.Files[dir]
			c, file := hosttest.Setup(t, s, fixture())
			h := editorhost.New(s, c, "secret")
			rev := hosttest.Call(t, h, "/xcsave/editor", nil, 200)["state"].(map[string]any)["revision"]
			p := map[string]any{"workspaceId": "fixture", "revision": rev, "query": map[string]any{"categoryId": "slot2", "offset": 0, "limit": 1}, "rowId": "slot2", "actionId": "maxRunes", "values": map[string]any{}}
			res := hosttest.Call(t, h, "/xcsave/editor/action", p, 200)
			p["revision"] = res["revision"]
			hosttest.Call(t, h, "/xcsave/editor/save", p, 200)
			b, e := os.ReadFile(file)
			if e != nil {
				t.Fatal(e)
			}
			d, e := Parse(b)
			if e != nil || d.slots[1].values != ([3]uint32{5, 5, 5}) || d.slots[0].values != ([3]uint32{1, 2, 3}) {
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
		})
	}
}
