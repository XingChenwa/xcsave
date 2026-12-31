package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"xcsavebeta/gamemodule"
	"xcsavebeta/rawps5"
	"xcsavebeta/sfo"
)

const (
	rawWorkspaceDirName      = "workspace"
	rawWorkspaceManifestName = "workspace.json"
	rawImportPackRel         = "local/imported.zip"
	rawWorkspaceRel          = "local/workspace"
)

// RawWorkspaceImage maps one decrypted console savedata image in a Raw pack to
// its console entry and detected game title.
type RawWorkspaceImage struct {
	Index      int    `json:"index"`
	Prefix     string `json:"prefix"`
	Leaf       string `json:"leaf"`
	EntryID    int64  `json:"entryId"`
	TitleID    string `json:"titleId"`
	Title      string `json:"title,omitempty"`
	ModuleID   string `json:"moduleId,omitempty"`
	ModuleName string `json:"moduleName,omitempty"`
	Account    string `json:"account,omitempty"`
}

// RawWorkspaceTitle groups images/detected saves by game title.
type RawWorkspaceTitle struct {
	TitleID    string `json:"titleId"`
	Name       string `json:"name,omitempty"`
	ModuleID   string `json:"moduleId,omitempty"`
	ModuleName string `json:"moduleName,omitempty"`
	SaveCount  int    `json:"saveCount"`
	ImageCount int    `json:"imageCount"`
}

// RawWorkspaceManifest is written to <download>/local/workspace/workspace.json
// and returned through the Host Bridge. Files under image-NNN/<leaf>/ are
// edited by the user/module; local/imported.zip remains the untouched original
// pack used for diffing and PS5 return.
type RawWorkspaceManifest struct {
	TargetAccount  string              `json:"targetAccount,omitempty"`
	LocalOnly      bool                `json:"localOnly,omitempty"`
	Schema         int                 `json:"schema"`
	ID             string              `json:"id"`
	CreatedAt      int64               `json:"createdAt"`
	Host           string              `json:"host"`
	HostID         string              `json:"hostId"`
	HostName       string              `json:"hostName,omitempty"`
	Firmware       string              `json:"firmware"`
	Owner          string              `json:"owner"`
	OwnerName      string              `json:"ownerName,omitempty"`
	DownloadDir    string              `json:"downloadDir"`
	WorkspaceDir   string              `json:"workspaceDir"`
	PackPath       string              `json:"packPath"`
	Images         []RawWorkspaceImage `json:"images"`
	Titles         []RawWorkspaceTitle `json:"titles"`
	DecryptScope   string              `json:"decryptScope,omitempty"`
	OriginalSource string              `json:"originalSource,omitempty"`
}

type rawImageInput struct {
	Index      int
	Leaf       string
	EntryID    int64
	RemotePath string
	TitleID    string
	TitleName  string
}

// rawImageInputs derives image metadata in the same order as
// buildDecryptImageUploads (record.Files iteration, selected images only).
func rawImageInputs(record ps5DownloadRecord) []rawImageInput {
	if record.LocalOnly && len(record.Files) == 0 {
		// Local plaintext imports have no encrypted image to derive the leaf from.
		var inputs []rawImageInput
		for i, entry := range record.Entries {
			inputs = append(inputs, rawImageInput{Index: i, Leaf: entry.Path, EntryID: entry.ID, TitleID: entry.TitleID, TitleName: entry.TitleName})
		}
		return inputs
	}
	entries := make(map[int64]PS5TransferSave, len(record.Entries))
	for _, entry := range record.Entries {
		entries[entry.ID] = entry
	}
	input := make([]rawImageInput, 0)
	for _, file := range record.Files {
		if !record.editableImage(file) {
			continue
		}
		entry := entries[file.EntryID]
		input = append(input, rawImageInput{
			Index:      len(input),
			Leaf:       ps5UploadSafeLeaf(file.RemotePath),
			EntryID:    file.EntryID,
			RemotePath: file.RemotePath,
			TitleID:    strings.ToUpper(strings.TrimSpace(entry.TitleID)),
			TitleName:  strings.TrimSpace(entry.TitleName),
		})
	}
	return input
}

