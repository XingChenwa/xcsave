package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"xcsavebeta/gamemodule"
)

// GameModules lists the modules known to the host registry. The frontend uses
// the manifests to build platform tabs, installed-module cards and the game
// workspace; no game-specific catalogue is hardcoded in the host or UI.
func (d *Desktop) GameModules() []gamemodule.Manifest {
	d.mu.Lock()
	registry := d.registry
	d.mu.Unlock()
	if registry == nil {
		return nil
	}
	return registry.Manifests()
}

// activeGameModule returns the module that owns the currently opened save,
// falling back to the first registered module before any save is opened.
func (d *Desktop) activeGameModule() (gamemodule.GameModule, error) {
	d.mu.Lock()
	registry := d.registry
	id := d.activeModule
	d.mu.Unlock()
	if registry == nil {
		return nil, fmt.Errorf("game module registry is not initialized")
	}
	if strings.TrimSpace(id) != "" {
		if module, ok := registry.Get(id); ok {
			return module, nil
		}
	}
	if module, ok := registry.First(); ok {
		return module, nil
	}
	return nil, fmt.Errorf("没有已注册的游戏模块")
}

// moduleForOpen selects the responsible module for a path. Modules can claim
// files through the optional SaveMatcher interface; otherwise the host matches
// manifest.saveExtensions. An empty path means "default module" (used for
// dialog filters).
func (d *Desktop) moduleForOpen(path string) (gamemodule.GameModule, error) {
	d.mu.Lock()
	registry := d.registry
	d.mu.Unlock()
	if registry == nil {
		return nil, fmt.Errorf("game module registry is not initialized")
	}
	modules := registry.All()
	if len(modules) == 0 {
		return nil, fmt.Errorf("没有已注册的游戏模块")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return d.activeGameModule()
	}
	for _, module := range modules {
		if matcher, ok := module.(gamemodule.SaveMatcher); ok && matcher.MatchesSave(path) {
			return module, nil
		}
	}
	extension := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if extension != "" {
		for _, module := range modules {
			for _, candidate := range module.Manifest().SaveExtensions {
				if strings.EqualFold(strings.TrimPrefix(candidate, "."), extension) {
					return module, nil
				}
			}
		}
	}
	// No module claimed the file: fall back to the first module so the user
	// gets a useful parser error instead of a dead end.
	return modules[0], nil
}

// OpenPath opens a save through the responsible game module.
func (d *Desktop) OpenPath(path string) (logResult OpenResult, logErr error) {
	defer d.logs.operation("workspace", "打开存档")(&logErr)
	module, err := d.moduleForOpen(path)
	if err != nil {
		return OpenResult{}, err
	}
	result, err := module.OpenPath(path)
	if err != nil {
		return result, err
	}
	d.mu.Lock()
	d.activeModule = module.Manifest().ID
	d.opened = &result
	d.mu.Unlock()
	return result, nil
}

// View renders a section view through the active game module.
func (d *Desktop) View(slot string, section string, query map[string]string) (map[string]any, error) {
	module, err := d.activeGameModule()
	if err != nil {
		return nil, err
	}
	return module.View(slot, section, query)
}

// Apply submits operations through the active game module.
func (d *Desktop) Apply(slot string, operations []map[string]any) (map[string]any, error) {
	module, err := d.activeGameModule()
	if err != nil {
		return nil, err
	}
	return module.Apply(slot, operations)
}

// Undo delegates to the active game module.
func (d *Desktop) Undo(slot string) (map[string]any, error) {
	module, err := d.activeGameModule()
	if err != nil {
		return nil, err
	}
	return module.Undo(slot)
}

// Redo delegates to the active game module.
func (d *Desktop) Redo(slot string) (map[string]any, error) {
	module, err := d.activeGameModule()
	if err != nil {
		return nil, err
	}
	return module.Redo(slot)
}

