package modulehub

import "testing"

func TestModuleReleaseTargetRespectsVersionHosts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		release Release
		host    string
		arch    string
		want    bool
	}{
		{"portable legacy", Release{OS: "any", Arch: "wasm32"}, "android", "arm64", true},
		{"portable supported", Release{OS: "any", Arch: "wasm32", Hosts: []string{"windows", "android"}}, "android", "arm64", true},
		{"portable excluded", Release{OS: "any", Arch: "wasm32", Hosts: []string{"windows", "android"}}, "darwin", "arm64", false},
		{"native supported", Release{OS: "darwin", Arch: "arm64", Hosts: []string{"darwin"}}, "darwin", "arm64", true},
		{"native excluded", Release{OS: "darwin", Arch: "arm64", Hosts: []string{"windows"}}, "darwin", "arm64", false},
		{"native wrong arch", Release{OS: "darwin", Arch: "arm64", Hosts: []string{"darwin"}}, "darwin", "amd64", false},
		{"desktop on phone", Release{OS: "windows", Arch: "amd64", Hosts: []string{"android"}}, "android", "arm64", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ModuleTargetMatches(tc.release, tc.host, tc.arch); got != tc.want {
				t.Fatalf("ModuleTargetMatches(%+v, %q, %q) = %v, want %v", tc.release, tc.host, tc.arch, got, tc.want)
			}
		})
	}
}

func TestPortableEntryAndHostCompatibility(t *testing.T) {
	e := Entry{Type: "wasm", Command: "module.wasm"}
	hosts := []string{"windows", "darwin", "android", "ios"}
	if err := ValidateModuleEntry(e, hosts, PortableMinHost); err != nil {
		t.Fatal(err)
	}
	if err := ValidateModuleEntry(e, hosts, "1.0.30"); err == nil {
		t.Fatal("old host accepted")
	}
	for _, host := range hosts {
		if err := ModuleHostCompatible(e, hosts, host); err != nil {
			t.Fatal(host, err)
		}
		if !ModuleTargetMatches(Release{OS: "any", Arch: "wasm32"}, host, "arm64") {
			t.Fatal(host)
		}
	}
	if ModuleTargetMatches(Release{OS: "windows", Arch: "amd64"}, "ios", "arm64") {
		t.Fatal("desktop release offered to iOS")
	}
	if err := ModuleHostCompatible(Entry{Type: "external", Command: "editor.exe"}, nil, "ios"); err == nil {
		t.Fatal("native executable accepted on iOS")
	}
	if mode, err := ResolveModuleUI("editor", e, PortableMinHost); err != nil || mode != "editor" {
		t.Fatal(mode, err)
	}
}

func TestPortableStreamRequiresCapableHost(t *testing.T) {
	e := Entry{Type: "wasm", Command: "module.wasm", Transport: PortableStreamTransport}
	if err := ValidateModuleEntry(e, nil, "1.0.45"); err == nil {
		t.Fatal("old host accepted streaming module")
	}
	if err := ValidateModuleEntry(e, nil, PortableStreamMinHost); err != nil {
		t.Fatal(err)
	}
	e.Transport = "unknown"
	if err := ValidateModuleEntry(e, nil, PortableStreamMinHost); err == nil {
		t.Fatal("unknown transport accepted")
	}
	e = Entry{Type: "external", Command: "editor.exe", Transport: PortableStreamTransport}
	if err := ValidateModuleEntry(e, nil, PortableStreamMinHost); err == nil {
		t.Fatal("streaming external process accepted")
	}
}

func TestPortableBrowserRequiresCompleteEntry(t *testing.T) {
	e := Entry{Type: "wasm", Command: "module.wasm", Transport: PortableStreamTransport, WebRoot: "ui", WebAssets: "web-assets.json", OpenMode: "embedded"}
	if err := ValidateModuleEntry(e, []string{"windows", "darwin", "android", "ios"}, PortableWebMinHost); err != nil {
		t.Fatal(err)
	}
	if ui, err := ResolveModuleUI("web", e, PortableWebMinHost); err != nil || ui != "web" {
		t.Fatal(ui, err)
	}
	if err := ValidateModuleEntry(e, nil, "1.0.46"); err == nil {
		t.Fatal("old host accepted browser WASI")
	}
	if _, err := ResolveModuleUI("editor", e, PortableWebMinHost); err == nil {
		t.Fatal("browser entry accepted standard editor")
	}
	for _, bad := range []string{"../ui", "/ui", "ui/../private"} {
		x := e
		x.WebRoot = bad
		if err := ValidateModuleEntry(x, nil, PortableWebMinHost); err == nil {
			t.Fatal("unsafe web root", bad)
		}
	}
	e.Transport = ""
	if err := ValidateModuleEntry(e, nil, PortableWebMinHost); err == nil {
		t.Fatal("browser without a persistent guest")
	}
}
