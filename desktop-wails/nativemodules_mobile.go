//go:build android || ios || native_modules_test

package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"

	native "xcsave/native-modules"
)

func nativeModulePackages() []externalModulePackage {
	packages := make([]externalModulePackage, 0, 2)
	for _, raw := range native.Manifests() {
		var manifest externalModuleManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			panic(err)
		}
		manifest.Assets = externalModuleAssets{}
		packages = append(packages, externalModulePackage{Manifest: manifest})
	}
	return packages
}

func newNativeModuleHandler(pkg externalModulePackage, workspace RawWorkspaceManifest, prefs ModulePreferences, token string) (http.Handler, error) {
	assets, err := native.PrepareAssets(pkg.Manifest.ID, filepath.Join(accountDataDir(), "native-resources"))
	if err != nil {
		return nil, err
	}
	return native.NewHandler(pkg.Manifest.ID, native.Config{WorkspaceID: workspace.ID, WorkspaceDir: workspace.WorkspaceDir,
		DataDir: filepath.Join(accountDataDir(), "module-data", pkg.Manifest.ID), Configuration: prefs.Config, Token: token, AssetsDir: assets})
}