func rawWorkspaceID(downloadDir string) string {
	absolute, err := filepath.Abs(downloadDir)
	if err != nil {
		absolute = filepath.Clean(downloadDir)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(absolute))))
	return "ws-" + hex.EncodeToString(sum[:6])
}

func (m *ps5TransferManager) moduleRoute(titleID string) (string, string) {
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if titleID == "" {
		return "", ""
	}
	if m.moduleCatalog != nil {
		if module, ok := m.moduleCatalog.ByTitleID(titleID); ok {
			manifest := module.Manifest()
			name := strings.TrimSpace(manifest.Name.Zh)
			if name == "" {
				name = strings.TrimSpace(manifest.Name.En)
			}
			if name == "" {
				name = manifest.ID
			}
			return manifest.ID, name
		}
	}
	// External modules declare their own Title IDs; route the Raw workspace to
	// them so the UI/Bridge can hand the editing task directly to that module.
	for _, pkg := range scanExternalModulePackages(externalModulesRoot()) {
		for _, candidate := range pkg.Manifest.TitleIDs {
			if !strings.EqualFold(strings.TrimSpace(candidate), titleID) {
				continue
			}
			name := pkg.Manifest.Name.display()
			if name == "" {
				name = pkg.Manifest.ShortName.display()
			}
			if name == "" {
				name = pkg.Manifest.ID
			}
			return pkg.Manifest.ID, name
		}
	}
	return "", ""
}

func rawTitlesForStatus(manifest RawWorkspaceManifest) []PS5TransferTitle {
	titles := make([]PS5TransferTitle, 0, len(manifest.Titles))
	for _, title := range manifest.Titles {
		titles = append(titles, PS5TransferTitle{
			TitleID:    title.TitleID,
			Name:       title.Name,
			ModuleID:   title.ModuleID,
			ModuleName: title.ModuleName,
			SaveCount:  title.SaveCount,
			ImageCount: title.ImageCount,
		})
	}
	return titles
}

// importRawDownload builds the generic editable pack, extracts the workspace
// and writes workspace.json. It does not require any game module.
func (m *ps5TransferManager) importRawDownload(dir, packPath, decryptResult string, sourceNames, originalNames []string, record ps5DownloadRecord) (logResult RawWorkspaceManifest, logErr error) {
	defer m.logs.operation("workspace", "生成工作区", logScope(record.DecryptScope))(&logErr)
	buildPack := rawps5.BuildImportPack
	if record.DecryptScope == decryptSlot {
		buildPack = rawps5.BuildSingleSlotPack
	}
	if _, err := buildPack(decryptResult, packPath, sourceNames, originalNames); err != nil {
		return RawWorkspaceManifest{}, err
	}
	workspace, err := buildRawWorkspace(dir, packPath, record, rawImageInputs(record), m.moduleRoute)
	if err == nil {
		m.logs.info("workspace", "解密结果已导入", fmt.Sprintf("%d 个镜像 · %d 个游戏", len(workspace.Images), len(workspace.Titles)))
	}
	return workspace, err
}

// buildRawWorkspace extracts the imported pack into local/workspace, inspects
// each image's sce_sys/param.sfo, routes detected Title IDs to registered
// modules (optional), and writes workspace.json.
func buildRawWorkspace(downloadDir, packPath string, record ps5DownloadRecord, input []rawImageInput, route func(titleID string) (string, string)) (RawWorkspaceManifest, error) {
	return buildRawWorkspaceMode(downloadDir, packPath, record, input, route, false)
}

