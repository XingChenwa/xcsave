package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"xcsave/modulehub"
)

type ModuleStoreSettings struct {
	URL        string `json:"url"`
	Configured bool   `json:"configured"`
}

type StoreModule struct {
	modulehub.ModuleFeatures
	PCEditorTitle      string                      `json:"pcEditorTitle,omitempty"`
	Publisher          *modulehub.CommunityProfile `json:"publisher,omitempty"`
	Rating             modulehub.ModuleRating      `json:"rating"`
	TitleIDs           []string                    `json:"titleIds,omitempty"`
	Category           string                      `json:"category,omitempty"`
	Featured           int                         `json:"featured,omitempty"`
	Verified           bool                        `json:"verified,omitempty"`
	ID                 string                      `json:"id"`
	Name               string                      `json:"name"`
	Description        string                      `json:"description"`
	Authors            []modulehub.Author          `json:"authors"`
	Language           string                      `json:"language,omitempty"`
	Homepage           string                      `json:"homepage,omitempty"`
	CoverURL           string                      `json:"coverUrl,omitempty"`
	Platforms          []string                    `json:"platforms"`
	Release            modulehub.Release           `json:"release"`
	InstalledVersion   string                      `json:"installedVersion,omitempty"`
	CompatibilityError string                      `json:"compatibilityError,omitempty"`
	UpdateAvailable    bool                        `json:"updateAvailable"`
}

func (d *Desktop) ModuleStoreSettings() ModuleStoreSettings {
	base := hubBaseURL
	if d.storeOverride != "" {
		base = d.storeOverride
	}
	return ModuleStoreSettings{URL: base, Configured: true}
}

// Software updates use public GitHub Releases; isolated tests replace the origin.
func (d *Desktop) updateOrigin() string {
	if d.storeOverride != "" {
		return d.storeOverride
	}
	return "https://github.com"
}

func writeStoreJSON(filename string, value any) error {
	if e := os.MkdirAll(filepath.Dir(filename), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(filename), ".json-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = json.NewEncoder(f).Encode(value); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), filename)
}
func storeJSON(ctx context.Context, base, path string, out any) error {
	if base == "" {
		return fmt.Errorf("模块与更新服务不可用")
	}
	target := modulehub.APIBase(base) + path
	client := &http.Client{Transport: modulehub.ServiceTransport(nil), Timeout: 20 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		original, _ := url.Parse(base)
		if req.URL.Scheme != original.Scheme || req.URL.Host != original.Host || len(via) > 3 {
			return fmt.Errorf("服务不能重定向到其他地址")
		}
		return nil
	}}
	r, e := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if e != nil {
		return e
	}
	response, e := client.Do(r)
	if e != nil {
		var network *modulehub.ServiceNetworkError
		if errors.As(e, &network) {
			return network
		}
		return e
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		var body struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&body)
		if body.Error != "" {
			return &clientHTTPError{response.StatusCode, fmt.Errorf("%s", body.Error)}
		}
		return &clientHTTPError{response.StatusCode, fmt.Errorf("模块服务返回 HTTP %d", response.StatusCode)}
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(out)
}
func resolveStoreURL(base, reference string) (string, error) {
	origin, e := url.Parse(base + "/")
	if e != nil {
		return "", e
	}
	ref, e := url.Parse(reference)
	if e != nil {
		return "", e
	}
	target := origin.ResolveReference(ref)
	if target.User != nil || target.Host != origin.Host || target.Scheme != origin.Scheme {
		return "", fmt.Errorf("下载与图片地址必须属于当前模块服务")
	}
	return target.String(), nil
}

// Hosted pictures are allowed separately from executable/package downloads.
func resolveStoreImageURL(base, reference string) (string, error) {
	u, err := url.Parse(reference)
	if err == nil && u.Scheme == "https" && u.Host == "i.uuze.cn" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.RawPath == "" && strings.HasPrefix(u.Path, "/uploadsi/") && !strings.Contains(u.Path, "..") {
		return u.String(), nil
	}
	return resolveStoreURL(base, reference)
}