// ExportSaveTo delegates slot export to the active game module.
func (d *Desktop) ExportSaveTo(slot string, target string) (logResult ExportResult, logErr error) {
	defer d.logs.operation("workspace", "导出存档副本")(&logErr)
	module, err := d.activeGameModule()
	if err != nil {
		return ExportResult{}, err
	}
	return module.ExportSlot(slot, target)
}

// resolveModuleManifest resolves a module manifest by id or title id, using the
// registry first and the active-module provider as a test fallback.
func (m *ps5TransferManager) resolveModuleManifest(moduleID, titleID string) (gamemodule.Manifest, bool) {
	if module, ok := m.resolveModule(moduleID, titleID); ok {
		return module.Manifest(), true
	}
	moduleID = strings.TrimSpace(moduleID)
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if m.moduleManifest != nil {
		if manifest, err := m.moduleManifest(); err == nil {
			if moduleID == "" || strings.EqualFold(manifest.ID, moduleID) {
				if titleID == "" {
					return manifest, true
				}
				for _, candidate := range manifest.TitleIDs {
					if strings.EqualFold(strings.TrimSpace(candidate), titleID) {
						return manifest, true
					}
				}
			}
		}
	}
	return gamemodule.Manifest{}, false
}

// resolveModule resolves the game module that owns a download/upload by module
// id or PS5 title id, using the registry first and the active-manifest provider
// only as a manifest-level test fallback.
func (m *ps5TransferManager) resolveModule(moduleID, titleID string) (gamemodule.GameModule, bool) {
	moduleID = strings.TrimSpace(moduleID)
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if m.moduleCatalog != nil {
		if moduleID != "" {
			if module, ok := m.moduleCatalog.Get(moduleID); ok {
				return module, true
			}
		}
		if titleID != "" {
			if module, ok := m.moduleCatalog.ByTitleID(titleID); ok {
				return module, true
			}
		}
		// Backups created before moduleId was recorded: derive from titleIds.
		for _, module := range m.moduleCatalog.All() {
			for _, candidate := range module.Manifest().TitleIDs {
				if titleID != "" && strings.EqualFold(strings.TrimSpace(candidate), titleID) {
					return module, true
				}
			}
		}
	}
	return nil, false
}

// resolvePS5SaveAdapter returns the module's PS5 format adapter. Modules that
// do not implement it can still edit local saves, but cannot use the PS5
// import/upload pipeline until they provide the game-specific byte handling.
func (m *ps5TransferManager) resolvePS5SaveAdapter(moduleID, titleID string) (gamemodule.PS5SaveAdapter, error) {
	module, ok := m.resolveModule(moduleID, titleID)
	if !ok {
		return nil, fmt.Errorf("下载记录对应的游戏模块 %q 未注册", strings.TrimSpace(moduleID))
	}
	adapter, ok := module.(gamemodule.PS5SaveAdapter)
	if !ok {
		return nil, fmt.Errorf("游戏模块 %q 未提供 PS5 存档格式适配能力", module.Manifest().ID)
	}
	return adapter, nil
}

func ps5RecordTitleID(record ps5DownloadRecord) string {
	for _, entry := range record.Entries {
		if titleID := strings.ToUpper(strings.TrimSpace(entry.TitleID)); titleID != "" {
			return titleID
		}
	}
	return ""
}

// validateImportedPack asks the module that owns the download to verify the
// assembled import pack. Modules opt in through gamemodule.PackValidator.
func (m *ps5TransferManager) validateImportedPack(packPath, moduleID, titleID string) error {
	module, ok := m.resolveModule(moduleID, titleID)
	if !ok {
		// Test managers without a catalog keep the historical no-op behavior.
		if m.moduleCatalog == nil {
			return nil
		}
		return fmt.Errorf("下载记录对应的游戏模块 %q 未注册", moduleID)
	}
	validator, ok := module.(gamemodule.PackValidator)
	if !ok {
		return nil
	}
	return validator.ValidatePack(packPath)
}