func buildRawWorkspaceMode(downloadDir, packPath string, record ps5DownloadRecord, input []rawImageInput, route func(titleID string) (string, string), legacy bool) (RawWorkspaceManifest, error) {
	downloadDir, err := filepath.Abs(downloadDir)
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	packPath, err = filepath.Abs(packPath)
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	workspaceDir := filepath.Join(downloadDir, filepath.FromSlash(rawWorkspaceRel))
	if _, err := os.Lstat(workspaceDir); !os.IsNotExist(err) {
		return RawWorkspaceManifest{}, fmt.Errorf("工作区已存在或无法访问，为保留修改不会覆盖它")
	}
	// Publish only a complete workspace. Never clean or re-extract over edits.
	stage, err := os.MkdirTemp(filepath.Dir(workspaceDir), ".workspace-*")
	if err != nil {
		return RawWorkspaceManifest{}, fmt.Errorf("无法创建工作区：%w", err)
	}
	defer os.RemoveAll(stage)
	if err := rawps5.ExtractPack(packPath, stage); err != nil {
		return RawWorkspaceManifest{}, fmt.Errorf("无法展开导入包：%w", err)
	}
	dirs, err := os.ReadDir(stage)
	if err != nil {
		return RawWorkspaceManifest{}, fmt.Errorf("无法读取导入包目录：%w", err)
	}
	if legacy {
		input, err = alignLegacyImageInputs(stage, dirs, record, input)
		if err != nil {
			return RawWorkspaceManifest{}, err
		}
	}
	if len(input) == 0 || len(dirs) != len(input) {
		return RawWorkspaceManifest{}, importImageCountError(len(input), len(dirs))
	}
	manifest := RawWorkspaceManifest{
		Schema:       1,
		LocalOnly:    record.LocalOnly,
		ID:           rawWorkspaceID(downloadDir),
		CreatedAt:    record.CreatedAt,
		Host:         record.Host,
		HostID:       record.HostID,
		HostName:     record.Name,
		Firmware:     record.Firmware,
		Owner:        record.Owner,
		OwnerName:    record.OwnerName,
		DownloadDir:  downloadDir,
		WorkspaceDir: workspaceDir,
		PackPath:     packPath,
		DecryptScope: record.DecryptScope,
		Images:       make([]RawWorkspaceImage, 0, len(input)),
		Titles:       make([]RawWorkspaceTitle, 0),
	}
	if manifest.CreatedAt == 0 {
		manifest.CreatedAt = time.Now().Unix()
	}
	titleMap := make(map[string]*RawWorkspaceTitle)
	routes := make(map[string][2]string)
	for _, image := range input {
		titleID := image.TitleID
		titleName := image.TitleName
		account := ""
		prefix := fmt.Sprintf("image-%03d", image.Index)
		leaves, err := os.ReadDir(filepath.Join(stage, prefix))
		if err != nil || len(leaves) != 1 || !leaves[0].IsDir() || leaves[0].Name() != image.Leaf {
			return RawWorkspaceManifest{}, fmt.Errorf("导入包中 %s 的镜像目录与下载记录不符", prefix)
		}
		sfoPath := filepath.Join(stage, prefix, image.Leaf, "sce_sys", "param.sfo")
		// Rebuilding a workspace from a previous import must keep the
		// same completeness guarantee. Metadata parsing is best effort.
		if record.DecryptScope == decryptSlot {
			info, err := os.Stat(sfoPath)
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				return RawWorkspaceManifest{}, fmt.Errorf("单槽存档的 %s/sce_sys/param.sfo 缺失或为空，请检查备份是否完整", image.Leaf)
			}
		}
		if parsed, sfoErr := sfo.ReadFile(sfoPath); sfoErr == nil {
			if detected := strings.ToUpper(strings.TrimSpace(parsed.TitleID())); detected != "" {
				titleID = detected
			}
			if mainTitle := parsed.String("MAINTITLE"); mainTitle != "" {
				titleName = mainTitle
			} else if detectedTitle := strings.TrimSpace(parsed.Title()); detectedTitle != "" {
				titleName = detectedTitle
			}
			account = parsed.AccountID()
		}
		if titleID == "" {
			titleID = "UNKNOWN"
		}
		if titleName == "" {
			titleName = titleDisplayName(titleID, "")
		}
		if titleName == "" || strings.EqualFold(titleName, titleID) {
			titleName = titleDisplayName(titleID, titleName)
		}
		moduleID, moduleName := "", ""
		if route != nil {
			cached, found := routes[titleID]
			if !found {
				moduleID, moduleName = route(titleID)
				cached = [2]string{moduleID, moduleName}
				routes[titleID] = cached
			}
			moduleID, moduleName = cached[0], cached[1]
		}
		manifest.Images = append(manifest.Images, RawWorkspaceImage{
			Index:      image.Index,
			Prefix:     fmt.Sprintf("image-%03d", image.Index),
			Leaf:       image.Leaf,
			EntryID:    image.EntryID,
			TitleID:    titleID,
			Title:      titleName,
			ModuleID:   moduleID,
			ModuleName: moduleName,
			Account:    account,
		})
		group := titleMap[titleID]
		if group == nil {
			group = &RawWorkspaceTitle{
				TitleID:    titleID,
				Name:       titleName,
				ModuleID:   moduleID,
				ModuleName: moduleName,
			}
			titleMap[titleID] = group
		}
		group.ImageCount++
		group.SaveCount++
	}
	for _, group := range titleMap {
		manifest.Titles = append(manifest.Titles, *group)
	}
	sort.Slice(manifest.Titles, func(i, j int) bool {
		if manifest.Titles[i].SaveCount != manifest.Titles[j].SaveCount {
			return manifest.Titles[i].SaveCount > manifest.Titles[j].SaveCount
		}
		left := strings.ToLower(manifest.Titles[i].Name)
		right := strings.ToLower(manifest.Titles[j].Name)
		if left != right {
			return left < right
		}
		return manifest.Titles[i].TitleID < manifest.Titles[j].TitleID
	})
	if err := writeRawWorkspaceManifest(stage, manifest); err != nil {
		return RawWorkspaceManifest{}, err
	}
	if err := os.Rename(stage, workspaceDir); err != nil {
		return RawWorkspaceManifest{}, err
	}
	return manifest, nil
}

