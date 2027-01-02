package modulehub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// This is a public distribution repository. Never embed GitHub credentials.
const ClientReleaseRepository = "XingChenwa/xcsave"
const ClientReleasePage = "https://github.com/" + ClientReleaseRepository + "/releases"

type githubAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type githubRelease struct {
	Tag        string        `json:"tag_name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Body       string        `json:"body"`
	Published  time.Time     `json:"published_at"`
	Assets     []githubAsset `json:"assets"`
}

func clientAssetName(version, os, arch string) string {
	switch {
	case os == "windows" && arch == "amd64":
		return "xcsave-v" + version + "-windows-amd64-setup.exe"
	case os == "darwin" && (arch == "amd64" || arch == "arm64"):
		return "xcsave-v" + version + "-macos-universal.dmg"
	case os == "android" && arch == "arm64":
		return "xcsave-v" + version + "-android-arm64.apk"
	}
	return ""
}

func ValidateClientAssetURL(raw, tag, name string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "github.com" && u.User == nil &&
		u.RawQuery == "" && u.Fragment == "" && u.Path == "/"+ClientReleaseRepository+"/releases/download/"+tag+"/"+name
}

// GitHubAppUpdate only sends a generic User-Agent, never a cloud account token,
// device identity, local paths or save data. Stable ignores prereleases.
func GitHubAppUpdate(ctx context.Context, current, channel, os, arch string) (AppUpdate, error) {
	if channel != "stable" && channel != "beta" {
		return AppUpdate{}, fmt.Errorf("更新通道无效")
	}
	endpoint := "https://api.github.com/repos/" + ClientReleaseRepository + "/releases?per_page=100"
	if channel == "stable" {
		endpoint = "https://api.github.com/repos/" + ClientReleaseRepository + "/releases/latest"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return AppUpdate{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "xcsave-client-update")
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return AppUpdate{}, err
	}
	defer response.Body.Close()
	// A missing release is an error, never evidence that an installed app is current.
	if response.StatusCode != http.StatusOK {
		return AppUpdate{}, fmt.Errorf("GitHub 更新服务返回 HTTP %d", response.StatusCode)
	}
	var releases []githubRelease
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4<<20))
	if channel == "stable" {
		var release githubRelease
		err = decoder.Decode(&release)
		releases = []githubRelease{release}
	} else {
		err = decoder.Decode(&releases)
	}
	if err != nil {
		return AppUpdate{}, fmt.Errorf("GitHub 更新信息无效: %w", err)
	}
	return selectGitHubUpdate(releases, current, channel, os, arch)
}

// GitHubReleaseAppUpdate validates one public release payload using the same
// repository, platform, asset-name and digest checks as desktop updates.
func GitHubReleaseAppUpdate(data []byte, current, os, arch string) (AppUpdate, error) {
	if len(data) > 4<<20 {
		return AppUpdate{}, fmt.Errorf("GitHub release metadata is too large")
	}
	var release githubRelease
	if err := json.Unmarshal(data, &release); err != nil {
		return AppUpdate{}, fmt.Errorf("GitHub release metadata is invalid")
	}
	return selectGitHubUpdate([]githubRelease{release}, current, "stable", os, arch)
}

func selectGitHubUpdate(releases []githubRelease, current, channel, os, arch string) (AppUpdate, error) {
	out := AppUpdate{CurrentVersion: current, Channel: channel}
	if _, err := ParseVersion(current); err != nil {
		return out, err
	}
	var selected *githubRelease
	version := current
	for i := range releases {
		r := &releases[i]
		if r.Draft || (channel == "stable" && r.Prerelease) {
			continue
		}
		v := strings.TrimPrefix(r.Tag, "v")
		if !strings.HasPrefix(r.Tag, "v") {
			continue
		}
		if compare, err := CompareVersions(v, version); err == nil && compare > 0 {
			selected, version = r, v
		}
	}
	if selected == nil {
		return out, nil
	}
	name := clientAssetName(version, os, arch)
	if name == "" {
		return out, fmt.Errorf("当前平台请通过官方发布页面更新")
	}
	for _, asset := range selected.Assets {
		if asset.Name != name {
			continue
		}
		digest := strings.TrimPrefix(asset.Digest, "sha256:")
		if !strings.HasPrefix(asset.Digest, "sha256:") || !HashPattern.MatchString(digest) || asset.Size <= 0 || asset.Size > MaxPackageBytes || !ValidateClientAssetURL(asset.URL, selected.Tag, name) {
			return out, fmt.Errorf("GitHub 安装包校验信息无效")
		}
		kind := "portable"
		if os == "windows" || os == "android" {
			kind = "installer"
		}
		out.Available = true
		out.Release = &Release{Key: selected.Tag, Version: version, OS: os, Arch: arch,
			DownloadURL: asset.URL, SHA256: digest, Size: asset.Size, PublishedAt: selected.Published.Unix(),
			Changelog: selected.Body, ArtifactType: kind}
		return out, nil
	}
	return out, fmt.Errorf("GitHub 最新版本尚未提供当前平台安装包")
}
