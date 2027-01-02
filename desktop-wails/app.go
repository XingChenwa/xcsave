package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsavebeta/gamemodule"
	"xcsavebeta/internal/lanaccess"
	moduleregistry "xcsavebeta/modules"
)

// Desktop is the Wails service exposed to the frontend. It is a game-agnostic
// host: save semantics live in the registered game modules
// (desktop-wails/modules/<game>/), while this service owns dialogs, module
// selection, the PS5 platform services, account and service clients.
type Desktop struct {
	lan           lanaccess.Manager
	links         appLinkMailbox
	logs          *clientLog
	shares        saveDrafts
	pc            pcManager
	storeOverride string // injected only by Go integration tests
	mu            sync.Mutex
	opened        *OpenResult
	registry      *gamemodule.Registry
	activeModule  string
	account       *accountClient
	garlic        *garlicClient
	ps5pair       *ps5PairingManager
	ps5transfer   *ps5TransferManager
	bridgeMu      sync.Mutex
	bridge        *hostBridgeServer
	externalMu    sync.Mutex
	external      *externalModuleRuntime
	storeMu       sync.Mutex
	store         *moduleTransferManager
}

func NewDesktop() *Desktop {
	return newDesktopWithLogs(newClientLog(accountDataDir()))
}

func newDesktopWithLogs(logs *clientLog) *Desktop {
	// Apply the profile's last node choice before any client is constructed so
	// the very first background request already respects it.
	applyServiceNodePreference()
	d := &Desktop{
		logs:     logs,
		registry: gamemodule.NewRegistry(),
		account:  newAccountClient(),
		garlic:   newGarlicClient(),
	}
	if err := moduleregistry.RegisterAll(d.registry); err != nil {
		panic(fmt.Sprintf("register game modules: %v", err))
	}
	d.ps5pair = newPS5PairingManager(d.garlic)
	d.ps5transfer = newPS5TransferManager(d.garlic, func() (gamemodule.Manifest, error) {
		module, err := d.activeGameModule()
		if err != nil {
			return gamemodule.Manifest{}, err
		}
		return module.Manifest(), nil
	})
	d.garlic.logs = logs
	d.garlic.moon.logs = logs
	d.ps5pair.logs = logs
	d.ps5transfer.logs = logs
	d.ps5transfer.moduleCatalog = d.registry
	d.ps5transfer.exportEdited = d.exportWholeForUpload
	return d
}

// SlotInfo/SectionInfo/GroupInfo/OpenResult/ExportResult are shared with the
// game-module contract. The aliases keep the existing Wails bindings and tests
// source-compatible while the host routes saves through the registry.
type SlotInfo = gamemodule.SlotInfo
type SectionInfo = gamemodule.SectionInfo
type GroupInfo = gamemodule.GroupInfo
type OpenResult = gamemodule.OpenResult
type ExportResult = gamemodule.ExportResult
type SectionsResult = gamemodule.SectionsResult

// OpenSave opens the native file dialog with filters declared by the selected
// game module, then routes the chosen file through OpenPath.
func (d *Desktop) OpenSave() (OpenResult, error) {
	directory := ""
	if root, err := d.ps5transfer.effectiveBackupRoot(); err == nil && strings.TrimSpace(root) != "" {
		if info, statErr := os.Stat(root); statErr == nil && info.IsDir() {
			directory = root
		}
	}
	module, err := d.moduleForOpen("")
	if err != nil {
		return OpenResult{}, err
	}
	filters := moduleFileFilters(module.Manifest())
	path, err := application.Get().Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                "选择存档",
		Directory:            directory,
		CanChooseFiles:       true,
		CanChooseDirectories: false,
		Filters:              filters,
	}).PromptForSingleSelection()
	if err != nil {
		return OpenResult{}, err
	}
	if path == "" {
		return OpenResult{}, fmt.Errorf("cancelled")
	}
	return d.OpenPath(path)
}

