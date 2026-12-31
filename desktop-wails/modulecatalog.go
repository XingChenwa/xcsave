package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"xcsave/modulehub"
)

// ModuleCatalog is the installed-module source for every host UI surface.
// Invalid/incompatible packages remain visible with diagnostics, but cannot run.
func (d *Desktop) ModuleCatalog() []ExternalModuleInfo {
	entries := make([]ExternalModuleInfo, 0)
	if modulehub.MobileHost(runtime.GOOS) {
		for _, pkg := range nativeModulePackages() {
			info := d.externalModuleInfo(pkg)
			info.Bundled = true
			if err := checkModuleHostVersion(pkg.Manifest.MinHostVersion); err != nil {
				info.Compatible = false
				info.Error = err.Error()
			}
			entries = append(entries, info)
		}
		return entries
	}
	installed := make(map[string]bool)
	for _, manifest := range d.GameModules() {
		authors := make([]modulehub.Author, 0, len(manifest.Authors))
		for _, name := range manifest.Authors {
			authors = append(authors, modulehub.Author{Name: name})
		}
		platforms := make([]string, 0, len(manifest.Platforms))
		for _, platform := range manifest.Platforms {
			platforms = append(platforms, string(platform))
		}
		entries = append(entries, ExternalModuleInfo{
			Authors: authors,
			Kind:    "builtin", Compatible: true, ID: manifest.ID,
			Version: manifest.Version, Name: manifest.Name.Display(),
			ShortName: manifest.ShortName.Display(), Subtitle: manifest.Subtitle.Display(),
			Description: manifest.Description.Display(), Platforms: platforms,
			TitleIDs: manifest.TitleIDs, CategoryCount: manifest.CategoryCount,
			SaveExtensions: manifest.SaveExtensions, ModuleDocs: manifest.Docs, Status: "ready",
		})
		installed[manifest.ID] = true
	}
	root := externalModulesRoot()
	directories, _ := os.ReadDir(root)
	for _, directory := range directories {
		name := directory.Name()
		if !directory.IsDir() || directory.Type()&os.ModeSymlink != 0 || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		dir := filepath.Join(root, name)
		if _, err := os.Stat(filepath.Join(dir, "module.json")); err != nil {
			continue
		}
		pkg, err := loadCatalogModulePackage(dir)
		var info ExternalModuleInfo
		if err == nil {
			info = d.externalModuleInfo(pkg)
		} else {
			// Best-effort labels let the user identify a broken package.
			raw, _ := os.ReadFile(filepath.Join(dir, "module.json"))
			var manifest externalModuleManifest
			_ = json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &manifest)
			info = ExternalModuleInfo{
				Authors: manifest.Authors, Language: manifest.Language, Homepage: manifest.Homepage,
				Kind: "external", ID: manifest.ID, Name: manifest.Name.display(), Version: manifest.Version,
				Platforms: manifest.Platforms, TitleIDs: manifest.TitleIDs,
				Status: "incompatible", Error: err.Error(),
			}
			if !externalModuleIDPattern(info.ID) {
				info.ID = "invalid:" + name
			}
			if info.Name == "" {
				info.Name = name
			}
		}
		if installed[info.ID] {
			info.Compatible = false
			info.Status = "incompatible"
			info.Error = "存在重复模块 ID：" + info.ID
			info.ID = "duplicate:" + name
		}
		installed[info.ID] = true
		entries = append(entries, info)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries
}

func (d *Desktop) OpenModulesFolder() error {
	root := externalModulesRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	return openFolderPath(root)
}
