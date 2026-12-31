package main

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestSelectConceptArt(t *testing.T) {
	body := []byte(`{"data":{"conceptRetrieve":{"defaultProduct":{"media":[
		{"role":"PREVIEW","type":"VIDEO","url":"https://vulcan.dl.playstation.net/img/a.mp4"},
		{"role":"BACKGROUND","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/bg.png"},
		{"role":"EDITION_KEY_ART","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/key.jpg"},
		{"role":"MASTER","type":"IMAGE","url":"https://evil.example/cover.jpg"}
	]}}}}`)
	cover, hero := selectConceptArt(body)
	if cover != "https://image.api.playstation.com/vulcan/key.jpg?w=1280" || hero != "https://image.api.playstation.com/vulcan/bg.png?w=1920" {
		t.Fatalf("cover=%s hero=%s", cover, hero)
	}
	fallback := []byte(`{"data":{"conceptRetrieve":{"defaultProduct":{"media":[
		{"role":"FOUR_BY_THREE_BANNER","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/four.jpg"},
		{"role":"EDITION_KEY_ART","type":"IMAGE","url":"https://image.api.playstation.com/vulcan/key.jpg"}
	]}}}}`)
	cover, hero = selectConceptArt(fallback)
	if cover != "https://image.api.playstation.com/vulcan/key.jpg?w=1280" || hero != "https://image.api.playstation.com/vulcan/key.jpg?w=1920" {
		t.Fatalf("fallback cover=%s hero=%s", cover, hero)
	}
	if conceptNumber("ps-10002456") != "10002456" || conceptNumber("10002456") != "" || conceptNumber("ps-nope") != "" {
		t.Fatal("concept id")
	}
}

func TestLiveConceptArt(t *testing.T) {
	if os.Getenv("XCSAVE_LIVE_ART") != "1" {
		t.Skip()
	}
	cover, hero, icon, err := fetchConceptArt(context.Background(), "10002456")
	if err != nil || !strings.Contains(cover, "image.api.playstation.com") || hero == "" || icon == "" {
		t.Fatal(cover, hero, icon, err)
	}
}
