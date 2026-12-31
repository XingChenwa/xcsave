package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"xcsave/modulehub"
)

// External modules let a developer ship their own UI/backend without adding
// compiled Go code to the host. The host scans module packages from
// XCSAVE_MODULES_DIR (or the data directory's modules/ folder), shows them in
// the game library, launches their backend with Host Bridge/workspace env and
// presents their UI inside the host. The module backend owns
// all game-specific editing; the host only owns PS5 transport, workspaces,
// Bridge and launching.
type externalModuleManifest struct {
	Hosts []string `json:"hosts,omitempty"`
	modulehub.ModuleFeatures
	SchemaVersion  int                  `json:"schemaVersion"`
	APIVersion     int                  `json:"apiVersion"`
	MinHostVersion string               `json:"minHostVersion,omitempty"`
	ID             string               `json:"id"`
	Version        string               `json:"version"`
	Name           externalLocalized    `json:"name"`
	ShortName      externalLocalized    `json:"shortName"`
	Subtitle       externalLocalized    `json:"subtitle"`
	Description    externalLocalized    `json:"description"`
	Platforms      []string             `json:"platforms"`
	TitleIDs       []string             `json:"titleIds,omitempty"`
	Entry          externalModuleEntry  `json:"entry"`
	UI             string               `json:"ui,omitempty"`
	Assets         externalModuleAssets `json:"assets,omitempty"`
	Permissions    []string             `json:"permissions,omitempty"`
	Docs           string               `json:"docs,omitempty"`
	CategoryCount  int                  `json:"categoryCount,omitempty"`
	Metadata       map[string]any       `json:"metadata,omitempty"`
	Authors        []modulehub.Author   `json:"authors,omitempty"`
	Language       string               `json:"language,omitempty"`
	Homepage       string               `json:"homepage,omitempty"`
}

type externalModuleEntry struct {
	Type                string            `json:"type"`
	Transport           string            `json:"transport,omitempty"`
	WebRoot             string            `json:"webRoot,omitempty"`
	WebAssets           string            `json:"webAssets,omitempty"`
	Command             string            `json:"command,omitempty"`
	Args                []string          `json:"args,omitempty"`
	Env                 map[string]string `json:"env,omitempty"`
	WorkingDir          string            `json:"workingDir,omitempty"`
	URL                 string            `json:"url,omitempty"`
	OpenMode            string            `json:"openMode,omitempty"`
	ReadyTimeoutSeconds int               `json:"readyTimeoutSeconds,omitempty"`
}