// Prefer a package this host can run now. A newer release can require a newer
// client while the previous module version remains usable on this device.
// When no version is usable, retain the newest target for the upgrade hint.
func selectStoreModuleRelease(item modulehub.Module, hostOS, hostArch string) (*modulehub.Release, error) {
	var compatible, newest *modulehub.Release
	prefer := func(candidate modulehub.Release, current *modulehub.Release) bool {
		if current == nil {
			return true
		}
		comparison, _ := modulehub.CompareVersions(candidate.Version, current.Version)
		if comparison != 0 {
			return comparison > 0
		}
		// Catalog order must not decide between a native build and a portable
		// build of the same version for desktop hosts.
		return candidate.OS == hostOS && candidate.Arch == hostArch &&
			!(current.OS == hostOS && current.Arch == hostArch)
	}
	for _, release := range item.Releases {
		if modulehub.MobileHost(hostOS) || release.Runtime != "native" || release.OS != hostOS || release.Arch != hostArch || !modulehub.ModuleTargetMatches(release, hostOS, hostArch) {
			continue
		}
		if !modulehub.HashPattern.MatchString(release.SHA256) || release.Size <= 0 || release.Size > modulehub.MaxPackageBytes {
			return nil, fmt.Errorf("模块安装包校验信息无效")
		}
		if _, err := modulehub.ParseVersion(release.Version); err != nil {
			return nil, err
		}
		if prefer(release, newest) {
			copy := release
			newest = &copy
		}
		if checkModuleHostVersion(release.MinHostVersion) == nil && prefer(release, compatible) {
			copy := release
			compatible = &copy
		}
	}
	if compatible != nil {
		return compatible, nil
	}
	return newest, nil
}