func writeRawWorkspaceManifest(workspaceDir string, manifest RawWorkspaceManifest) error {
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := filepath.Join(workspaceDir, rawWorkspaceManifestName)
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, raw, 0o600); err != nil {
		return fmt.Errorf("无法写入工作区元数据：%w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("无法写入工作区元数据：%w", err)
	}
	return nil
}

// resolveRawWorkspacePaths maps a workspace, workspace.json, imported.zip,
// download directory or backup directory to its workspaceDir and canonical
// original pack path.
func resolveRawWorkspacePaths(input string) (workspaceDir, packPath string, err error) {
	value := strings.TrimSpace(input)
	if value == "" {
		return "", "", fmt.Errorf("未提供工作区路径")
	}
	absolute, err := filepath.Abs(value)
	if err != nil {
		return "", "", err
	}
	absolute = filepath.Clean(absolute)
	info, statErr := os.Stat(absolute)
	if statErr == nil && !info.IsDir() {
		switch strings.ToLower(filepath.Base(absolute)) {
		case rawWorkspaceManifestName:
			workspaceDir = filepath.Dir(absolute)
			packPath = filepath.Join(filepath.Dir(workspaceDir), "imported.zip")
		case "imported.zip":
			packPath = absolute
			workspaceDir = filepath.Join(filepath.Dir(absolute), rawWorkspaceDirName)
		case "download.json":
			downloadDir := filepath.Dir(absolute)
			workspaceDir = filepath.Join(downloadDir, filepath.FromSlash(rawWorkspaceRel))
			packPath = filepath.Join(downloadDir, filepath.FromSlash(rawImportPackRel))
		default:
			return "", "", fmt.Errorf("无法识别工作区文件：%s", filepath.Base(absolute))
		}
	} else if statErr == nil && info.IsDir() {
		candidates := []struct{ workspace, pack string }{
			{filepath.Join(absolute, filepath.FromSlash(rawWorkspaceRel)), filepath.Join(absolute, filepath.FromSlash(rawImportPackRel))},
			{absolute, filepath.Join(filepath.Dir(absolute), "imported.zip")},
			{filepath.Join(absolute, rawWorkspaceDirName), filepath.Join(absolute, "imported.zip")},
		}
		found := false
		for _, candidate := range candidates {
			if _, wsErr := os.Stat(filepath.Join(candidate.workspace, rawWorkspaceManifestName)); wsErr == nil {
				workspaceDir, packPath = candidate.workspace, candidate.pack
				found = true
				break
			}
		}
		if !found {
			// Let extraction/further validation report a precise error, but keep
			// the conventional local/workspace layout for known download dirs.
			workspaceDir = filepath.Join(absolute, filepath.FromSlash(rawWorkspaceRel))
			packPath = filepath.Join(absolute, filepath.FromSlash(rawImportPackRel))
		}
	} else {
		return "", "", fmt.Errorf("工作区不存在：%s", input)
	}
	if _, wsErr := os.Stat(workspaceDir); wsErr != nil {
		return "", "", fmt.Errorf("Raw 工作区不存在：%s", workspaceDir)
	}
	if _, packErr := os.Stat(packPath); packErr != nil {
		return "", "", fmt.Errorf("原始导入包不存在：%s", packPath)
	}
	return workspaceDir, packPath, nil
}

