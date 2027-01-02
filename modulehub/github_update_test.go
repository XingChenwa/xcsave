package modulehub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	previous, err := verificationPredecessor(version, os.Getenv("XCSAVE_VERIFY_PREVIOUS_RELEASE"))
	if err != nil {
		t.Fatal(err)
	}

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

func verificationPredecessor(version, previous string) (string, error) {
	if _, err := ParseVersion(version); err != nil {
		return "", err
	}
	if previous != "" {
		cmp, err := CompareVersions(previous, version)
		if err != nil || cmp >= 0 {
			return "", fmt.Errorf("previous release must be older")
		}
		return previous, nil
	}
	parts := strings.Split(version, ".")
	values := make([]int, 3)
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid release version")
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return "", fmt.Errorf("invalid release version")
		}
		values[i] = n
	}
	for i := 2; i >= 0; i-- {
		if values[i] > 0 {
			values[i]--
			for j := i + 1; j < 3; j++ {
				values[j] = 0
			}
			return fmt.Sprintf("%d.%d.%d", values[0], values[1], values[2]), nil
		}
	}
	return "", fmt.Errorf("release has no predecessor")
}
func TestGitHubVerificationSupportsMinorAndMajorReleases(t *testing.T) {
	for _, row := range []struct{ version, previous, want string }{{"1.0.99", "", "1.0.98"}, {"1.1.0", "", "1.0.0"}, {"2.0.0", "", "1.0.0"}, {"1.1.0", "1.0.102", "1.0.102"}} {
		actual, err := verificationPredecessor(row.version, row.previous)
		if err != nil || actual != row.want {
			t.Fatal(row, actual, err)
		}
	}
	if _, err := verificationPredecessor("1.1.0", "1.1.0"); err == nil {
		t.Fatal("accepted a non-previous release")
	}
}

type githubVerificationFixture func(*http.Request) (*http.Response, error)

func (f githubVerificationFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGitHubMinorReleasePublishVerification(t *testing.T) {
	t.Setenv("XCSAVE_VERIFY_GITHUB_RELEASE", "1.1.0")
	t.Setenv("XCSAVE_VERIFY_PREVIOUS_RELEASE", "1.0.102")
	release := releaseFixture("1.1.0")
	name := clientAssetName("1.1.0", "darwin", "amd64")
	release.Assets = append(release.Assets, githubAsset{Name: name, URL: ClientReleasePage + "/download/v1.1.0/" + name, Digest: "sha256:" + strings.Repeat("a", 64), Size: 1234})
	body, _ := json.Marshal(release)
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = githubVerificationFixture(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected verification transport")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})
	TestLiveGitHubAppUpdate(t)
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
