package main

import "testing"

func TestHTTPSLink(t *testing.T) {
	if httpsLink(" https://example.com/a ") != "https://example.com/a" {
		t.Fatal("trim")
	}
	for _, raw := range []string{"http://example.com", "javascript:alert(1)", "https://user:pass@example.com/a", "", "https:///missing", "https://example.com/" + string(make([]byte, 220))} {
		if httpsLink(raw) != "" {
			t.Fatalf("accepted %q", raw)
		}
	}
}
