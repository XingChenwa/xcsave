package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// PS5StorageSettings is the configurable location for downloaded PS5 backups.
// The default layout keeps every download under
// <backupRoot>/ps5/<console user id>/<Title ID>/<download timestamp>/.
type PS5StorageSettings struct {
	LegacyBackupRoots []string `json:"legacyBackupRoots,omitempty"`
	DiskTotal         uint64   `json:"diskTotal"`
	DiskFree          uint64   `json:"diskFree"`
	BackupRoot        string   `json:"backupRoot"`
	DefaultBackupRoot string   `json:"defaultBackupRoot"`
	Custom            bool     `json:"custom"`
}

type ps5StorageFile struct {
	BackupRoot string `json:"backupRoot,omitempty"`
}

func defaultPS5BackupRoot() (string, error) {
	if isMobileHost() {
		base := mobileStoragePath()
		if strings.TrimSpace(base) == "" {
			return "", fmt.Errorf("无法确定应用存储目录，请重新启动应用")
		}
		return filepath.Join(base, "saves"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		home = strings.TrimSpace(os.Getenv("USERPROFILE"))
	}
	if home == "" {
		return "", fmt.Errorf("无法确定用户文档目录，请在设置中指定 PS5 备份目录")
	}
	return filepath.Join(home, "Documents", "xcsave", "save"), nil
}

func (m *ps5TransferManager) storageConfigPath() string {
	return filepath.Join(m.dataDir, "ps5", "storage.json")
}

func (m *ps5TransferManager) readStorageConfig() (ps5StorageFile, error) {
	var config ps5StorageFile
	raw, err := os.ReadFile(m.storageConfigPath())
	if os.IsNotExist(err) {
		return config, nil
	}
	if err != nil {
		return config, fmt.Errorf("无法读取备份目录设置：%w", err)
	}
	if json.Unmarshal(raw, &config) != nil || strings.TrimSpace(string(raw)) == "null" {
		return ps5StorageFile{}, fmt.Errorf("备份目录设置已损坏，请在设置中重新选择目录或恢复默认")
	}
	return config, nil
}

func normalizePS5BackupRoot(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	value = strings.Trim(value, "\"")
	if value == "" {
		return "", nil
	}
	if strings.HasPrefix(value, "~") && (len(value) == 1 || value[1] == '/' || value[1] == '\\') {
		if home, err := os.UserHomeDir(); err == nil {
			value = filepath.Join(home, value[1:])
		}
	}
	value = os.ExpandEnv(value)
	if strings.IndexByte(value, 0) >= 0 {
		return "", fmt.Errorf("备份目录包含无效字符")
	}
	clean := filepath.Clean(value)
	if !filepath.IsAbs(clean) {
		absolute, err := filepath.Abs(clean)
		if err != nil {
			return "", fmt.Errorf("备份目录无效：%w", err)
		}
		clean = absolute
	}
	volume := filepath.VolumeName(clean)
	if clean == volume+string(os.PathSeparator) || (volume == "" && clean == string(os.PathSeparator)) {
		return "", fmt.Errorf("不能直接使用磁盘根目录作为备份目录")
	}
	return clean, nil
}

func safePS5BackupSegment(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "." || value == ".." {
		return fallback
	}
	var builder strings.Builder
	for _, char := range value {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9', char == '-', char == '_', char == '.':
			builder.WriteRune(char)
		default:
			builder.WriteByte('_')
		}
	}
	result := strings.Trim(builder.String(), ". ")
	if result == "" || result == "." || result == ".." {
		return fallback
	}
	return result
}

func equalPS5Path(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if os.PathSeparator == '\\' {
		// Windows may spell the same existing directory with an 8.3 alias.
		if resolved, err := filepath.EvalSymlinks(left); err == nil {
			left = resolved
		}
		if resolved, err := filepath.EvalSymlinks(right); err == nil {
			right = resolved
		}
		return strings.EqualFold(left, right)
	}
	return left == right
}

func (m *ps5TransferManager) storageSettings() (PS5StorageSettings, error) {
	defaultRoot, err := defaultPS5BackupRoot()
	if err != nil {
		return PS5StorageSettings{}, err
	}
	config, err := m.readStorageConfig()
	if err != nil {
		return PS5StorageSettings{}, err
	}
	root := defaultRoot
	custom := false
	if strings.TrimSpace(config.BackupRoot) != "" {
		normalized, normalizeErr := normalizePS5BackupRoot(config.BackupRoot)
		if normalizeErr != nil {
			return PS5StorageSettings{}, normalizeErr
		}
		if normalized != "" && !equalPS5Path(normalized, defaultRoot) {
			root = normalized
			custom = true
		}
	}
	return PS5StorageSettings{
		LegacyBackupRoots: legacyPS5BackupRoots(root),
		BackupRoot:        root,
		DefaultBackupRoot: defaultRoot,
		Custom:            custom,
	}, nil
}

