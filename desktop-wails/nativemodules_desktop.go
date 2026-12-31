//go:build !android && !ios && !native_modules_test

package main

import (
	"fmt"
	"net/http"
)

func nativeModulePackages() []externalModulePackage { return nil }
func newNativeModuleHandler(externalModulePackage, RawWorkspaceManifest, ModulePreferences, string) (http.Handler, error) {
	return nil, fmt.Errorf("桌面模块请安装当前系统的原生运行包")
}
