package storeart

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestSelectPrefersConceptMasterIcon(t *testing.T) {
	body := []byte(`{"data":{"conceptRetrieve":{
		"media":[
			{"role":"MASTER","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/concept.png"},
			{"role":"GAMEHUB_COVER_ART","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/hub.png"}
		],
		"defaultProduct":{"media":[
			{"role":"PREVIEW","type":"VIDEO","url":"https://vulcan.dl.playstation.net/img/a.mp4"},
			{"role":"BACKGROUND","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/bg.png"},
			{"role":"EDITION_KEY_ART","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/key.jpg"},
			{"role":"MASTER","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/edition.png"},
			{"role":"MASTER","type":"IMAGE","url":"https://evil.example/cover.jpg"}
		]}
	}}}`)
	cover, hero, icon := Select(body)
	if cover != "https://image.api.playstation.com/vulcan/key.jpg?w=1280" || hero != "https://image.api.playstation.com/vulcan/bg.png?w=1920" {
		t.Fatalf("cover=%s hero=%s", cover, hero)
	}
	if icon != "https://image.api.playstation.com/vulcan/concept.png?w=440" {
		t.Fatalf("icon=%s", icon)
	}
	fallback := []byte(`{"data":{"conceptRetrieve":{"defaultProduct":{"media":[
		{"role":"FOUR_BY_THREE_BANNER","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/four.jpg"},
		{"role":"EDITION_KEY_ART","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/key.jpg"},
		{"role":"MASTER","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/edition.png"}
	]}}}}`)
	cover, hero, icon = Select(fallback)
	if cover != "https://image.api.playstation.com/vulcan/key.jpg?w=1280" || hero != "https://image.api.playstation.com/vulcan/key.jpg?w=1920" {
		t.Fatalf("fallback cover=%s hero=%s", cover, hero)
	}
	if icon != "https://image.api.playstation.com/vulcan/edition.png?w=440" {
		t.Fatalf("fallback icon=%s", icon)
	}
	if ConceptNumber("ps-10002456") != "10002456" || ConceptNumber("10002456") != "" || ConceptNumber("ps-nope") != "" {
		t.Fatal("concept id")
	}
}

func TestLiveConceptArt(t *testing.T) {
	if os.Getenv("XCSAVE_LIVE_ART") != "1" {
		t.Skip()
	}
	cover, hero, icon, err := Fetch(context.Background(), "10000730")
	if err != nil || !strings.Contains(cover, "image.api.playstation.com") || hero == "" || !strings.Contains(icon, "9f51f0ccdb65bd29c36a0907a738c2902a712f03e2fd6470") {
		t.Fatal(cover, hero, icon, err)
	}
}