type externalModuleAssets struct {
	Cover string `json:"cover,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Hero  string `json:"hero,omitempty"`
}

// externalLocalized accepts either a plain string or {"zh": "...", "en": "..."}.
type externalLocalized struct {
	Zh string
	En string
}

func (l *externalLocalized) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return err
		}
		l.Zh, l.En = value, value
		return nil
	}
	var value struct {
		Zh string `json:"zh"`
		En string `json:"en"`
	}
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return err
	}
	l.Zh, l.En = value.Zh, value.En
	return nil
}

func (l externalLocalized) display() string {
	if strings.TrimSpace(l.Zh) != "" {
		return strings.TrimSpace(l.Zh)
	}
	return strings.TrimSpace(l.En)
}

// ExternalModuleInfo is the frontend/Bridge view of one external module.
type ExternalModuleInfo struct {
	Bundled  bool `json:"bundled,omitempty"`
	Disabled bool `json:"disabled"`
	Pinned   bool `json:"pinned"`
	modulehub.ModuleFeatures
	HeroDataURL    string             `json:"heroDataUrl,omitempty"`
	Authors        []modulehub.Author `json:"authors"`
	Language       string             `json:"language,omitempty"`
	Homepage       string             `json:"homepage,omitempty"`
	Kind           string             `json:"kind"`
	Compatible     bool               `json:"compatible"`
	CategoryCount  int                `json:"categoryCount"`
	SaveExtensions []string           `json:"saveExtensions"`
	ID             string             `json:"id"`
	Version        string             `json:"version"`
	Name           string             `json:"name"`
	ShortName      string             `json:"shortName"`
	Subtitle       string             `json:"subtitle,omitempty"`
	Description    string             `json:"description,omitempty"`
	Platforms      []string           `json:"platforms"`
	TitleIDs       []string           `json:"titleIds,omitempty"`
	UI             string             `json:"ui,omitempty"`
	Permissions    []string           `json:"permissions,omitempty"`
	ModuleDocs     string             `json:"moduleDocs,omitempty"`
	CoverDataURL   string             `json:"coverDataUrl,omitempty"`
	IconDataURL    string             `json:"iconDataUrl,omitempty"`
	URL            string             `json:"url,omitempty"`
	Status         string             `json:"status"`
	Running        bool               `json:"running"`
	Error          string             `json:"error,omitempty"`
	LogTail        string             `json:"logTail,omitempty"`
	WorkspaceID    string             `json:"workspaceId,omitempty"`
	PCEditorTitle  string             `json:"pcEditorTitle,omitempty"`
}

type externalModulePackage struct {
	Dir      string
	Manifest externalModuleManifest
}

type externalModuleRun struct {
	native        http.Handler
	portable      *portableModule
	cmd           *exec.Cmd
	stdin         io.WriteCloser
	url           string
	openURL       bool
	starting      bool
	readyError    string
	workspaceID   string
	startedAt     time.Time
	done          chan struct{}
	err           error
	stopping      bool
	cancelOpen    context.CancelFunc
	ctx           context.Context
	ui            string
	name          string
	sessionID     string
	token         string
	formMu        sync.Mutex
	initialForm   *modulehub.FormDocument // validated startup response, consumed once under formMu
	editorPaths   map[string]string       // exact native picker approvals, scoped to this process/session
	mobileExports map[string]string       // approved guest export path -> app-owned host path
}

type externalModuleRuntime struct {
	operations sync.Mutex
	mu         sync.Mutex
	running    map[string]*externalModuleRun
	lastErr    map[string]string
	openUI     func(ModuleUIPresentation) error
	closeUI    func(string, string)
}

func newExternalModuleRuntime() *externalModuleRuntime {
	return &externalModuleRuntime{
		running: make(map[string]*externalModuleRun),
		lastErr: make(map[string]string),
		openUI:  emitModuleUI,
		closeUI: emitModuleUIClosed,
	}
}

func externalModulesRoot() string {
	if runtime.GOOS == "ios" {
		return filepath.Join(accountDataDir(), "bundled-modules", betaVersion)
	}
	if raw := strings.TrimSpace(os.Getenv("XCSAVE_MODULES_DIR")); raw != "" {
		return raw
	}
	return filepath.Join(accountDataDir(), "modules")
}

func (d *Desktop) externalRuntime() *externalModuleRuntime {
	d.externalMu.Lock()
	defer d.externalMu.Unlock()
	if d.external == nil {
		d.external = newExternalModuleRuntime()
	}
	return d.external
}

func externalModuleIDPattern(id string) bool {
	if len(id) < 2 || len(id) > 48 {
		return false
	}
	for index, r := range id {
		if index == 0 {
			if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') {
				return false
			}
			continue
		}
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func loadExternalModulePackage(dir string) (externalModulePackage, error) {
	manifestPath := filepath.Join(dir, "module.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return externalModulePackage{}, err
	}
	var manifest externalModuleManifest
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &manifest); err != nil {
		return externalModulePackage{}, fmt.Errorf("module.json 无效：%w", err)
	}
	if manifest.SchemaVersion != 1 {
		return externalModulePackage{}, fmt.Errorf("不支持的 schemaVersion %d", manifest.SchemaVersion)
	}
	if manifest.APIVersion != 2 {
		return externalModulePackage{}, fmt.Errorf("不支持的 apiVersion %d（需要 2）", manifest.APIVersion)
	}
	if err := checkModuleHostVersion(manifest.MinHostVersion); err != nil {
		return externalModulePackage{}, err
	}
	if !externalModuleIDPattern(manifest.ID) {
		return externalModulePackage{}, fmt.Errorf("模块 id 无效：%q", manifest.ID)
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return externalModulePackage{}, fmt.Errorf("模块缺少 version")
	}
	if manifest.Name.display() == "" {
		return externalModulePackage{}, fmt.Errorf("模块缺少 name")
	}
	if len(manifest.Platforms) == 0 {
		return externalModulePackage{}, fmt.Errorf("模块缺少 platforms")
	}
	if err := manifest.ModuleFeatures.Validate(manifest.Platforms, manifest.TitleIDs); err != nil {
		return externalModulePackage{}, err
	}
	entry := manifest.Entry
	if entry.Type == "" {
		entry.Type = "external"
	}
	sharedEntry := modulehub.Entry{Type: entry.Type, Transport: entry.Transport, WebRoot: entry.WebRoot, WebAssets: entry.WebAssets, Command: entry.Command, Args: entry.Args, Env: entry.Env, URL: entry.URL, WorkingDir: entry.WorkingDir, OpenMode: entry.OpenMode}
	if err := modulehub.ValidateModuleEntry(sharedEntry, manifest.Hosts, manifest.MinHostVersion); err != nil {
		return externalModulePackage{}, err
	}
	if err := modulehub.ModuleHostCompatible(sharedEntry, manifest.Hosts, runtime.GOOS); err != nil {
		return externalModulePackage{}, err
	}
	if strings.TrimSpace(entry.Command) == "" && strings.TrimSpace(entry.URL) == "" {
		return externalModulePackage{}, fmt.Errorf("模块 entry 至少需要 command 或 url")
	}
	if entry.Type == "external" {
		if err := checkNativeModuleExecutable(dir, strings.TrimSpace(entry.Command), runtime.GOOS, runtime.GOARCH); err != nil {
			return externalModulePackage{}, err
		}
		if err := checkModulePlatform(dir, strings.TrimSpace(entry.Command)); err != nil {
			return externalModulePackage{}, err
		}
	}
	mode, err := modulehub.ResolveModuleUI(manifest.UI, sharedEntry, manifest.MinHostVersion)
	if err != nil {
		return externalModulePackage{}, err
	}
	manifest.UI = mode
	if entry.OpenMode == "" || entry.OpenMode == "browser" {
		entry.OpenMode = "embedded"
	}
	if entry.ReadyTimeoutSeconds < 0 || entry.ReadyTimeoutSeconds > 120 {
		return externalModulePackage{}, fmt.Errorf("entry.readyTimeoutSeconds 超出范围")
	}
	if entry.WorkingDir != "" {
		resolved, err := resolveExternalModulePath(dir, entry.WorkingDir)
		if err != nil {
			return externalModulePackage{}, fmt.Errorf("entry.workingDir 无效：%w", err)
		}
		if info, statErr := os.Stat(resolved); statErr != nil || !info.IsDir() {
			return externalModulePackage{}, fmt.Errorf("entry.workingDir 不存在")
		}
	}
	for _, asset := range []string{manifest.Assets.Cover, manifest.Assets.Icon, manifest.Assets.Hero} {
		if asset == "" {
			continue
		}
		if _, err := resolveExternalModulePath(dir, asset); err != nil {
			return externalModulePackage{}, fmt.Errorf("模块资产路径无效：%w", err)
		}
	}
	manifest.Entry = entry
	return externalModulePackage{Dir: dir, Manifest: manifest}, nil
}

func resolveExternalModulePath(moduleDir, relative string) (string, error) {
	relative = strings.TrimSpace(relative)
	if relative == "" {
		return "", fmt.Errorf("路径为空")
	}
	normalized := strings.ReplaceAll(relative, "\\", "/")
	if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
		return "", fmt.Errorf("必须是模块目录内的相对路径：%s", relative)
	}
	absolute, err := filepath.Abs(filepath.Join(moduleDir, filepath.FromSlash(normalized)))
	if err != nil {
		return "", err
	}
	base, err := filepath.Abs(moduleDir)
	if err != nil {
		return "", err
	}
	relation, err := filepath.Rel(base, absolute)
	if err != nil || relation == ".." || strings.HasPrefix(relation, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("路径不能越出模块目录：%s", relative)
	}
	return absolute, nil
}

func scanExternalModulePackages(root string) []externalModulePackage {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	packages := make([]externalModulePackage, 0)
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		pkg, loadErr := loadExternalModulePackage(filepath.Join(root, name))
		if loadErr != nil {
			continue
		}
		packages = append(packages, pkg)
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Manifest.ID < packages[j].Manifest.ID })
	return packages
}

func externalAssetDataURL(moduleDir, relative string) string {
	if strings.TrimSpace(relative) == "" {
		return ""
	}
	path, err := resolveExternalModulePath(moduleDir, relative)
	if err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 2<<20 {
		return ""
	}
	if data, found := cachedModuleArtwork(path, info); found {
		return data
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil || len(raw) == 0 || len(raw) > 2<<20 {
		return ""
	}
	contentType := http.DetectContentType(raw)
	if strings.HasPrefix(contentType, "text/plain") || strings.HasPrefix(contentType, "application/octet-stream") {
		lower := strings.ToLower(path)
		switch {
		case strings.HasSuffix(lower, ".svg"):
			contentType = "image/svg+xml"
		case strings.HasSuffix(lower, ".png"):
			contentType = "image/png"
		case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
			contentType = "image/jpeg"
		case strings.HasSuffix(lower, ".webp"):
			contentType = "image/webp"
		}
	}
	data := "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(raw)
	rememberModuleArtwork(path, info, data)
	return data
}

func (d *Desktop) externalModuleInfo(pkg externalModulePackage) ExternalModuleInfo {
	manifest := pkg.Manifest
	info := ExternalModuleInfo{
		Authors:        manifest.Authors,
		Language:       manifest.Language,
		Homepage:       manifest.Homepage,
		Kind:           "external",
		Compatible:     true,
		CategoryCount:  manifest.CategoryCount,
		SaveExtensions: []string{},
		ID:             manifest.ID,
		Version:        manifest.Version,
		Name:           manifest.Name.display(),
		ShortName:      manifest.ShortName.display(),
		Subtitle:       manifest.Subtitle.display(),
		Description:    manifest.Description.display(),
		Platforms:      append([]string(nil), manifest.Platforms...),
		TitleIDs:       append([]string(nil), manifest.TitleIDs...),
		UI:             manifest.UI,
		Permissions:    append([]string(nil), manifest.Permissions...),
		ModuleDocs:     manifest.Docs,
		ModuleFeatures: manifest.ModuleFeatures,
		PCEditorTitle:  pcEditorFor(manifest),
		HeroDataURL:    externalAssetDataURL(pkg.Dir, manifest.Assets.Hero),
		CoverDataURL:   externalAssetDataURL(pkg.Dir, manifest.Assets.Cover),
		IconDataURL:    externalAssetDataURL(pkg.Dir, manifest.Assets.Icon),
		URL:            strings.TrimSpace(manifest.Entry.URL),
		Status:         "stopped",
	}
	if p, e := getModulePrefs(manifest.ID); e != nil {
		info.Compatible = false
		info.Error = e.Error()
	} else {
		info.Pinned = p.Pinned
		if p.Disabled {
			info.Compatible = false
			info.Disabled = true
			info.Status = "disabled"
			info.Error = "已在模块管理中停用"
		}
	}
	if info.ShortName == "" {
		info.ShortName = info.Name
	}
	if info.UI == "" {
		info.UI = "external"
	}
	if manifest.Entry.Type == "wasm" {
		info.Compatible = false
		info.Status = "incompatible"
		info.Error = "此模块使用已停用的通用运行层，请安装当前系统的原生版本"
	}
	if manifest.Entry.Type == "native" {
		info.Bundled = true
	}
	runtime := d.externalRuntime()
	runtime.mu.Lock()
	run := runtime.running[manifest.ID]
	lastErr := runtime.lastErr[manifest.ID]
	defer runtime.mu.Unlock()
	if run != nil {
		info.Running = true
		info.Status = "running"
		info.WorkspaceID = run.workspaceID
		info.URL = run.url
		if run.starting {
			info.Status = "starting"
		}
		if run.readyError != "" {
			info.Status = "error"
			info.Error = run.readyError
		}
		if run.portable != nil {
			if err := run.portable.failure(); err != nil {
				info.Status = "error"
				info.Error = err.Error()
			}
		}
	} else if lastErr != "" {
		info.Status = "error"
		info.Error = lastErr
	}
	return info
}

// ExternalModules lists installed external module packages and their runtime
// status. Invalid packages are skipped; the host does not execute anything
// during discovery.
func (d *Desktop) ExternalModules() []ExternalModuleInfo {
	if runtime.GOOS == "ios" {
		return d.ModuleCatalog()
	}
	packages := hostModulePackages()
	modules := make([]ExternalModuleInfo, 0, len(packages))
	for _, pkg := range packages {
		modules = append(modules, d.externalModuleInfo(pkg))
	}
	return modules
}

func replaceExternalPlaceholders(value string, replacements map[string]string) string {
	for key, replacement := range replacements {
		value = strings.ReplaceAll(value, "{"+key+"}", replacement)
	}
	return value
}

func freeLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func externalWorkspaceMatches(manifest externalModuleManifest, workspace RawWorkspaceManifest) bool {
	if len(manifest.TitleIDs) == 0 {
		return true
	}
	for _, title := range workspace.Titles {
		for _, id := range manifest.TitleIDs {
			if strings.TrimSpace(id) != "" && strings.EqualFold(strings.TrimSpace(id), strings.TrimSpace(title.TitleID)) {
				return true
			}
		}
	}
	return false
}

func (d *Desktop) selectExternalWorkspace(manifest externalModuleManifest, workspaceID string) (RawWorkspaceManifest, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	ps5 := len(manifest.Platforms) == 0
	for _, p := range manifest.Platforms {
		if p == "ps5" {
			ps5 = true
		}
	}
	if workspaceID == "" {
		if manifest.WorkspaceMode == "required" || (manifest.WorkspaceMode == "" && ps5 && len(manifest.TitleIDs) > 0 && manifest.UI != "none") {
			return RawWorkspaceManifest{}, fmt.Errorf("请先选择要处理的存档副本")
		}
		// Never guess which local backup belongs to an unbound launch.
		return RawWorkspaceManifest{}, nil
	}
	if pcRecordID.MatchString(workspaceID) {
		title := pcEditorFor(manifest)
		if title == "" && !supportsPCModule(manifest.Platforms, manifest.TitleIDs, manifest.WorkspaceMode) {
			return RawWorkspaceManifest{}, fmt.Errorf("此模块不支持 GTA6 PC 存档")
		}
		m, err := d.pcWorkspace(workspaceID, manifest.ID)
		if err == nil && ((len(m.Images) > 0) != (title != "") || (title != "" && m.Images[0].TitleID != title)) {
			return RawWorkspaceManifest{}, fmt.Errorf("模块已变更，请重新创建存档副本")
		}
		return m, err
	}
	if manifest.WorkspaceMode == "none" || !ps5 {
		return RawWorkspaceManifest{}, fmt.Errorf("此模块不接收 PS5 工作区")
	}
	workspace, err := d.ps5transfer.rawWorkspaceByID(workspaceID)
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	if !externalWorkspaceMatches(manifest, workspace) {
		return RawWorkspaceManifest{}, fmt.Errorf("该编辑器不支持所选存档的 Title ID，请重新选择")
	}
	return workspace, nil
}

func tailExternalLog(path string, limit int) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ""
	}
	size := info.Size()
	if size > int64(limit) {
		size = int64(limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	if _, err := file.Seek(-size, io.SeekEnd); err != nil {
		return ""
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// LaunchExternalModule starts the module's backend (if configured), injects
// Host Bridge/workspace environment variables, and opens its external UI URL in
// the host's embedded UI. Game-specific editing stays entirely in the module.
func (d *Desktop) LaunchExternalModule(id, workspaceID string) (logResult ExternalModuleInfo, logErr error) {
	defer func() { d.logs.failure("module", "启动模块", logErr) }()
	id = strings.TrimSpace(id)
	if id == "" {
		return ExternalModuleInfo{}, fmt.Errorf("缺少模块 id")
	}
	runtime := d.externalRuntime()
	runtime.operations.Lock()
	defer runtime.operations.Unlock()
	prefs, err := getModulePrefs(id)
	if err != nil {
		return ExternalModuleInfo{}, err
	}
	if prefs.Disabled {
		return ExternalModuleInfo{}, fmt.Errorf("模块已停用")
	}
	if d.MobileAccessStatus().RootRequired && !mobileRootGranted.Load() {
		return ExternalModuleInfo{}, fmt.Errorf("安卓存档功能需要 Root，请先在设置中检查并请求 Root 授权")
	}
	packages := hostModulePackages()
	var selected *externalModulePackage
	for index := range packages {
		if packages[index].Manifest.ID == id {
			selected = &packages[index]
			break
		}
	}
	if selected == nil {
		for _, entry := range d.ModuleCatalog() {
			if entry.Kind == "external" && entry.ID == id && !entry.Compatible {
				return ExternalModuleInfo{}, fmt.Errorf("模块无法启动：%s", entry.Error)
			}
		}
		return ExternalModuleInfo{}, fmt.Errorf("找不到已接入模块 %q", id)
	}
	manifest := selected.Manifest
	if manifest.Entry.Type == "wasm" {
		return ExternalModuleInfo{}, fmt.Errorf("此模块使用已停用的通用运行层，请安装当前系统的原生版本")
	}
	if manifest.Entry.Type != "native" {
		if err := currentNativeModuleExecutable(selected.Dir, manifest); err != nil {
			return ExternalModuleInfo{}, err
		}
	}
	if err := checkModuleHostVersion(manifest.MinHostVersion); err != nil {
		return ExternalModuleInfo{}, err
	}
	runtime.mu.Lock()
	existing := runtime.running[id]
	var currentWorkspace, currentURL string
	var shouldOpen, starting bool
	if existing != nil {
		currentWorkspace, currentURL = existing.workspaceID, existing.url
		shouldOpen, starting = existing.openURL, existing.starting
	}
	runtime.mu.Unlock()
	if existing != nil {
		requested := strings.TrimSpace(workspaceID)
		if requested != "" && requested != currentWorkspace {
			if currentWorkspace == "" {
				currentWorkspace = "尚未关联存档"
			}
			return ExternalModuleInfo{}, fmt.Errorf("模块正在处理其他工作区（%s）。请先在模块中保存修改并停止模块，再打开工作区 %s", currentWorkspace, requested)
		}
		info := d.externalModuleInfo(*selected)
		if info.Error != "" {
			return info, fmt.Errorf("%s；请停止模块后重新启动", info.Error)
		}
		if currentURL != "" && shouldOpen && !starting {
			if err := runtime.openUI(modulePresentation(id, existing)); err != nil {
				return info, fmt.Errorf("无法打开模块界面：%w", err)
			}
		}
		return info, nil
	}

	workspace, err := d.selectExternalWorkspace(manifest, workspaceID)
	if err != nil {
		return ExternalModuleInfo{}, err
	}
	if workspace.ID != "" && workspace.Host != "pc" && len(workspace.Images) > 0 {
		if _, err = recordVersion(workspace, "模块启动前", false, nil); err != nil {
			return ExternalModuleInfo{}, err
		}
	}
	if manifest.Entry.Type == "native" {
		return d.launchNativeModule(*selected, workspace, prefs)
	}
	bridgeInfo, err := d.StartHostBridge()
	if err != nil {
		return ExternalModuleInfo{}, fmt.Errorf("Host Bridge 不可用：%w", err)
	}
	port, err := freeLoopbackPort()
	if err != nil {
		return ExternalModuleInfo{}, err
	}
	replacements := map[string]string{
		"bridgeUrl":     bridgeInfo.URL,
		"bridgeToken":   bridgeInfo.Token,
		"moduleDir":     selected.Dir,
		"dataDir":       accountDataDir(),
		"hostVersion":   betaVersion,
		"port":          fmt.Sprintf("%d", port),
		"workspaceId":   workspace.ID,
		"workspacePath": workspace.WorkspaceDir,
		"packPath":      workspace.PackPath,
	}
	workingDir := selected.Dir
	moduleDataDir := filepath.Join(accountDataDir(), "module-data", manifest.ID)
	if err := os.MkdirAll(moduleDataDir, 0o700); err != nil {
		return ExternalModuleInfo{}, err
	}
	if strings.TrimSpace(manifest.Entry.WorkingDir) != "" {
		if resolved, resolveErr := resolveExternalModulePath(selected.Dir, manifest.Entry.WorkingDir); resolveErr == nil {
			workingDir = resolved
		}
	}
	env := append([]string(nil), os.Environ()...)
	env = append(env,
		"XCSAVE_BRIDGE_URL="+bridgeInfo.URL,
		"XCSAVE_BRIDGE_TOKEN="+bridgeInfo.Token,
		"XCSAVE_MODULE_ID="+manifest.ID,
		"XCSAVE_MODULE_VERSION="+manifest.Version,
		"XCSAVE_MODULE_DIR="+selected.Dir,
		"XCSAVE_MODULE_DATA_DIR="+moduleDataDir,
		"XCSAVE_DATA_DIR="+accountDataDir(),
		"XCSAVE_HOST_VERSION="+betaVersion,
		"XCSAVE_PORT="+fmt.Sprintf("%d", port),
	)
	if workspace.ID != "" {
		env = append(env,
			"XCSAVE_WORKSPACE_ID="+workspace.ID,
			"XCSAVE_WORKSPACE_PATH="+workspace.WorkspaceDir,
			"XCSAVE_WORKSPACE_PACK="+workspace.PackPath,
		)
	}
	if workspace.Host == "pc" {
		env = append(env, "XCSAVE_WORKSPACE_PLATFORM=pc", "XCSAVE_WORKSPACE_TITLE_ID=GTA6")
	}
	sessionID, sessionToken, err := newModuleUISession()
	if err != nil {
		return ExternalModuleInfo{}, err
	}
	replacements["moduleToken"] = sessionToken
	for key, value := range manifest.Entry.Env {
		key = strings.TrimSpace(key)
		if key == "" || strings.ContainsAny(key, "=\x00") {
			continue
		}
		env = append(env, key+"="+replaceExternalPlaceholders(value, replacements))
	}

	uiURL := replaceExternalPlaceholders(strings.TrimSpace(manifest.Entry.URL), replacements)
	openUI := uiURL != "" && manifest.UI != "none"
	env = append(env, "XCSAVE_MODULE_TOKEN="+sessionToken, "XCSAVE_MODULE_CONFIG="+prefs.Config)
	identity := moduleLogIdentity(manifest.ID, manifest.Version)
	d.logs.info("module", "正在启动模块", identity)
	run := &externalModuleRun{
		url:         uiURL,
		openURL:     openUI,
		starting:    openUI,
		ui:          manifest.UI,
		name:        manifest.Name.display(),
		sessionID:   sessionID,
		token:       sessionToken,
		workspaceID: workspace.ID,
		startedAt:   time.Now(),
		done:        make(chan struct{}),
	}
	runCtx, runCancel := context.WithCancel(context.Background())
	run.cancelOpen = runCancel
	run.ctx = runCtx

	command := strings.TrimSpace(manifest.Entry.Command)
	if command != "" {
		resolvedCommand := command
		if strings.ContainsAny(command, `/\`) || strings.HasPrefix(command, ".") {
			candidate, pathErr := resolveExternalModulePath(selected.Dir, command)
			if pathErr != nil {
				runCancel()
				return ExternalModuleInfo{}, fmt.Errorf("模块 command 无效：%w", pathErr)
			}
			resolvedCommand = candidate
		} else if lookedUp, lookErr := lookupModuleTool(command); lookErr == nil {
			resolvedCommand = lookedUp
		}
		args := make([]string, 0, len(manifest.Entry.Args))
		for _, arg := range manifest.Entry.Args {
			args = append(args, replaceExternalPlaceholders(arg, replacements))
		}
		cmd := exec.Command(resolvedCommand, args...)
		cmd.Dir = workingDir
		cmd.Env = env
		stdout := &moduleLogWriter{logs: d.logs, identity: identity, stream: "stdout"}
		stderr := &moduleLogWriter{logs: d.logs, identity: identity, stream: "stderr"}
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		cmd.WaitDelay = 2 * time.Second
		cmd.SysProcAttr = externalModuleSysProcAttr()
		if stdin, stdinErr := cmd.StdinPipe(); stdinErr == nil {
			run.stdin = stdin
		}
		if err := cmd.Start(); err != nil {
			d.logs.failure("module", "启动模块进程", err)
			runCancel()
			runtime.mu.Lock()
			runtime.lastErr[id] = err.Error()
			runtime.mu.Unlock()
			return ExternalModuleInfo{}, fmt.Errorf("无法启动模块后端：%w", err)
		}
		run.cmd = cmd
		d.logs.info("module", "模块进程已启动", identity)
		runtime.mu.Lock()
		runtime.running[id] = run
		delete(runtime.lastErr, id)
		runtime.mu.Unlock()
		go func() {
			defer d.logs.observePanic("等待模块进程")
			waitErr := cmd.Wait()
			stdout.finish()
			stderr.finish()
			if run.ui == "web" && workspace.ID != "" && workspace.Host != "pc" {
				// The host cannot see individual writes made by a web process. Capture
				// the final workspace only after the child has completely exited.
				_, _ = recordVersion(workspace, "网页模块结束 · "+run.name, false, nil)
			}
			runtime.mu.Lock()
			if runtime.running[id] == run {
				delete(runtime.running, id)
			}
			if waitErr != nil && !run.stopping && runtime.running[id] == nil {
				runtime.lastErr[id] = fmt.Sprintf("模块后端已退出：%v", waitErr)
			}
			stopping := run.stopping
			runtime.mu.Unlock()
			d.logs.moduleExited(identity, waitErr, stopping)
			close(run.done)
			runCancel()
			runtime.closeUI(id, run.sessionID)
		}()
	} else {
		runtime.mu.Lock()
		runtime.running[id] = run
		delete(runtime.lastErr, id)
		runtime.mu.Unlock()
		close(run.done)
	}

	if openUI {
		go func() {
			timeout := time.Duration(manifest.Entry.ReadyTimeoutSeconds) * time.Second
			if timeout <= 0 {
				timeout = 20 * time.Second
			}
			readyURL, token := uiURL, ""
			if manifest.UI == "form" || manifest.UI == "editor" {
				readyURL, _ = moduleFormEndpoint(uiURL, manifest.UI)
				token = run.token
			}
			ready := waitModuleURL(runCtx, readyURL, timeout, token)
			var readyError string
			if !ready && runCtx.Err() == nil {
				readyError = "等待模块界面就绪超时，请查看模块日志或停止后重试"
			}
			runtime.operations.Lock()
			defer runtime.operations.Unlock()
			runtime.mu.Lock()
			current := runtime.running[id] == run && !run.stopping && runCtx.Err() == nil
			if current {
				run.starting = false
				run.readyError = readyError
				if readyError != "" {
					d.logs.add("error", "module", "模块界面未就绪", identity)
				}
			}
			runtime.mu.Unlock()
			if current && ready && readyError == "" {
				d.logs.info("module", "模块界面已就绪", identity)
				if err := runtime.openUI(modulePresentation(id, run)); err != nil {
					d.logs.failure("module", "打开模块界面", err)
					runtime.mu.Lock()
					if runtime.running[id] == run {
						run.readyError = fmt.Sprintf("无法打开模块界面：%v", err)
					}
					runtime.mu.Unlock()
				}
			}
		}()
	}
	return d.externalModuleInfo(*selected), nil
}

func waitExternalURL(ctx context.Context, url string, timeout time.Duration, immediate bool) bool {
	if immediate {
		return true
	}
	return waitModuleURL(ctx, url, timeout, "")
}
func waitModuleURL(ctx context.Context, url string, timeout time.Duration, token string) bool {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 1500 * time.Millisecond, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	if token != "" {
		client.Transport = formTransport()
		defer client.CloseIdleConnections()
	}
	for {
		if ctx.Err() != nil {
			return false
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err == nil {
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			response, doErr := client.Do(request)
			if doErr == nil {
				_ = response.Body.Close()
				if response.StatusCode == http.StatusOK || (token == "" && response.StatusCode >= 200 && response.StatusCode < 400) {
					return true
				}
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// StopExternalModule terminates a running module backend, including its
// process tree on Windows or dedicated process group on macOS.
func (d *Desktop) StopExternalModule(id string) ExternalModuleInfo {
	id = strings.TrimSpace(id)
	packages := hostModulePackages()
	runtime := d.externalRuntime()
	runtime.operations.Lock()
	defer runtime.operations.Unlock()
	runtime.mu.Lock()
	run := runtime.running[id]
	if run != nil {
		run.stopping = true
	}
	runtime.mu.Unlock()
	if run != nil {
		if run.cancelOpen != nil {
			run.cancelOpen()
		}
		if run.stdin != nil {
			_ = run.stdin.Close()
		}
		if run.cmd != nil && run.cmd.Process != nil {
			stopErr := killExternalModuleProcess(run.cmd.Process)
			// A process can exit on its own between closing stdin and the kill
			// request. Wait for cmd.Wait to establish its actual state.
			select {
			case <-run.done:
				stopErr = nil
			case <-time.After(3 * time.Second):
				if stopErr == nil {
					stopErr = fmt.Errorf("等待模块进程退出超时")
				}
			}
			if stopErr != nil {
				runtime.mu.Lock()
				if runtime.running[id] == run {
					run.stopping = false
					run.starting = false
					run.readyError = fmt.Sprintf("无法停止模块：%v", stopErr)
				}
				runtime.mu.Unlock()
				for _, pkg := range packages {
					if pkg.Manifest.ID == id {
						return d.externalModuleInfo(pkg)
					}
				}
				return ExternalModuleInfo{Kind: "external", ID: id, Running: true, Status: "error", Error: stopErr.Error()}
			}
		}
		runtime.mu.Lock()
		needsClose := runtime.running[id] == run
		if needsClose {
			delete(runtime.running, id)
		}
		runtime.mu.Unlock()
		if needsClose {
			runtime.closeUI(id, run.sessionID)
		}
	}
	for _, pkg := range packages {
		if pkg.Manifest.ID == id {
			return d.externalModuleInfo(pkg)
		}
	}
	return ExternalModuleInfo{ID: id, Status: "stopped"}
}

// ExternalModuleStatus returns one installed module's current status.
func (d *Desktop) ExternalModuleStatus(id string) (ExternalModuleInfo, error) {
	id = strings.TrimSpace(id)
	for _, pkg := range hostModulePackages() {
		if pkg.Manifest.ID == id {
			return d.externalModuleInfo(pkg), nil
		}
	}
	return ExternalModuleInfo{}, fmt.Errorf("找不到已接入模块 %q", id)
}

// ShutdownExternalModules stops every external module started by this host.
func (d *Desktop) ShutdownExternalModules() {
	runtime := d.externalRuntime()
	runtime.operations.Lock()
	defer runtime.operations.Unlock()
	runtime.mu.Lock()
	runs := make(map[string]*externalModuleRun, len(runtime.running))
	for id, run := range runtime.running {
		run.stopping = true
		runs[id] = run
	}
	runtime.mu.Unlock()
	for id, run := range runs {
		if run.cancelOpen != nil {
			run.cancelOpen()
		}
		if run.stdin != nil {
			_ = run.stdin.Close()
		}
		if run.cmd != nil && run.cmd.Process != nil {
			_ = killExternalModuleProcess(run.cmd.Process)
		}
		runtime.mu.Lock()
		delete(runtime.running, id)
		runtime.mu.Unlock()
		runtime.closeUI(id, run.sessionID)
	}
}
