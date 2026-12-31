package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type moduleCatalogDependency struct {
	path string
	info os.FileInfo
}

type moduleCatalogPackageEntry struct {
	version      string
	dependencies []moduleCatalogDependency
	pkg          externalModulePackage
}

type moduleArtworkEntry struct {
	info os.FileInfo
	data string
	used uint64
}

var moduleDiscoveryCache = struct {
	sync.Mutex
	packages map[string]moduleCatalogPackageEntry
	artwork  map[string]moduleArtworkEntry
	bytes    int
	clock    uint64
}{packages: make(map[string]moduleCatalogPackageEntry), artwork: make(map[string]moduleArtworkEntry)}

func moduleDirectories(root string) []string {
	entries, _ := os.ReadDir(root)
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		paths = append(paths, filepath.Join(root, name))
	}
	return paths
}

func unchangedModuleFile(previous, current os.FileInfo) bool {
	return previous != nil && current != nil && sameModuleFileIdentity(previous, current) &&
		previous.Size() == current.Size() && previous.Mode() == current.Mode() &&
		previous.ModTime() == current.ModTime()
}

// Cache discovery metadata only. Starting, installing and rolling back a
// module continue to use loadExternalModulePackage and fresh package checks.
func loadCatalogModulePackage(dir string) (externalModulePackage, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return externalModulePackage{}, err
	}
	moduleDiscoveryCache.Lock()
	cached, found := moduleDiscoveryCache.packages[dir]
	moduleDiscoveryCache.Unlock()
	if found && cached.version == betaVersion {
		unchanged := true
		for _, dependency := range cached.dependencies {
			info, err := os.Stat(dependency.path)
			if err != nil || !unchangedModuleFile(dependency.info, info) {
				unchanged = false
				break
			}
		}
		if unchanged {
			return cached.pkg, nil
		}
	}
	manifestBefore, statErr := os.Stat(filepath.Join(dir, "module.json"))
	pkg, err := loadExternalModulePackage(dir)
	if err != nil {
		return pkg, err
	}
	paths := []string{filepath.Join(dir, "module.json")}
	if working := pkg.Manifest.Entry.WorkingDir; working != "" {
		if name, err := resolveExternalModulePath(dir, working); err == nil {
			paths = append(paths, name)
		}
	}
	command := pkg.Manifest.Entry.Command
	if pkg.Manifest.Entry.Type == "external" && command != "" {
		if name, err := resolveExternalModulePath(dir, command); err == nil {
			paths = append(paths, name)
		}
	}
	entry := moduleCatalogPackageEntry{version: betaVersion, pkg: pkg}
	for _, name := range paths {
		info, err := os.Stat(name)
		if err != nil {
			return pkg, nil
		}
		entry.dependencies = append(entry.dependencies, moduleCatalogDependency{path: name, info: info})
	}
	if statErr != nil || !unchangedModuleFile(manifestBefore, entry.dependencies[0].info) {
		return pkg, nil
	}
	moduleDiscoveryCache.Lock()
	if len(moduleDiscoveryCache.packages) >= 2048 {
		clear(moduleDiscoveryCache.packages)
	}
	moduleDiscoveryCache.packages[dir] = entry
	moduleDiscoveryCache.Unlock()
	return pkg, nil
}

func cachedModuleArtwork(path string, info os.FileInfo) (string, bool) {
	moduleDiscoveryCache.Lock()
	defer moduleDiscoveryCache.Unlock()
	entry, found := moduleDiscoveryCache.artwork[path]
	if !found || !unchangedModuleFile(entry.info, info) {
		return "", false
	}
	moduleDiscoveryCache.clock++
	entry.used = moduleDiscoveryCache.clock
	moduleDiscoveryCache.artwork[path] = entry
	return entry.data, true
}

func rememberModuleArtwork(path string, info os.FileInfo, data string) {
	const budget = 24 << 20
	moduleDiscoveryCache.Lock()
	defer moduleDiscoveryCache.Unlock()
	if previous, found := moduleDiscoveryCache.artwork[path]; found {
		moduleDiscoveryCache.bytes -= len(previous.data)
	}
	moduleDiscoveryCache.clock++
	moduleDiscoveryCache.artwork[path] = moduleArtworkEntry{info: info, data: data, used: moduleDiscoveryCache.clock}
	moduleDiscoveryCache.bytes += len(data)
	for moduleDiscoveryCache.bytes > budget || len(moduleDiscoveryCache.artwork) > 256 {
		var oldestPath string
		var oldest uint64 = ^uint64(0)
		for name, entry := range moduleDiscoveryCache.artwork {
			if entry.used < oldest {
				oldestPath, oldest = name, entry.used
			}
		}
		moduleDiscoveryCache.bytes -= len(moduleDiscoveryCache.artwork[oldestPath].data)
		delete(moduleDiscoveryCache.artwork, oldestPath)
	}
}