func (d *Desktop) availableModules(ctx context.Context, base string) ([]StoreModule, error) {
	var catalog modulehub.Catalog
	query := "/modules?os=" + url.QueryEscape(runtime.GOOS) + "&arch=" + url.QueryEscape(runtime.GOARCH) + "&runtime=native"
	if e := storeJSON(ctx, base, query, &catalog); e != nil {
		return nil, e
	}
	if catalog.SchemaVersion != 1 {
		return nil, fmt.Errorf("不支持的模块服务协议")
	}
	installed := map[string]string{}
	// The online catalog only needs versions; avoid reading and encoding every
	// installed module's cover, hero and icon just to check for updates.
	for _, directory := range moduleDirectories(externalModulesRoot()) {
		if pkg, err := loadCatalogModulePackage(directory); err == nil {
			installed[pkg.Manifest.ID] = pkg.Manifest.Version
		} else {
			// A broken installation still has a version and can be repaired by
			// an update. This path reads labels only, without loading artwork.
			raw, readErr := os.ReadFile(filepath.Join(directory, "module.json"))
			var labels struct {
				ID      string `json:"id"`
				Version string `json:"version"`
			}
			if readErr == nil && json.Unmarshal([]byte(strings.TrimPrefix(string(raw), "\ufeff")), &labels) == nil && externalModuleIDPattern(labels.ID) {
				installed[labels.ID] = labels.Version
			}
		}
	}
	out := make([]StoreModule, 0, len(catalog.Modules))
	if len(catalog.Modules) > 1000 {
		return nil, fmt.Errorf("模块目录过大")
	}
	for _, item := range catalog.Modules {
		if !modulehub.IDPattern.MatchString(item.ID) {
			return nil, fmt.Errorf("模块 ID 无效")
		}
		latest, e := selectStoreModuleRelease(item, runtime.GOOS, runtime.GOARCH)
		if e != nil {
			return nil, e
		}
		if latest == nil {
			continue
		}
		download, e := resolveStoreURL(base, latest.DownloadURL)
		if e != nil {
			return nil, e
		}
		latest.DownloadURL = download
		cover := ""
		if item.CoverURL != "" {
			cover, e = resolveStoreImageURL(base, item.CoverURL)
			if e != nil {
				return nil, e
			}
		}
		entry := StoreModule{TitleIDs: item.TitleIDs, ModuleFeatures: item.ModuleFeatures, Category: item.Category, Featured: item.Featured, Verified: item.Verified, ID: item.ID, Name: item.Name, Description: item.Description, Authors: item.Authors, Language: item.Language, Homepage: item.Homepage, CoverURL: cover, Platforms: item.Platforms, Release: *latest, InstalledVersion: installed[item.ID]}
		entry.Publisher, entry.Rating = item.Publisher, item.Rating
		entry.PCEditorTitle = pcEditorCatalogTitle(item.ID, item.Platforms, item.TitleIDs, item.WorkspaceMode)
		if entry.InstalledVersion != "" {
			if comparison, err := modulehub.CompareVersions(latest.Version, entry.InstalledVersion); err == nil {
				entry.UpdateAvailable = comparison > 0
			}
		}
		if p, err := getModulePrefs(item.ID); err == nil && p.Pinned {
			entry.CompatibilityError = "版本已锁定，可在模块管理中解锁"
		}
		if e := checkModuleHostVersion(latest.MinHostVersion); e != nil {
			entry.CompatibilityError = e.Error()
		}
		out = append(out, entry)
	}
	return out, nil
}
func (d *Desktop) GameDirectory() ([]modulehub.GameProfile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var profiles []modulehub.GameProfile
	if err := storeJSON(ctx, d.ModuleStoreSettings().URL, "/games", &profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

func (d *Desktop) AvailableModules() ([]StoreModule, error) {
	if modulehub.MobileHost(runtime.GOOS) {
		return []StoreModule{}, nil
	}
	return d.availableModules(context.Background(), d.ModuleStoreSettings().URL)
}

func (d *Desktop) OpenModuleSubmissionPage() error {
	return application.Get().Browser.OpenURL(modulehub.WebsiteOrigin + "/submit")
}
func (d *Desktop) CheckAppUpdate() (modulehub.AppUpdate, error) {
	return d.CheckUpdateChannel("stable")
}
func (d *Desktop) CheckUpdateChannel(channel string) (logResult modulehub.AppUpdate, logErr error) {
	defer d.logs.operation("update", "检查软件更新")(&logErr)
	if channel != "stable" && channel != "beta" {
		return modulehub.AppUpdate{}, fmt.Errorf("更新通道无效")
	}
	base := d.updateOrigin()
	var out modulehub.AppUpdate
	query := "/app-updates?channel=" + channel + "&current=" + url.QueryEscape(betaVersion) + "&os=" + runtime.GOOS + "&arch=" + runtime.GOARCH
	if d.storeOverride == "" {
		var e error
		out, e = modulehub.GitHubAppUpdate(context.Background(), betaVersion, channel, runtime.GOOS, runtime.GOARCH)
		if e != nil {
			return out, e
		}
	} else if e := storeJSON(context.Background(), base, query, &out); e != nil {
		return out, e
	}
	if out.Available {
		if out.Release == nil {
			return out, fmt.Errorf("更新信息缺少安装包")
		}
		r := out.Release
		if r.OS != runtime.GOOS || r.Arch != runtime.GOARCH || !modulehub.HashPattern.MatchString(r.SHA256) || r.Size <= 0 || r.Size > modulehub.MaxPackageBytes {
			return out, fmt.Errorf("软件更新校验信息无效")
		}
		if c, e := modulehub.CompareVersions(r.Version, betaVersion); e != nil || c <= 0 {
			return out, fmt.Errorf("软件更新版本无效")
		}
		if d.storeOverride != "" {
			target, e := resolveStoreURL(base, r.DownloadURL)
			if e != nil {
				return out, e
			}
			r.DownloadURL = target
		}
		if r.ArtifactType != "installer" && r.ArtifactType != "portable" {
			return out, fmt.Errorf("未知的软件更新类型")
		}
	}
	if out.Available && out.Release != nil {
		mode := "非强制更新"
		if out.Required {
			mode = "强制更新"
		}
		d.logs.info("update", "发现新版本", out.Release.Version, mode)
	} else {
		d.logs.info("update", "当前已是最新版本")
	}
	return out, nil
}
