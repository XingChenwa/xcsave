package pstitle

import (
	"strings"
	"testing"
)

func TestTitleIndexCoversPlayStationConsoles(t *testing.T) {
	if err := LoadError(); err != nil {
		t.Fatal(err)
	}
	if Count() < 50000 {
		t.Fatalf("title index count = %d", Count())
	}
	for _, id := range []string{"PPSA01547", "ppsa01547", "PPSA38500_00", "PPSA29660"} {
		title, ok := Lookup(id)
		if !ok || title.Name != "Grand Theft Auto VI" || title.Platform != "ps5" {
			t.Fatalf("Lookup(%q) = %#v, %v", id, title, ok)
		}
	}
	title, ok := Lookup("CUSA00001")
	if !ok || title.Name != "THE PLAYROOM" || title.Platform != "ps4" {
		t.Fatalf("Lookup(CUSA00001) = %#v, %v", title, ok)
	}
	if _, ok := Lookup("PPSA00000"); ok {
		t.Fatal("unknown title ID was found")
	}
	if !strings.Contains(License, "MIT License") || !strings.Contains(License, "andshrew") {
		t.Fatal("embedded license text is missing")
	}
}