func readRawWorkspaceManifest(workspaceDir string) (RawWorkspaceManifest, error) {
	raw, err := os.ReadFile(filepath.Join(workspaceDir, rawWorkspaceManifestName))
	if err != nil {
		return RawWorkspaceManifest{}, fmt.Errorf("无法读取工作区元数据：%w", err)
	}
	var manifest RawWorkspaceManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return RawWorkspaceManifest{}, fmt.Errorf("工作区元数据损坏：%w", err)
	}
	if manifest.Schema < 1 {
		return RawWorkspaceManifest{}, fmt.Errorf("工作区元数据版本不受支持")
	}
	if manifest.WorkspaceDir == "" {
		manifest.WorkspaceDir = workspaceDir
	}
	return manifest, nil
}

func (m *ps5TransferManager) rawWorkspaceByID(id string) (RawWorkspaceManifest, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return RawWorkspaceManifest{}, fmt.Errorf("缺少工作区 ID")
	}
	roots, err := m.backupReadRoots()
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	m.workspaceLookupMu.Lock()
	cached := ""
	if m.workspaceLookupRoots == strings.Join(roots, "\x00") {
		cached = m.workspaceLookup[id]
	}
	m.workspaceLookupMu.Unlock()
	if cached != "" {
		// Cache only the location. Read current metadata on every use, and
		// invalidate automatically when the selected backup roots change.
		if workspace, err := readRawWorkspaceManifest(cached); err == nil && workspace.ID == id {
			workspace.WorkspaceDir = cached
			workspace.DownloadDir = filepath.Dir(filepath.Dir(cached))
			workspace.PackPath = filepath.Join(workspace.DownloadDir, filepath.FromSlash(rawImportPackRel))
			return workspace, nil
		}
	}
	workspaces, err := m.listRawWorkspaces()
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	var selected *RawWorkspaceManifest
	for _, workspace := range workspaces {
		if workspace.ID == id {
			if selected != nil {
				return RawWorkspaceManifest{}, fmt.Errorf("存在相同 ID 的多份工作区，请从存档库将所需备份导入为独立副本；原文件会保留")
			}
			copy := workspace
			selected = &copy
		}
	}
	if selected != nil {
		return *selected, nil
	}
	return RawWorkspaceManifest{}, fmt.Errorf("找不到工作区 %q", id)
}

// listRawWorkspaces scans completed PS5 downloads for Raw workspaces.
func (m *ps5TransferManager) listRawWorkspaces() ([]RawWorkspaceManifest, error) {
	roots, err := m.backupReadRoots()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	workspaces := make([]RawWorkspaceManifest, 0)
	collect := func(dir string) {
		absolute, absErr := filepath.Abs(dir)
		if absErr != nil {
			absolute = filepath.Clean(dir)
		}
		if seen[absolute] {
			return
		}
		seen[absolute] = true
		workspaceDir := filepath.Join(absolute, filepath.FromSlash(rawWorkspaceRel))
		if _, statErr := os.Stat(filepath.Join(workspaceDir, rawWorkspaceManifestName)); statErr != nil {
			return
		}
		manifest, readErr := readRawWorkspaceManifest(workspaceDir)
		if readErr == nil {
			manifest.DownloadDir = absolute
			manifest.WorkspaceDir = workspaceDir
			manifest.PackPath = filepath.Join(absolute, filepath.FromSlash(rawImportPackRel))
			workspaces = append(workspaces, manifest)
		}
	}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 4 {
			return
		}
		if fileExists(filepath.Join(dir, "download.json")) {
			collect(dir)
			return
		}
		if depth == 4 {
			return
		}
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := entry.Name()
			if name == "files" || name == "decrypted" || name == "local" || name == "uploads" ||
				name == "sessions" || strings.HasPrefix(name, ".") {
				continue
			}
			walk(filepath.Join(dir, name), depth+1)
		}
	}
	for _, root := range roots {
		walk(root, 0)
	}
	lookup := make(map[string]string)
	for _, workspace := range workspaces {
		if _, duplicate := lookup[workspace.ID]; duplicate {
			lookup[workspace.ID] = ""
		} else if len(lookup) < 512 {
			lookup[workspace.ID] = workspace.WorkspaceDir
		}
	}
	m.workspaceLookupMu.Lock()
	m.workspaceLookupRoots, m.workspaceLookup = strings.Join(roots, "\x00"), lookup
	m.workspaceLookupMu.Unlock()
	sort.SliceStable(workspaces, func(i, j int) bool {
		if workspaces[i].CreatedAt != workspaces[j].CreatedAt {
			return workspaces[i].CreatedAt > workspaces[j].CreatedAt
		}
		return workspaces[i].ID < workspaces[j].ID
	})
	return workspaces, nil
}

