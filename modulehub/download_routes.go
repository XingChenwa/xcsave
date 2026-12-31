package modulehub

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var githubAssetPath = regexp.MustCompile(`^/[^/]+/[^/]+/releases/(download/[^/]+/.+|latest/download/.+)$`)
var githubRoutes = map[string]bool{"gh-proxy.org": true, "edgeone.gh-proxy.org": true, "hk.gh-proxy.org": true, "ghfast.top": true, "gh-proxy.com": true}

func PublicGitHubAsset(source string) string {
	u, e := url.Parse(strings.TrimSpace(source))
	if e != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !githubAssetPath.MatchString(u.Path) {
		return ""
	}
	return u.String()
}
func GitHubDownloadRoute(source, route string) (string, error) {
	if route == "" || route == "direct" {
		return source, nil
	}
	if !githubRoutes[route] {
		return "", errors.New("请选择支持的下载线路")
	}
	if PublicGitHubAsset(source) == "" {
		return "", errors.New("代理线路仅支持公开 GitHub Release 文件直链")
	}
	return "https://" + route + "/" + source, nil
}
func ValidStoreRoute(route string) bool {
	return route == "official" || route == "github" || githubRoutes[route]
}
