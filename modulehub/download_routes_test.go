package modulehub

import "testing"

func TestClientStoreRoutesRequirePublicGitHubAsset(t *testing.T) {
	source := "https://github.com/owner/repo/releases/download/v1/theme.zip"
	for route := range githubRoutes {
		got, err := GitHubDownloadRoute(source, route)
		if err != nil || got != "https://"+route+"/"+source || !ValidStoreRoute(route) {
			t.Fatal(got, err)
		}
	}
	for _, invalid := range []string{"https://github.com/o/r", source + "?token=secret", "https://user:pass@github.com/o/r/releases/download/v1/a.zip", "https://github.com.evil.test/o/r/releases/download/v1/a.zip", "http://github.com/o/r/releases/download/v1/a.zip", "https://127.0.0.1/a.zip"} {
		if PublicGitHubAsset(invalid) != "" {
			t.Fatal("unsafe catalog source", invalid)
		}
		if _, err := GitHubDownloadRoute(invalid, "gh-proxy.org"); err == nil {
			t.Fatal("proxy accepted", invalid)
		}
	}
	if !ValidStoreRoute("official") || !ValidStoreRoute("github") || ValidStoreRoute("unknown") {
		t.Fatal("route enum")
	}
}
