package main

import "testing"

func TestDesktopGameModules(t *testing.T) {
	desktop := NewDesktop()
	if modules := desktop.GameModules(); len(modules) != 0 {
		t.Fatalf("modules = %d, want 0 (no built-in game modules)", len(modules))
	}
	if modules := desktop.registry.ByPlatform("ps5"); len(modules) != 0 {
		t.Fatalf("registry exposed %d PS5 modules, want 0", len(modules))
	}
	if _, err := desktop.OpenPath("save.zip"); err == nil {
		t.Fatal("OpenPath without a registered game module should fail")
	}
}
