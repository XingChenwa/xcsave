package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/gamemodule"
	"xcsavebeta/sfo"
)

// PS5BackupSlot is one editable save slot found inside an imported PS5 backup.
type PS5BackupSlot struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Image    string `json:"image"`
	Progress string `json:"progress,omitempty"`
	Size     int64  `json:"size"`
}

// LibraryImage is one encrypted slot. The local key is resolved again against
// the download manifest when the user requests decryption.
type LibraryImage struct {
	Selected bool   `json:"selected,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	TitleID  string `json:"titleId"`
	Size     int64  `json:"size"`
}

// PS5Backup describes one downloaded PS5 save backup directory. Every backup
// keeps the raw encrypted backup, metadata and (when imported) the local
// imported.zip with all of its slots.
type PS5Backup struct {
	LocalOnly     bool            `json:"localOnly,omitempty"`
	DecryptImages []LibraryImage  `json:"decryptImages"`
	DecryptSlot   string          `json:"decryptSlot,omitempty"`
	ID            string          `json:"id"`
	DownloadDir   string          `json:"downloadDir"`
	BackupRoot    string          `json:"backupRoot"`
	Platform      string          `json:"platform"`
	GameID        string          `json:"gameId"`
	Owner         string          `json:"owner"`
	OwnerName     string          `json:"ownerName"`
	TitleID       string          `json:"titleId"`
	TitleName     string          `json:"titleName"`
	CreatedAt     int64           `json:"createdAt"`
	Timestamp     string          `json:"timestamp"`
	Host          string          `json:"host"`
	HostID        string          `json:"hostId"`
	HostName      string          `json:"hostName"`
	Firmware      string          `json:"firmware"`
	Images        int             `json:"images"`
	SlotCount     int             `json:"slotCount"`
	Slots         []PS5BackupSlot `json:"slots"`
	Size          int64           `json:"size"`
	ImportedPath  string          `json:"importedPath"`
	HasImported   bool            `json:"hasImported"`
	HasRawBackup  bool            `json:"hasRawBackup"`
	Raw           bool            `json:"raw,omitempty"`
	WorkspacePath string          `json:"workspacePath,omitempty"`
	HasWorkspace  bool            `json:"hasWorkspace,omitempty"`
}

// PS5Backups lists the selected root and recognized legacy default roots.
func (d *Desktop) PS5Backups() (logResult []PS5Backup, logErr error) {
	defer func() { d.logs.failure("library", "读取存档库", logErr) }()
	return d.ps5transfer.listBackups()
}

func (m *ps5TransferManager) listBackups() ([]PS5Backup, error) {
	roots, err := m.backupReadRoots()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	backups := make([]PS5Backup, 0)
	resolved := make(map[string]gamemodule.Manifest)
	resolve := func(moduleID, titleID string) (gamemodule.Manifest, bool) {
		key := moduleID + "\x00" + titleID
		if manifest, found := resolved[key]; found {
			return manifest, manifest.ID != ""
		}
		manifest, found := m.resolveModuleManifest(moduleID, titleID)
		resolved[key] = manifest
		return manifest, found
	}
	for index, root := range roots {
		if err := scanPS5BackupTree(root, seen, &backups, resolve); err != nil {
			if index > 0 {
				m.logs.failure("library", "旧版备份目录部分内容无法读取", err)
				continue
			}
			if len(backups) > 0 {
				if m.logs != nil {
					m.logs.failure("library", "部分备份无法读取", err)
				}
			} else if os.IsNotExist(err) {
				defaultRoot, _ := defaultPS5BackupRoot()
				if equalPS5Path(root, defaultRoot) || m.backupRootOverride != "" {
					continue
				}
				return nil, fmt.Errorf("备份目录不存在，请检查磁盘连接或重新选择目录：%w", err)
			} else {
				return nil, fmt.Errorf("无法读取备份，请检查目录权限和备份文件：%w", err)
			}
		}
	}
	sort.SliceStable(backups, func(left, right int) bool {
		if backups[left].CreatedAt != backups[right].CreatedAt {
			return backups[left].CreatedAt > backups[right].CreatedAt
		}
		return backups[left].Timestamp > backups[right].Timestamp
	})
	return backups, nil
}

func scanPS5BackupTree(
	root string,
	seen map[string]bool,
	out *[]PS5Backup,
	resolve func(moduleID, titleID string) (gamemodule.Manifest, bool),
) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s 不是文件夹", root)
	}
	var scanErr error
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 4 {
			return
		}
		if fileExists(filepath.Join(dir, "download.json")) {
			absolute, absErr := filepath.Abs(dir)
			if absErr != nil {
				absolute = filepath.Clean(dir)
			}
			if !seen[absolute] {
				seen[absolute] = true
				if backup, ok := loadPS5Backup(dir, root, resolve); ok {
					*out = append(*out, backup)
				} else if scanErr == nil {
					scanErr = fmt.Errorf("备份清单不可读或已损坏：%s", dir)
				}
			}
			return
		}
		if depth == 4 {
			return
		}
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			if scanErr == nil {
				scanErr = readErr
			}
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
	walk(root, 0)
	return scanErr
}

func loadPS5Backup(
	dir string,
	root string,
	resolve func(moduleID, titleID string) (gamemodule.Manifest, bool),
) (PS5Backup, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "download.json"))
	if err != nil {
		return PS5Backup{}, false
	}
	var record ps5DownloadRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return PS5Backup{}, false
	}
	absolute, absErr := filepath.Abs(dir)
	if absErr != nil {
		absolute = filepath.Clean(dir)
	}
	backup := PS5Backup{
		ID:            absolute,
		LocalOnly:     record.LocalOnly,
		DecryptImages: []LibraryImage{},
		DownloadDir:   absolute,
		BackupRoot:    root,
		Platform:      "ps5",
		GameID:        strings.TrimSpace(record.ModuleID),
		Owner:         strings.ToLower(strings.TrimSpace(record.Owner)),
		OwnerName:     strings.TrimSpace(record.OwnerName),
		Host:          record.Host,
		HostID:        record.HostID,
		HostName:      record.Name,
		Firmware:      record.Firmware,
		CreatedAt:     record.CreatedAt,
		Timestamp:     filepath.Base(dir),
		Slots:         []PS5BackupSlot{},
	}
	backup.Raw = record.Raw || strings.TrimSpace(record.ModuleID) == ""
	titleID := ps5RecordTitleID(record)
	var manifest gamemodule.Manifest
	if resolve != nil {
		manifest, _ = resolve(record.ModuleID, titleID)
	}
	if backup.GameID == "" {
		backup.GameID = manifest.ID
	}
	var relativeParts []string
	if relative, relErr := filepath.Rel(root, absolute); relErr == nil {
		relativeParts = strings.Split(filepath.ToSlash(relative), "/")
		if len(relativeParts) >= 4 {
			switch candidate := strings.ToLower(relativeParts[len(relativeParts)-4]); candidate {
			case "ps5", "xbox", "pc":
				backup.Platform = candidate
			}
		}
	}
	if backup.OwnerName == "" {
		for _, user := range record.Users {
			if strings.EqualFold(strings.TrimSpace(user.ID), backup.Owner) && strings.TrimSpace(user.Name) != "" {
				backup.OwnerName = strings.TrimSpace(user.Name)
				break
			}
		}
	}
	if backup.OwnerName == "" {
		backup.OwnerName = backup.Owner
	}
	if backup.Owner == "" && len(relativeParts) >= 3 {
		backup.Owner = strings.ToLower(relativeParts[len(relativeParts)-3])
		backup.OwnerName = backup.Owner
	}
	if backup.Owner == "" {
		backup.Owner = "unknown"
		backup.OwnerName = "未知用户"
	}

	titleNames := make([]string, 0, 2)
	seenTitles := make(map[string]bool)
	for _, entry := range record.Entries {
		titleID := strings.ToUpper(strings.TrimSpace(entry.TitleID))
		if titleID == "" || seenTitles[titleID] {
			continue
		}
		seenTitles[titleID] = true
		titleName := strings.TrimSpace(entry.TitleName)
		if titleName == "" {
			titleName = titleDisplayName(titleID, "")
		}
		if backup.TitleID == "" {
			backup.TitleID = titleID
			backup.TitleName = titleName
		}
		titleNames = append(titleNames, titleName)
	}
	if backup.TitleID == "" {
		if len(relativeParts) >= 3 {
			backup.TitleID = strings.ToUpper(relativeParts[len(relativeParts)-2])
			backup.TitleName = titleDisplayName(backup.TitleID, "")
		}
	}
	if backup.TitleID == "" {
		backup.TitleName = strings.TrimSpace(record.ModuleName)
		if backup.TitleName == "" {
			backup.TitleName = "未知游戏"
		}
	}
	if len(titleNames) > 1 {
		backup.TitleName = fmt.Sprintf("%s 等 %d 个游戏", titleNames[0], len(titleNames))
	}

	entryTitles := make(map[int64]string)
	for _, e := range record.Entries {
		entryTitles[e.ID] = e.TitleID
	}
	var rawSize int64
	rawAvailable := false
	for _, file := range record.Files {
		rawSize += file.Size
		if file.Image {
			if record.DecryptScope == decryptSlot && record.editableImage(file) {
				backup.DecryptSlot = ps5UploadSafeLeaf(file.RemotePath)
			}
			backup.DecryptImages = append(backup.DecryptImages, LibraryImage{ID: file.Local, Selected: record.DecryptScope == decryptSlot && record.editableImage(file), Name: ps5UploadSafeLeaf(file.RemotePath), TitleID: entryTitles[file.EntryID], Size: file.Size})
		}
		if !rawAvailable && file.Image && filepath.IsLocal(file.Local) {
			if info, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(file.Local))); statErr == nil && !info.IsDir() {
				rawAvailable = true
			}
		}
	}
	backup.Images = len(backup.DecryptImages)
	backup.Size = rawSize
	if backup.Size == 0 {
		for _, entry := range record.Entries {
			backup.Size += entry.Size
		}
	}
	backup.HasRawBackup = rawAvailable && len(record.Files) > 0
	if backup.CreatedAt == 0 {
		if info, statErr := os.Stat(dir); statErr == nil {
			backup.CreatedAt = info.ModTime().Unix()
		}
	}
	importedPath := filepath.Join(dir, "local", "imported.zip")
	if info, statErr := os.Stat(importedPath); statErr == nil && !info.IsDir() {
		backup.ImportedPath = importedPath
		backup.HasImported = true
		// Historical built-in IDs may no longer exist. Keep completed imports
		// available to external editors without rewriting the download record.
		if manifest.ID == "" && resolve != nil {
			backup.Raw = true
		}
		slots, slotErr := listPS5BackupSlots(importedPath, manifest)
		if slotErr == nil {
			backup.Slots = slots
			backup.SlotCount = len(slots)
		}
	}
	workspacePath := filepath.Join(dir, filepath.FromSlash(rawWorkspaceRel))
	if info, statErr := os.Stat(filepath.Join(workspacePath, rawWorkspaceManifestName)); statErr == nil && !info.IsDir() {
		backup.WorkspacePath = workspacePath
		backup.HasWorkspace = true
		backup.Raw = true
		if manifest, readErr := readRawWorkspaceManifest(workspacePath); readErr == nil && len(manifest.Titles) > 0 {
			if backup.Images == 0 {
				backup.Images = len(manifest.Images)
			}
			backup.TitleID = manifest.Titles[0].TitleID
			backup.TitleName = manifest.Titles[0].Name
			if len(manifest.Titles) > 1 {
				backup.TitleName = fmt.Sprintf("%s 等 %d 个游戏", manifest.Titles[0].Name, len(manifest.Titles))
			}
		}
	}
	if slots, any := decryptedProgressSlots(backup); len(slots) > 0 && (any || len(backup.Slots) == 0) {
		backup.Slots = slots
		backup.SlotCount = len(slots)
	}
	return backup, true
}

// decryptedProgressSlots reads param.sfo from a decrypted workspace or import
// pack. SUBTITLE is the in-game progress, for example "(自动保存) 路的尽头".
func decryptedProgressSlots(backup PS5Backup) ([]PS5BackupSlot, bool) {
	if backup.HasWorkspace {
		if slots, any := workspaceProgressSlots(backup.WorkspacePath); len(slots) > 0 {
			return slots, any
		}
	}
	if backup.HasImported {
		return zipProgressSlots(backup.ImportedPath)
	}
	return nil, false
}

func workspaceProgressSlots(workspacePath string) ([]PS5BackupSlot, bool) {
	manifest, err := readRawWorkspaceManifest(workspacePath)
	if err != nil {
		return nil, false
	}
	slots := make([]PS5BackupSlot, 0, len(manifest.Images))
	any := false
	for _, image := range manifest.Images {
		progress := ""
		slotDir := filepath.Join(workspacePath, image.Prefix, image.Leaf)
		raw, readErr := os.ReadFile(filepath.Join(slotDir, "sce_sys", "param.sfo"))
		if readErr == nil {
			progress = saveshare.ProgressOf(raw)
			if _, titleID, metaErr := saveshare.Metadata(raw); metaErr == nil {
				progress = saveshare.WithStoryPercent(titleID, progress, storyBytesFromDir(slotDir))
			}
		}
		if progress != "" {
			any = true
		}
		label := progress
		if label == "" {
			label = image.Leaf
		}
		slots = append(slots, PS5BackupSlot{Name: image.Leaf, Label: label, Image: image.Prefix, Progress: progress})
	}
	return slots, any
}

func zipProgressSlots(importedPath string) ([]PS5BackupSlot, bool) {
	reader, err := zip.OpenReader(importedPath)
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	slots := make([]PS5BackupSlot, 0)
	any := false
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if entry.FileInfo().IsDir() || !strings.EqualFold(path.Base(name), "param.sfo") || !strings.EqualFold(path.Base(path.Dir(name)), "sce_sys") {
			continue
		}
		file, openErr := entry.Open()
		if openErr != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(file, (1<<20)+1))
		file.Close()
		if readErr != nil || len(raw) > 1<<20 {
			continue
		}
		if _, parseErr := sfo.Parse(raw); parseErr != nil {
			continue
		}
		progress := saveshare.ProgressOf(raw)
		if _, titleID, metaErr := saveshare.Metadata(raw); metaErr == nil {
			progress = saveshare.WithStoryPercent(titleID, progress, zipStoryBytes(reader, path.Dir(path.Dir(name))))
		}
		if progress != "" {
			any = true
		}
		leaf := path.Base(path.Dir(path.Dir(name)))
		if leaf == "." || leaf == "/" {
			leaf = "param.sfo"
		}
		label := progress
		if label == "" {
			label = leaf
		}
		slots = append(slots, PS5BackupSlot{Name: leaf, Label: label, Image: path.Dir(path.Dir(name)), Progress: progress, Size: int64(entry.UncompressedSize64)})
		if len(slots) >= 256 {
			break
		}
	}
	return slots, any
}

func listPS5BackupSlots(importedPath string, manifest gamemodule.Manifest) ([]PS5BackupSlot, error) {
	reader, err := zip.OpenReader(importedPath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	slots := make([]PS5BackupSlot, 0)
	seen := make(map[string]bool)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			continue
		}
		cleanName := strings.ReplaceAll(entry.Name, "\\", "/")
		base := path.Base(cleanName)
		isSlot := manifest.MatchesSlotPattern(base)
		if !isSlot {
			continue
		}
		directory := path.Dir(cleanName)
		image := path.Base(directory)
		if image == "." || image == "/" {
			image = ""
		}
		key := strings.ToLower(image) + "/" + strings.ToLower(base)
		if seen[key] {
			continue
		}
		seen[key] = true
		label := base
		if manifest.SlotPattern != "" {
			label = manifest.SlotLabel(base)
		}
		slots = append(slots, PS5BackupSlot{
			Name:  base,
			Label: label,
			Image: image,
			Size:  int64(entry.UncompressedSize64),
		})
		if len(slots) >= 256 {
			break
		}
	}
	sort.SliceStable(slots, func(left, right int) bool {
		leftRank, leftNumber := backupSlotSortKey(slots[left].Name, manifest)
		rightRank, rightNumber := backupSlotSortKey(slots[right].Name, manifest)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		if leftNumber != rightNumber {
			return leftNumber < rightNumber
		}
		if slots[left].Name != slots[right].Name {
			return slots[left].Name < slots[right].Name
		}
		return slots[left].Image < slots[right].Image
	})
	return slots, nil
}

func backupSlotSortKey(name string, manifest gamemodule.Manifest) (int, int) {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if manifest.IsAutosaveSlot(name) {
		return 0, 0
	}
	index := len(upper)
	for index > 0 && upper[index-1] >= '0' && upper[index-1] <= '9' {
		index--
	}
	if index < len(upper) {
		if number, err := strconv.Atoi(upper[index:]); err == nil {
			return 1, number
		}
	}
	return 2, 0
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func storyBytesFromDir(dir string) []byte {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir() || !storySaveName(entry.Name()) {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr == nil && len(raw) > 0 && len(raw) <= saveshare.Limit {
			return raw
		}
	}
	return nil
}

func storyBytesFromRoot(root *os.Root, dir string) []byte {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir() || !storySaveName(entry.Name()) {
			continue
		}
		raw, readErr := root.ReadFile(dir + "/" + entry.Name())
		if readErr == nil && len(raw) > 0 && len(raw) <= saveshare.Limit {
			return raw
		}
	}
	return nil
}

func zipStoryBytes(reader *zip.ReadCloser, slotDir string) []byte {
	slotDir = strings.Trim(strings.ReplaceAll(slotDir, "\\", "/"), "/")
	for _, entry := range reader.File {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if entry.FileInfo().IsDir() || path.Dir(name) != slotDir || !storySaveName(path.Base(name)) {
			continue
		}
		file, openErr := entry.Open()
		if openErr != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(file, int64(saveshare.Limit)+1))
		file.Close()
		if readErr == nil && len(raw) > 0 && len(raw) <= saveshare.Limit {
			return raw
		}
	}
	return nil
}

func storySaveName(name string) bool {
	lower := strings.ToLower(name)
	return lower == "memory.dat" || (strings.HasPrefix(lower, "sarc") && len(lower) == 8)
}
