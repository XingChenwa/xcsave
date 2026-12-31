package main

import "testing"

func TestDesktopDiscoverPS5RejectsInvalidTarget(t *testing.T) {
	desktop := NewDesktop()
	if _, err := desktop.DiscoverPS5("not-an-ip"); err == nil {
		t.Fatal("Desktop.DiscoverPS5 accepted an invalid IPv4 target")
	}
}
