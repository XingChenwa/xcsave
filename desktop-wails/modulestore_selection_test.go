package main

import (
	"strings"
	"testing"
	"xcsave/modulehub"
)

func TestStoreReleaseSelectionAcrossHosts(t *testing.T) {
	portable := modulehub.Release{Key: "portable", Version: "9.0.0", OS: "any", Arch: "wasm32", Hosts: []string{"windows", "darwin", "android", "ios"}, SHA256: strings.Repeat("a", 64), Size: 100}
	for _, host := range []string{"windows", "darwin", "linux"} {
		t.Run(host, func(t *testing.T) {
			native := portable
			native.Key, native.Version, native.OS, native.Arch, native.Runtime, native.Hosts = "native", "1.0.0", host, "arm64", "native", []string{host}
			for _, releases := range [][]modulehub.Release{{native, portable}, {portable, native}} {
				release, err := selectStoreModuleRelease(modulehub.Module{Releases: releases}, host, "arm64")
				if err != nil || release == nil || release.Key != "native" {
					t.Fatalf("native selection: %#v, %v", release, err)
				}
			}
			for _, mutate := range []func(*modulehub.Release){
				func(r *modulehub.Release) { r.Arch = "amd64" },
				func(r *modulehub.Release) { r.Hosts = []string{"excluded"} },
				func(r *modulehub.Release) { r.Runtime = "" },
			} {
				wrong := native
				mutate(&wrong)
				got, err := selectStoreModuleRelease(modulehub.Module{Releases: []modulehub.Release{wrong, portable}}, host, "arm64")
				if err != nil || got != nil {
					t.Fatalf("unsupported package accepted: %#v, %v", got, err)
				}
			}
		})
	}
	for _, host := range []string{"android", "ios"} {
		release := modulehub.Release{OS: host, Arch: "arm64", Runtime: "native"}
		got, err := selectStoreModuleRelease(modulehub.Module{Releases: []modulehub.Release{release, portable}}, host, "arm64")
		if err != nil || got != nil {
			t.Fatalf("mobile downloaded executable offered: %#v, %v", got, err)
		}
	}
}

func TestStoreReleaseSelectsRunnableVersionAndKeepsUpgradeHint(t *testing.T) {
	current := modulehub.Release{Key: "current", Version: "1.0.0", OS: "windows", Arch: "amd64", Runtime: "native", SHA256: strings.Repeat("a", 64), Size: 100}
	future := current
	future.Key, future.Version, future.MinHostVersion = "future", "2.0.0", "999.0.0"
	for _, releases := range [][]modulehub.Release{{current, future}, {future, current}} {
		release, err := selectStoreModuleRelease(modulehub.Module{Releases: releases}, "windows", "amd64")
		if err != nil || release == nil || release.Key != "current" {
			t.Fatalf("usable version hidden: %#v, %v", release, err)
		}
	}
	release, err := selectStoreModuleRelease(modulehub.Module{Releases: []modulehub.Release{future}}, "windows", "amd64")
	if err != nil || release == nil || checkModuleHostVersion(release.MinHostVersion) == nil {
		t.Fatalf("missing upgrade hint: %#v, %v", release, err)
	}
}
