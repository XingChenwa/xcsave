package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// runSelfTest checks the host without requiring a built-in game module.
//
// Usage:
//
//	xcsaveps5-desktop-beta.exe -selftest             # module-less host check
//	xcsaveps5-desktop-beta.exe -selftest <savefile>  # only when a compiled module is registered
//
// The host no longer contains the GTA6 editor; module-specific save checks
// belong to the module integration / its own test suite.
func runSelfTest(path string) error {
	started := time.Now()
	desktop := NewDesktop()
	appInfo := desktop.AppInfo()
	modules := desktop.GameModules()
	fmt.Printf("host: %s %s (build %s), modules: %d\n", appInfo.Product, appInfo.Version, appInfo.Build, len(modules))

	if len(modules) == 0 {
		if path != "" {
			return fmt.Errorf("没有已注册的游戏模块，无法打开存档：%s", path)
		}
		_ = desktop.account.accountStatus()
		fmt.Printf("selftest ok: module-less host ready (%s)\n", time.Since(started).Round(time.Millisecond))
		return nil
	}
	if path == "" {
		return fmt.Errorf("用法：-selftest <存档路径>（当前有 %d 个已注册模块）", len(modules))
	}

	openInfo, err := desktop.OpenPath(path)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	if len(openInfo.Slots) == 0 {
		return fmt.Errorf("open: no slots found")
	}
	slot := openInfo.Slots[0].File
	fmt.Printf("open: %d slot(s), first=%s, %d section(s), %d pending\n",
		len(openInfo.Slots), slot, len(openInfo.Sections), len(openInfo.PendingSections))

	exportName := slotExportName(openInfo.Slots, slot)
	outDir := filepath.Join(os.TempDir(), "xcsave_desktop_selftest")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("mkdir selftest dir: %w", err)
	}
	out := filepath.Join(outDir, exportName)
	defer os.RemoveAll(outDir)
	exported, err := desktop.ExportSaveTo(slot, out)
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	check := NewDesktop()
	reopened, err := check.OpenPath(out)
	if err != nil {
		return fmt.Errorf("reopen exported %s: %w", exportName, err)
	}
	fmt.Printf("export(%s): %d bytes, reopened %d slot(s) in %s\n",
		exportName, exported.Bytes, len(reopened.Slots), time.Since(started).Round(time.Millisecond))
	return nil
}
