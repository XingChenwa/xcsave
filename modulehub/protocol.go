// Package modulehub is the transport and package contract shared by the
// standalone distribution server and the desktop. It has no host dependencies.
package modulehub

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

const (
	ServiceOrigin = "https://api.xcsave.fun"
	WebsiteOrigin = "https://xcsave.fun"

	// Node 2 is an independent EdgeOne entry for the xcsave API and its own
	// browser authorization under /v3. It is deliberately a separate origin
	// and path so it cannot replace the original API or the website gateway,
	// and it never serves website or management pages.
	Node2Origin  = "https://savecdn.uuze.cn"
	Node2Host    = "savecdn.uuze.cn"
	Node2APIPath = "/v3"
)

// Selectable service-node preferences. "auto" keeps the original API first and
// the website gateway as its fallback; "edgeone" prefers the independent node 2
// while retaining the original routes as recovery paths.
const (
	ServiceNodeAuto     = "auto"
	ServiceNodeOfficial = "official"
	ServiceNodeEdgeOne  = "edgeone"
)

// Node2Service is the marker a genuine xcsave node 2 health response carries.
// It prevents another service hosted on savecdn.uuze.cn from being mistaken for
// the xcsave API during speed tests.
const Node2Service = "xcsave"

// Node2ResponseHeader identifies responses produced by the xcsave node 2
// handler. The desktop client uses it to distinguish a genuine xcsave API
// error from an EdgeOne/other-origin error page before deciding to fail over.
const (
	Node2ResponseHeader = "X-XCSave-Node"
	Node2ResponseValue  = "edgeone"
)

// APIBase keeps the public version prefix separate from the trusted origin.
// Isolated development servers and the original updater still speak v1.
func APIBase(origin string) string {
	origin = strings.TrimRight(origin, "/")
	if origin == ServiceOrigin {
		return origin + "/v2"
	}
	return origin + "/v1"
}

// SignInBase is the prefix of the browser-facing sign-in addresses for an API
// origin. In production they live on the website, which hands every request
// to the API; an isolated single-origin server keeps them under /v1.
func SignInBase(api string) string {
	if api == ServiceOrigin {
		return WebsiteOrigin
	}
	return APIBase(api)
}

type Author struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

func (a *Author) UnmarshalJSON(data []byte) error {
	var name string
	if json.Unmarshal(data, &name) == nil {
		a.Name = name
		return nil
	}
	type plain Author
	return json.Unmarshal(data, (*plain)(a))
}

type Localized struct {
	Zh string `json:"zh,omitempty"`
	En string `json:"en,omitempty"`
}

func (l *Localized) UnmarshalJSON(data []byte) error {
	var value string
	if json.Unmarshal(data, &value) == nil {
		l.Zh, l.En = value, value
		return nil
	}
	type plain Localized
	return json.Unmarshal(data, (*plain)(l))
}
func (l Localized) Display() string {
	if strings.TrimSpace(l.Zh) != "" {
		return strings.TrimSpace(l.Zh)
	}
	return strings.TrimSpace(l.En)
}