// rawWorkspaceSummary is the compact Bridge/UI view.
type RawWorkspaceSummary struct {
	LocalOnly    bool                `json:"localOnly,omitempty"`
	ID           string              `json:"id"`
	DownloadDir  string              `json:"downloadDir"`
	WorkspaceDir string              `json:"workspaceDir"`
	PackPath     string              `json:"packPath"`
	Titles       []RawWorkspaceTitle `json:"titles"`
	Images       int                 `json:"images"`
	Owner        string              `json:"owner"`
	OwnerName    string              `json:"ownerName,omitempty"`
	CreatedAt    int64               `json:"createdAt"`
	ModuleIDs    []string            `json:"moduleIds"`
}

func summarizeRawWorkspace(manifest RawWorkspaceManifest) RawWorkspaceSummary {
	modules := make([]string, 0)
	seen := make(map[string]struct{})
	for _, title := range manifest.Titles {
		if title.ModuleID == "" {
			continue
		}
		if _, exists := seen[title.ModuleID]; exists {
			continue
		}
		seen[title.ModuleID] = struct{}{}
		modules = append(modules, title.ModuleID)
	}
	return RawWorkspaceSummary{
		LocalOnly:    manifest.LocalOnly,
		ID:           manifest.ID,
		DownloadDir:  manifest.DownloadDir,
		WorkspaceDir: manifest.WorkspaceDir,
		PackPath:     manifest.PackPath,
		Titles:       manifest.Titles,
		Images:       len(manifest.Images),
		Owner:        manifest.Owner,
		OwnerName:    manifest.OwnerName,
		CreatedAt:    manifest.CreatedAt,
		ModuleIDs:    modules,
	}
}

// rawPS5Adapter adapts the generic rawps5 helpers to the module adapter
// interface used by the PS5 upload pipeline for Raw uploads.
type rawPS5Adapter struct{}

var _ gamemodule.PS5SaveAdapter = rawPS5Adapter{}

func (rawPS5Adapter) BuildImportPack(req gamemodule.PS5ImportPackRequest) (gamemodule.PS5ImportPackResult, error) {
	_, err := rawps5.BuildImportPack(req.BatchPath, req.OutputPath, req.SourceNames, req.OriginalNames)
	if err != nil {
		return gamemodule.PS5ImportPackResult{}, err
	}
	return gamemodule.PS5ImportPackResult{}, nil
}

func (rawPS5Adapter) BuildUploadWorkspace(req gamemodule.PS5UploadWorkspaceRequest) (gamemodule.PS5UploadWorkspaceResult, error) {
	workspace, err := rawps5.BuildUploadWorkspace(req.EditedPackPath, req.Prefix, req.Leaf, req.OutputPath, req.ExpectedAccount)
	if err != nil {
		return gamemodule.PS5UploadWorkspaceResult{}, err
	}
	return gamemodule.PS5UploadWorkspaceResult{
		Path:    workspace.Path,
		Account: workspace.Account,
		SHA256:  workspace.SHA256,
	}, nil
}

