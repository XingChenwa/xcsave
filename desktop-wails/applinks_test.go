package main

import "testing"

func TestAppLinkDestinations(t *testing.T) {
	for raw, want := range map[string]string{"xcsave://modules/story-editor": "story-editor", "xcsave://modules/gta6.story_2": "gta6.story_2", "xcsave://open": "", "xcsave://open/": ""} {
		got, err := parseAppLink(raw)
		if err != nil || got != want {
			t.Fatalf("%q: %q %v", raw, got, err)
		}
	}
	for _, raw := range []string{"https://example.com", "xcsave://modules/../secret", "xcsave://modules/a/b", "xcsave://modules/%73tory-editor", "xcsave://modules/story-editor?url=https://other.example/p.zip", "xcsave://modules/story-editor#token", "xcsave://modules:123/story-editor", "xcsave://user@modules/story-editor", "xcsave:modules/story-editor", "xcsave://modules/story-editor\" -selftest", " xcsave://modules/story-editor", "xcsave://open?token=secret", "xcsave://modules/"} {
		if _, err := parseAppLink(raw); err == nil {
			t.Fatalf("accepted unsupported link %q", raw)
		}
	}
}

func TestAppLinkMailboxSurvivesStartupAndStaleAck(t *testing.T) {
	d := &Desktop{}
	first, err := d.acceptAppLink([]string{"-open-url", "xcsave://modules/first-editor"})
	if err != nil || first.ID == 0 {
		t.Fatal(first, err)
	}
	if d.PendingAppLink() != first || d.PendingAppLink() != first {
		t.Fatal("reading discarded the startup request")
	}
	second, err := d.acceptAppLink([]string{"app.exe", "-open-url", "xcsave://modules/second-editor"})
	if err != nil || second.ID <= first.ID {
		t.Fatal(second, err)
	}
	d.AcknowledgeAppLink(first.ID)
	if d.PendingAppLink() != second {
		t.Fatal("stale acknowledgment discarded a newer link")
	}
	d.AcknowledgeAppLink(second.ID)
	if d.PendingAppLink().ID != 0 {
		t.Fatal("request was not acknowledged")
	}
	if _, err = d.acceptAppLink([]string{"-open-url", "xcsave://modules/second-editor", "-selftest"}); err == nil {
		t.Fatal("accepted extra arguments")
	}
	for _, args := range [][]string{nil, {"-show"}, {"app.exe", "-show"}, {"-open-url", "xcsave://open"}} {
		if link, err := d.acceptAppLink(args); err != nil || link.ID != 0 {
			t.Fatal(args, link, err)
		}
	}
}

func TestAppLinkSaveDestination(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef0123456789abcdef"
	d := &Desktop{}
	link, err := d.acceptAppLink([]string{"app.exe", "-open-url", "xcsave://saves/" + id})
	if err != nil || link.SaveID != id || link.ModuleID != "" || link.ID == 0 {
		t.Fatal(link, err)
	}
	for _, url := range []string{"xcsave://saves/a", "xcsave://saves/" + id + "/", "xcsave://saves/" + id + "?download=1", "xcsave://saves/%30" + id[1:]} {
		if _, err := parseAppDestination(url); err == nil {
			t.Fatal("invalid save link accepted", url)
		}
	}
}
func TestInstallExitRequest(t *testing.T) {
	for _, args := range [][]string{{"-prepare-install"}, {"app.exe", "-prepare-install"}} {
		if !isInstallExitRequest(args) {
			t.Fatal(args)
		}
	}
	for _, args := range [][]string{nil, {"-prepare-install", "extra"}, {"-open-url", "-prepare-install"}} {
		if isInstallExitRequest(args) {
			t.Fatal(args)
		}
	}
	d := &Desktop{}
	if d.InstallExitBlocker() != "" {
		t.Fatal("idle client cannot exit")
	}
	d.moduleTransfers().active = true
	if d.InstallExitBlocker() == "" {
		t.Fatal("active transfer was not protected")
	}
}