type Entry struct {
	Type       string            `json:"type"`
	Transport  string            `json:"transport,omitempty"`
	WebRoot    string            `json:"webRoot,omitempty"`
	WebAssets  string            `json:"webAssets,omitempty"`
	Command    string            `json:"command,omitempty"`
	Args       []string          `json:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	WorkingDir string            `json:"workingDir,omitempty"`
	URL        string            `json:"url,omitempty"`
	OpenMode   string            `json:"openMode,omitempty"`
}
type Assets struct {
	Cover string `json:"cover,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Hero  string `json:"hero,omitempty"`
}
type Manifest struct {
	Hosts       []string `json:"hosts,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	ModuleFeatures
	SchemaVersion  int       `json:"schemaVersion"`
	APIVersion     int       `json:"apiVersion"`
	ID             string    `json:"id"`
	Version        string    `json:"version"`
	MinHostVersion string    `json:"minHostVersion,omitempty"`
	Name           Localized `json:"name"`
	ShortName      Localized `json:"shortName,omitempty"`
	Description    Localized `json:"description,omitempty"`
	Authors        []Author  `json:"authors"`
	Language       string    `json:"language,omitempty"`
	Homepage       string    `json:"homepage,omitempty"`
	License        string    `json:"license,omitempty"`
	Platforms      []string  `json:"platforms"`
	TitleIDs       []string  `json:"titleIds,omitempty"`
	Entry          Entry     `json:"entry"`
	UI             string    `json:"ui,omitempty"`
	Assets         Assets    `json:"assets,omitempty"`
}

type Release struct {
	SourceURL      string   `json:"sourceUrl,omitempty"`
	Runtime        string   `json:"runtime,omitempty"`
	Hosts          []string `json:"hosts,omitempty"`
	Key            string   `json:"key"`
	Version        string   `json:"version"`
	OS             string   `json:"os"`
	Arch           string   `json:"arch"`
	MinHostVersion string   `json:"minHostVersion,omitempty"`
	DownloadURL    string   `json:"downloadUrl"`
	SHA256         string   `json:"sha256"`
	Size           int64    `json:"size"`
	PublishedAt    int64    `json:"publishedAt"`
	Changelog      string   `json:"changelog,omitempty"`
	ArtifactType   string   `json:"artifactType,omitempty"` // installer or portable
}
type Module struct {
	Hosts []string `json:"hosts,omitempty"`
	ModuleFeatures
	Publisher   *CommunityProfile `json:"publisher,omitempty"`
	Rating      ModuleRating      `json:"rating"`
	Category    string            `json:"category,omitempty"`
	Featured    int               `json:"featured,omitempty"`
	Verified    bool              `json:"verified,omitempty"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Authors     []Author          `json:"authors"`
	Language    string            `json:"language,omitempty"`
	Homepage    string            `json:"homepage,omitempty"`
	License     string            `json:"license,omitempty"`
	Platforms   []string          `json:"platforms"`
	TitleIDs    []string          `json:"titleIds,omitempty"`
	CoverURL    string            `json:"coverUrl,omitempty"`
	IconURL     string            `json:"iconUrl,omitempty"`
	Releases    []Release         `json:"releases"`
}
type Catalog struct {
	SchemaVersion int      `json:"schemaVersion"`
	Modules       []Module `json:"modules"`
}
type AppUpdate struct {
	Required       bool     `json:"required,omitempty"`
	Minimum        string   `json:"minimum,omitempty"`
	Channel        string   `json:"channel,omitempty"`
	Available      bool     `json:"available"`
	CurrentVersion string   `json:"currentVersion"`
	Release        *Release `json:"release,omitempty"`
}

var IDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,47}$`)
var HashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ValidateManifest(m Manifest) error {
	if len(m.Permissions) > 32 {
		return fmt.Errorf("权限声明最多 32 项")
	}
	for _, name := range m.Permissions {
		if strings.TrimSpace(name) == "" || len([]rune(name)) > 96 || strings.ContainsAny(name, "\r\n\x00") {
			return fmt.Errorf("权限声明无效")
		}
	}
	if m.SchemaVersion != 1 || m.APIVersion != 2 {
		return fmt.Errorf("需要 schemaVersion=1、apiVersion=2")
	}
	if !IDPattern.MatchString(m.ID) {
		return fmt.Errorf("模块 ID 无效")
	}
	if _, err := ParseVersion(m.Version); err != nil {
		return err
	}
	if m.MinHostVersion != "" {
		if _, err := ParseVersion(m.MinHostVersion); err != nil {
			return err
		}
	}
	if m.Name.Display() == "" {
		return fmt.Errorf("缺少模块名称")
	}
	if len(m.Authors) == 0 {
		return fmt.Errorf("发布包必须在 authors 中声明作者")
	}
	for _, author := range m.Authors {
		if strings.TrimSpace(author.Name) == "" || len(author.Name) > 160 {
			return fmt.Errorf("作者名字不能为空或超过 160 字节")
		}
		if author.URL != "" {
			if err := ValidateWebURL(author.URL); err != nil {
				return fmt.Errorf("作者链接：%w", err)
			}
		}
	}
	if len(m.Platforms) == 0 {
		return fmt.Errorf("缺少 platforms")
	}
	if err := m.ModuleFeatures.Validate(m.Platforms, m.TitleIDs); err != nil {
		return err
	}
	if err := ValidateModuleEntry(m.Entry, m.Hosts, m.MinHostVersion); err != nil {
		return err
	}
	if _, err := ResolveModuleUI(m.UI, m.Entry, m.MinHostVersion); err != nil {
		return err
	}
	if m.Homepage != "" {
		if err := ValidateWebURL(m.Homepage); err != nil {
			return err
		}
	}
	return nil
}

// ResolveModuleUI is shared by publication and local module discovery.
func ResolveModuleUI(ui string, entry Entry, minimum string) (string, error) {
	mode, err := ModuleUI(ui, entry)
	if err != nil {
		return "", err
	}
	if mode == "editor" || mode == "form" {
		const minVersion = "0.1.0"
		if comparison, err := CompareVersions(minimum, minVersion); err != nil || comparison < 0 {
			return "", fmt.Errorf("%s 模块需要 minHostVersion 至少为 %s", mode, minVersion)
		}
	}
	if mode == "web" && entry.Type == "wasm" {
		if comparison, err := CompareVersions(minimum, PortableWebMinHost); err != nil || comparison < 0 {
			return "", fmt.Errorf("WASM 网页模块需要 minHostVersion 至少为 %s", PortableWebMinHost)
		}
	}
	return mode, nil
}

// ModuleUI normalizes legacy browser declarations to the embedded presentation.
// No presentation mode can request the system browser.
func ModuleUI(ui string, entry Entry) (string, error) {
	if entry.Type == "wasm" {
		if entry.WebRoot != "" {
			if ui != "web" || entry.OpenMode == "none" || entry.URL != "" {
				return "", fmt.Errorf("WASM 网页模块使用 ui=web 和 entry.webRoot，不需要 URL")
			}
			return "web", nil
		}
		if (ui != "form" && ui != "editor") || entry.OpenMode == "none" || entry.URL != "" {
			return "", fmt.Errorf("WASM 模块使用 ui=form/editor，网页模块需声明 webRoot")
		}
		return ui, nil
	}
	if entry.OpenMode != "" && entry.OpenMode != "embedded" && entry.OpenMode != "browser" && entry.OpenMode != "none" {
		return "", fmt.Errorf("entry.openMode 只支持 embedded/none（browser 为旧版内嵌别名）")
	}
	if ui != "" && ui != "external" && ui != "web" && ui != "form" && ui != "editor" && ui != "none" {
		return "", fmt.Errorf("ui 只支持 editor/form/web/none")
	}
	if (ui == "form" || ui == "editor" || ui == "web") && entry.OpenMode == "none" {
		return "", fmt.Errorf("有界面的模块不能使用 openMode=none")
	}
	if entry.OpenMode == "none" || ui == "none" || (ui == "" && entry.URL == "") || (ui == "external" && entry.URL == "") {
		return "none", nil
	}
	if ui == "" || ui == "external" {
		ui = "web"
	}
	if err := ValidateModuleURL(entry.URL, ui == "form" || ui == "editor"); err != nil {
		return "", err
	}
	return ui, nil
}

func ValidateModuleURL(value string, localOnly bool) error {
	if strings.Contains(strings.ToLower(value), "{bridgetoken}") {
		return fmt.Errorf("模块界面地址不能包含 Bridge 令牌")
	}
	u, err := url.Parse(strings.ReplaceAll(value, "{port}", "1"))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("模块界面需要不含凭据的 HTTP(S) 地址")
	}
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if !local && (localOnly || u.Scheme != "https") {
		return fmt.Errorf("标准编辑器与表单接口限本机回环地址，远程网页必须使用 HTTPS")
	}
	return nil
}
func ValidateWebURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("需要不含凭据的 HTTP(S) 地址")
	}
	return nil
}