// Legacy saves stay in place. Only the desktop default includes the two
// previous product directories; explicit custom roots keep their own scope.
func legacyPS5BackupRoots(root string) []string {
	defaultRoot, err := defaultPS5BackupRoot()
	if err != nil || isMobileHost() || !equalPS5Path(root, defaultRoot) {
		return nil
	}
	documents := filepath.Dir(filepath.Dir(defaultRoot))
	roots := make([]string, 0, 2)
	for _, product := range []string{"fun.xcsave", "com.xiaohaweb.save"} {
		candidate := filepath.Join(documents, product, "save")
		if info, err := os.Lstat(candidate); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			roots = append(roots, candidate)
		}
	}
	return roots
}

func (m *ps5TransferManager) backupReadRoots() ([]string, error) {
	root, err := m.effectiveBackupRoot()
	if err != nil {
		return nil, err
	}
	roots := []string{root}
	if m.backupRootOverride == "" {
		roots = append(roots, legacyPS5BackupRoots(root)...)
	}
	return roots, nil
}

func (m *ps5TransferManager) effectiveBackupRoot() (string, error) {
	if strings.TrimSpace(m.backupRootOverride) != "" {
		return filepath.Clean(m.backupRootOverride), nil
	}
	settings, err := m.storageSettings()
	if err != nil {
		return "", err
	}
	return settings.BackupRoot, nil
}

func (m *ps5TransferManager) writeStorageConfig(config ps5StorageFile) error {
	target := m.storageConfigPath()
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return fmt.Errorf("无法创建设置目录：%w", err)
	}
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	temp, err := os.CreateTemp(filepath.Dir(target), ".storage-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if _, err := temp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	if err := os.Rename(tempName, target); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	return nil
}

func (m *ps5TransferManager) setBackupRoot(raw string) (PS5StorageSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run != nil || m.uploadRun != nil || m.libraryBusy {
		return PS5StorageSettings{}, fmt.Errorf("请先等待当前下载或传回任务结束，再修改备份目录")
	}
	defaultRoot, err := defaultPS5BackupRoot()
	if err != nil {
		return PS5StorageSettings{}, err
	}
	customRoot, err := normalizePS5BackupRoot(raw)
	if err != nil {
		return PS5StorageSettings{}, err
	}
	custom := false
	if customRoot == "" || equalPS5Path(customRoot, defaultRoot) {
		customRoot = defaultRoot
		if err := m.writeStorageConfig(ps5StorageFile{}); err != nil {
			return PS5StorageSettings{}, fmt.Errorf("无法保存备份目录设置：%w", err)
		}
	} else {
		custom = true
		if err := os.MkdirAll(customRoot, 0o700); err != nil {
			return PS5StorageSettings{}, fmt.Errorf("无法创建备份目录：%w", err)
		}
		info, statErr := os.Stat(customRoot)
		if statErr != nil || !info.IsDir() {
			return PS5StorageSettings{}, fmt.Errorf("备份目录不是有效文件夹")
		}
		probe, probeErr := os.CreateTemp(customRoot, ".xcsave-write-test-*")
		if probeErr != nil {
			return PS5StorageSettings{}, fmt.Errorf("备份目录不可写：%w", probeErr)
		}
		probeName := probe.Name()
		_ = probe.Close()
		_ = os.Remove(probeName)
		if err := m.writeStorageConfig(ps5StorageFile{BackupRoot: customRoot}); err != nil {
			return PS5StorageSettings{}, fmt.Errorf("无法保存备份目录设置：%w", err)
		}
	}
	return PS5StorageSettings{
		LegacyBackupRoots: legacyPS5BackupRoots(customRoot),
		BackupRoot:        customRoot,
		DefaultBackupRoot: defaultRoot,
		Custom:            custom,
	}, nil
}

// PS5StorageSettings returns the current PS5 backup directory and its default.
func (d *Desktop) PS5StorageSettings() (PS5StorageSettings, error) {
	settings, err := d.ps5transfer.storageSettings()
	if err == nil {
		settings.DiskTotal, settings.DiskFree = backupVolumeSpace(settings.BackupRoot)
	}
	return settings, err
}

// SetPS5BackupRoot persists a new backup directory. An empty value restores the
// default (~/Documents/xcsave/save). Platform subdirectories such
// as ps5/ are created below it for each download source.
func (d *Desktop) SetPS5BackupRoot(root string) (PS5StorageSettings, error) {
	settings, err := d.ps5transfer.setBackupRoot(root)
	if err == nil {
		settings.DiskTotal, settings.DiskFree = backupVolumeSpace(settings.BackupRoot)
	}
	return settings, err
}

// ChoosePS5BackupRoot opens the native folder picker and returns the selected
// directory without saving it yet.
func (d *Desktop) ChoosePS5BackupRoot() (string, error) {
	initial, err := d.ps5transfer.effectiveBackupRoot()
	if err != nil {
		initial = ""
	}
	if info, statErr := os.Stat(initial); statErr != nil || !info.IsDir() {
		if home, homeErr := os.UserHomeDir(); homeErr == nil {
			initial = filepath.Join(home, "Documents")
			if info, statErr := os.Stat(initial); statErr != nil || !info.IsDir() {
				initial = home
			}
		}
	}
	path, err := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                "选择 PS5 存档备份目录",
		Directory:            initial,
		CanChooseFiles:       false,
		CanChooseDirectories: true,
		CanCreateDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "cancel") || strings.Contains(lower, "取消") {
			return "", nil
		}
		return "", err
	}
	return path, nil
}
