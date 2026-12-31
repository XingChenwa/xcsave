package main

import "testing"

func TestModuleHostVersionRequirements(t *testing.T) {
	tests := []struct {
		host, minimum string
		accepted      bool
	}{
		{"0.1.0", "0.1.0", true},
		{"0.1.0", "0.7.8-desktop-beta.30", false},
		{"0.1.0", "0.7.8-desktop-beta.31", false},
		{"0.1.0", "0.1.1", false},
		{"0.7.8-desktop-beta.21", "", true},
		{"0.7.8-desktop-beta.21", "0.7.7", true},
		{"0.7.8-desktop-beta.21", "0.7.8-desktop-beta.21", true},
		{"0.7.8-desktop-beta.21", "0.7.8-desktop-beta.9", true},
		{"0.7.8-desktop-beta.21", "0.7.8-desktop-beta.22", false},
		{"0.7.8-desktop-beta.21", "0.7.8", false},
		{"0.7.8", "v0.7.8-beta.2+build.4", true},
		{"0.7.8", "999.0.0", false},
		{"0.7.8", "0.8", false},
		{"0.7.8", "0.7.8-beta.01", false},
		{"0.7.8-beta.a", "0.7.8-beta.2", true},
	}
	for _, test := range tests {
		t.Run(test.host+"_requires_"+test.minimum, func(t *testing.T) {
			previous := betaVersion
			betaVersion = test.host
			t.Cleanup(func() { betaVersion = previous })
			if err := checkModuleHostVersion(test.minimum); (err == nil) != test.accepted {
				t.Fatalf("accepted = %v, want %v; error = %v", err == nil, test.accepted, err)
			}
		})
	}
}