func (rawPS5Adapter) VerifyUploadRoundTrip(req gamemodule.PS5UploadVerifyRequest) error {
	return rawps5.VerifyUploadRoundTrip(req.WorkspacePath, req.ReturnedZipPath, req.Leaf)
}

func openFolderPath(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("目录不存在：%w", err)
	}
	if !info.IsDir() {
		path = filepath.Dir(path)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("explorer.exe", absolute)
	case "darwin":
		command = exec.Command("/usr/bin/open", absolute)
	default:
		command = exec.Command("xdg-open", absolute)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("无法打开目录：%w", err)
	}
	return nil
}

/* ---------- Wails service methods for Raw mode ---------- */

// PS5RawWorkspaces lists completed PS5 downloads that have a Raw workspace.
func (d *Desktop) PS5RawWorkspaces() ([]RawWorkspaceSummary, error) {
	manifests, err := d.ps5transfer.listRawWorkspaces()
	if err != nil {
		return nil, err
	}
	summaries := make([]RawWorkspaceSummary, 0, len(manifests))
	for _, manifest := range manifests {
		summaries = append(summaries, summarizeRawWorkspace(manifest))
	}
	return summaries, nil
}

// Only materialize an import explicitly selected from a configured backup
// root. Listing backups, opening the library and polling never extract files.
func (m *ps5TransferManager) prepareImportedWorkspace(input string) (RawWorkspaceManifest, error) {
	path, err := filepath.Abs(strings.TrimSpace(input))
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	rows, err := m.listBackups()
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	for _, row := range rows {
		if !row.HasImported || !(sameBackupPath(path, row.DownloadDir) || sameBackupPath(path, row.ImportedPath)) {
			continue
		}
		local := filepath.Dir(row.ImportedPath)
		recordPath := filepath.Join(row.DownloadDir, "download.json")
		for _, p := range []string{local, recordPath, row.ImportedPath} {
			info, e := os.Lstat(p)
			if e != nil || info.Mode()&os.ModeSymlink != 0 || (p == local && !info.IsDir()) || (p != local && !info.Mode().IsRegular()) {
				return RawWorkspaceManifest{}, fmt.Errorf("备份文件或目录无效，请检查原始导入包")
			}
		}
		data, err := os.ReadFile(recordPath)
		var record ps5DownloadRecord
		if err != nil || json.Unmarshal(data, &record) != nil || record.Schema < 1 {
			return RawWorkspaceManifest{}, fmt.Errorf("无法读取下载记录，请检查备份是否完整")
		}
		return buildRawWorkspaceMode(row.DownloadDir, row.ImportedPath, record, rawImageInputs(record), m.moduleRoute, true)
	}
	return RawWorkspaceManifest{}, fmt.Errorf("没有找到可编辑的导入包，请在存档库刷新备份或从 PS5 重新导入")
}

func sameBackupPath(a, b string) bool {
	return a == b || (runtime.GOOS == "windows" && strings.EqualFold(a, b))
}

// PS5RawWorkspace reuses the edited copy or prepares a legacy import once.
func (d *Desktop) PS5RawWorkspace(path string) (logResult RawWorkspaceManifest, logErr error) {
	defer d.logs.operation("workspace", "打开存档工作区")(&logErr)
	// Selecting a backup establishes a new launch boundary. Reconcile any
	// externally copied/removed workspaces before resolving its session ID.
	d.ps5transfer.workspaceLookupMu.Lock()
	d.ps5transfer.workspaceLookupRoots = ""
	d.ps5transfer.workspaceLookupMu.Unlock()
	workspaceDir, packPath, err := resolveRawWorkspacePaths(path)
	if err != nil {
		return d.ps5transfer.prepareImportedWorkspace(path)
	}
	manifest, err := readRawWorkspaceManifest(workspaceDir)
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	manifest.WorkspaceDir = workspaceDir
	manifest.PackPath = packPath
	return manifest, nil
}

// OpenRawWorkspaceFolder opens the workspace directory in the system file
// manager for external editing.
func (d *Desktop) OpenRawWorkspaceFolder(path string) error {
	workspaceDir, _, err := resolveRawWorkspacePaths(path)
	if err != nil {
		return err
	}
	return openFolderPath(workspaceDir)
}
