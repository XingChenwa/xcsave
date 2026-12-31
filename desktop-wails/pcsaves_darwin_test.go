package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDarwinSearchHomeAndProtectBackupAliases(t *testing.T) {
	d, _ := pcFixture(t)
	home := os.Getenv("HOME")
	source := filepath.Join(home, "Game Data", "saves")
	pcSeed(t, source, pcOld, "test")
	res, err := d.SearchPCSaves(context.Background(), "~/Game Data", "path")
	if err != nil || len(res.Hits) != 1 || res.Hits[0].Path != source {
		t.Fatalf("search result %+v, %v", res, err)
	}
	profile, err := pcProfile(source, "PC")
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "custom")
	if err := os.Symlink(source, alias); err != nil {
		t.Fatal(err)
	}
	d.ps5transfer.backupRootOverride = filepath.Join(alias, "new")
	if _, err = d.pcRoot(profile); err == nil {
		t.Fatal("accepted alias into live save folder")
	}
	if !pcInside(source, filepath.Join(home, "game data", "SAVES", "one")) {
		t.Fatal("different case bypassed overlap check")
	}
}
