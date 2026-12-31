package saveshare

import (
	"encoding/binary"
	"encoding/json"
	"testing"
	"testing/fstest"
)

func TestRequireReadableStoryAcceptsJSAVAndASAV(t *testing.T) {
	if err := RequireReadableStory(Slot{TitleID: "PPSA01547", Files: map[string][]byte{"memory.dat": []byte("JSAVdata")}}); err != nil {
		t.Fatal(err)
	}
	if err := RequireReadableStory(Slot{TitleID: "PPSA01547", Files: map[string][]byte{"SARC0000": []byte("ASAVwrapped")}}); err != nil {
		t.Fatal(err)
	}
	if err := RequireReadableStory(Slot{TitleID: "PPSA01547", Files: map[string][]byte{"memory.dat": []byte("XXXX")}}); err == nil {
		t.Fatal("unreadable story accepted")
	}
	if err := RequireReadableStory(Slot{TitleID: "PPSA01234", Files: map[string][]byte{"save.dat": []byte("plain")}}); err != nil {
		t.Fatal(err)
	}
}

func TestStoryPercentMatchesLoadMenu(t *testing.T) {
	if joaat("totalprogressmade") != 0xd3526971 || joaat("story") != 0xae6e9c22 || joaat("story000") != 0x5b5eeffe {
		t.Fatalf("joaat %x %x %x", joaat("totalprogressmade"), joaat("story"), joaat("story000"))
	}
	raw := testStorySave(56.43)
	percent, ok := StoryPercent(raw)
	if !ok || percent != 56 {
		t.Fatalf("StoryPercent = %d %v", percent, ok)
	}
	if got := WithStoryPercent("PPSA01547", "芝麻开门", raw); got != "芝麻开门 (56%)" {
		t.Fatal(got)
	}
	if got := WithStoryPercent("PPSA01547", "芝麻开门 (56%)", raw); got != "芝麻开门 (56%)" {
		t.Fatal(got)
	}
	if _, ok := StoryPercent([]byte("JSAVdata")); ok {
		t.Fatal("accepted invalid save")
	}
}

func TestReadDirAppendsStoryPercent(t *testing.T) {
	src := Slot{Title: "GTA VI", TitleID: "PPSA01547", Progress: "芝麻开门"}
	dir := fstest.MapFS{
		"sce_sys/param.sfo": {Data: src.publicSFO()},
		"SARC0012":          {Data: testStorySave(56.43)},
	}
	got, err := ReadDir(dir)
	if err != nil || got.Progress != "芝麻开门 (56%)" {
		t.Fatal(got.Progress, err)
	}
	packed, err := got.Pack()
	if err != nil {
		t.Fatal(err)
	}
	round, err := ReadZip(packed)
	if err != nil || round.Progress != "芝麻开门 (56%)" {
		t.Fatal(round.Progress, err)
	}
}

func testStorySave(percent float64) []byte {
	section, _ := json.Marshal(map[string]any{
		"$0x7a47cb05": map[string]any{
			"$0x0635cbd9": map[string]any{
				statBaseTable:  map[string]any{"$data": []uint32{progressBase}},
				statQualTable:  map[string]any{"$data": []uint32{progressStory}},
				statOwnerTable: map[string]any{"$data": []uint32{progressOwner}},
				statFloatGroup: map[string]any{
					statBaseIndex:  map[string]any{"$data": []int{0}},
					statQualIndex:  map[string]any{"$data": []int{0}},
					statOwnerIndex: map[string]any{"$data": []int{0}},
					statValue:      map[string]any{"$data": []float64{percent}},
				},
			},
		},
	})
	offset := 16 + 20
	out := make([]byte, offset+len(section))
	copy(out, "JSAV")
	binary.LittleEndian.PutUint32(out[4:], 3)
	binary.LittleEndian.PutUint32(out[8:], 1)
	binary.LittleEndian.PutUint32(out[16:], jsavStatsSection)
	binary.LittleEndian.PutUint32(out[28:], uint32(offset))
	binary.LittleEndian.PutUint32(out[32:], uint32(len(section)))
	copy(out[offset:], section)
	return out
}
