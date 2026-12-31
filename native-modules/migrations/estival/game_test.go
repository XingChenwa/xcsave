package estival

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

func fixture() []byte {
	b := make([]byte, Size)
	copy(b, []byte{0x15, 0, 1, 0})
	copy(b[0x10:], bytes.Repeat([]byte{0xff}, 8))
	for i := 0; i < recordCount; i++ {
		binary.LittleEndian.PutUint32(b[recordStart+i*recordStride+recordMarker:], 0xffffffff)
	}
	return b
}
func TestGrowthRoundTripAndUnrelatedBytes(t *testing.T) {
	b := fixture()
	b[0x100] = 0xa5
	g, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	before := g.Bytes()
	max, e := g.Updated(map[string]string{"rank01": "max", "rank35": "max"})
	if e != nil {
		t.Fatal(e)
	}
	if max.Records()["rank01"] != (Record{99999999, 49}) || max.Records()["rank35"] != (Record{99999999, 49}) {
		t.Fatal("wrong growth")
	}
	if !bytes.Equal(g.Bytes(), before) {
		t.Fatal("changed original")
	}
	reset, e := max.Updated(map[string]string{"rank01": "reset", "rank35": "reset"})
	if e != nil || !bytes.Equal(reset.Bytes(), before) {
		t.Fatal("round trip changed unrelated bytes", e)
	}
	if dir := os.Getenv("XCSAVE_ESTIVAL_GOLDEN"); dir != "" {
		if e = os.WriteFile(dir+"/go-max.bin", max.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestRejectInvalidAndPreserveOriginal(t *testing.T) {
	for _, mutate := range []func([]byte){func(b []byte) { b[0] = 0 }, func(b []byte) { b[len(b)-1] = 1 }, func(b []byte) { b[recordStart+recordMarker] = 0 }, func(b []byte) { binary.LittleEndian.PutUint32(b[recordStart+4:], 50) }} {
		b := fixture()
		mutate(b)
		if _, e := Parse(b); e == nil {
			t.Fatal("accepted invalid format")
		}
	}
	g, _ := Parse(fixture())
	before := g.Bytes()
	for _, a := range []map[string]string{{"rank00": "max"}, {"rank36": "max"}, {"rank01": "unknown"}} {
		if _, e := g.Updated(a); e == nil {
			t.Fatal("accepted invalid action")
		}
		if !bytes.Equal(before, g.Bytes()) {
			t.Fatal("modified source on failure")
		}
	}
}
