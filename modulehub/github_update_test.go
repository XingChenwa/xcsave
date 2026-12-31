package modulehub

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestLiveGitHubAppUpdate(t *testing.T) {
	version := os.Getenv("XCSAVE_VERIFY_GITHUB_RELEASE")
	if version == "" {
		t.Skip("explicit public release verification only")
	}
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		t.Fatal("invalid release version")
	}
	patch, err := strconv.Atoi(parts[2])
	if err != nil || patch < 1 {
		t.Fatal("expected a patch release")
	}
	previous := parts[0] + "." + parts[1] + "." + strconv.Itoa(patch-1)
	for _, platform := range []string{"windows", "darwin"} {
		for _, current := range []string{previous, version} {
			got, err := GitHubAppUpdate(context.Background(), current, "stable", platform, "amd64")
			if err != nil {
				t.Fatal(err)
			}
			if got.Available != (current == previous) {
				t.Fatalf("%s %s: %+v", platform, current, got)
			}
			if got.Available && got.Release.Version != version {
				t.Fatalf("unexpected published release: %+v", got)
			}
		}
	}
}

func releaseFixture(version string) githubRelease {
	name := clientAssetName(version, "windows", "amd64")
	return githubRelease{Tag: "v" + version, Assets: []githubAsset{{Name: name,
		URL: ClientReleasePage + "/download/v" + version + "/" + name, Digest: "sha256:" + strings.Repeat("a", 64), Size: 1234}}}
}

func TestGitHubUpdateVersionSelection(t *testing.T) {
	stable, preview := releaseFixture("1.0.90"), releaseFixture("1.0.91")
	preview.Prerelease = true
	for _, tc := range []struct{ current, channel, want string }{
		{"1.0.89", "stable", "1.0.90"}, {"1.0.90", "stable", ""},
		{"1.0.92", "stable", ""}, {"1.0.90", "beta", "1.0.91"},
	} {
		got, err := selectGitHubUpdate([]githubRelease{preview, stable}, tc.current, tc.channel, "windows", "amd64")
		if err != nil {
			t.Fatal(err)
		}
		if got.Available != (tc.want != "") || (got.Available && got.Release.Version != tc.want) {
			t.Fatalf("%+v: %+v", tc, got)
		}
	}
}

func TestGitHubUpdateRejectsUnverifiedAssets(t *testing.T) {
	for _, mutate := range []func(*githubAsset){
		func(a *githubAsset) { a.Digest = "" }, func(a *githubAsset) { a.Size = 0 },
		func(a *githubAsset) { a.URL = "https://example.com/setup.exe" },
		func(a *githubAsset) { a.URL += "?token=secret" },
		func(a *githubAsset) { a.Name = "other.exe" },
	} {
		r := releaseFixture("1.0.90")
		mutate(&r.Assets[0])
		if _, err := selectGitHubUpdate([]githubRelease{r}, "1.0.89", "stable", "windows", "amd64"); err == nil {
			t.Fatal("accepted invalid asset")
		}
	}
	r := releaseFixture("1.0.90")
	r.Draft = true
	if got, err := selectGitHubUpdate([]githubRelease{r}, "1.0.89", "stable", "windows", "amd64"); err != nil || got.Available {
		t.Fatal(got, err)
	}
}