// moduleFileFilters builds native dialog filters from manifest.saveExtensions.
// Modules that do not declare extensions get an all-files picker.
func moduleFileFilters(manifest gamemodule.Manifest) []application.FileFilter {
	filters := make([]application.FileFilter, 0, 2)
	patterns := make([]string, 0, len(manifest.SaveExtensions))
	for _, extension := range manifest.SaveExtensions {
		extension = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(extension)), ".")
		if extension != "" {
			patterns = append(patterns, "*."+extension)
		}
	}
	if len(patterns) > 0 {
		filters = append(filters, application.FileFilter{
			DisplayName: "存档文件 (" + strings.Join(patterns, ";") + ")",
			Pattern:     strings.Join(patterns, ";"),
		})
	}
	filters = append(filters, application.FileFilter{DisplayName: "全部文件 (*.*)", Pattern: "*.*"})
	return filters
}

// Sections exposes the active module's static section metadata before a save
// is opened. Modules opt in through gamemodule.SectionProvider.
func (d *Desktop) Sections() (SectionsResult, error) {
	module, err := d.activeGameModule()
	if err != nil {
		return SectionsResult{}, err
	}
	provider, ok := module.(gamemodule.SectionProvider)
	if !ok {
		return SectionsResult{},
			fmt.Errorf("游戏模块 %q 未提供静态分类元数据", module.Manifest().ID)
	}
	return provider.Sections()
}

// slotExportName returns the slot's own file name (memory.dat / SARC0000) used
// as the default export file name and dialog title.
func slotExportName(slots []SlotInfo, slot string) string {
	for _, s := range slots {
		if s.File == slot {
			if s.Inner != "" {
				return safeLeafName(s.Inner)
			}
			if s.Name != "" {
				return safeLeafName(s.Name)
			}
		}
	}
	return safeLeafName(slot)
}

func safeLeafName(name string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if index := strings.LastIndex(clean, "/"); index >= 0 {
		clean = clean[index+1:]
	}
	if clean == "" || clean == "." || clean == ".." {
		return "save.dat"
	}
	return clean
}

// ExportSave opens the native save dialog and writes the current slot through
// the active module's ExportSlot implementation.
func (d *Desktop) ExportSave(slot string) (ExportResult, error) {
	d.mu.Lock()
	opened := d.opened
	d.mu.Unlock()
	if opened == nil {
		return ExportResult{}, fmt.Errorf("尚未打开存档")
	}
	name := slotExportName(opened.Slots, slot)
	dir := filepath.Dir(opened.Path)
	filters := make([]application.FileFilter, 0, 2)
	if ext := strings.ToLower(filepath.Ext(name)); ext != "" {
		filters = append(filters, application.FileFilter{
			DisplayName: strings.ToUpper(strings.TrimPrefix(ext, ".")) + " 存档 (*" + ext + ")",
			Pattern:     "*" + ext,
		})
	}
	filters = append(filters, application.FileFilter{DisplayName: "全部文件 (*.*)", Pattern: "*.*"})
	target, err := application.Get().Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:     "导出 " + name,
		Directory: dir,
		Filename:  name,
		Filters:   filters,
	}).PromptForSingleSelection()
	if err != nil {
		return ExportResult{}, err
	}
	if target == "" {
		return ExportResult{}, fmt.Errorf("cancelled")
	}
	return d.ExportSaveTo(slot, target)
}

// exportWholeForUpload lets the PS5 platform pipeline export the whole current
// pack through whichever game module provides the optional capability.
func (d *Desktop) exportWholeForUpload(packPath, outputPath string) error {
	module, err := d.activeGameModule()
	if err != nil {
		return err
	}
	exporter, ok := module.(gamemodule.WholePackExporter)
	if !ok {
		return fmt.Errorf("游戏模块 %q 不支持 PS5 整包传回", module.Manifest().ID)
	}
	return exporter.ExportWholeForUpload(packPath, outputPath)
}
