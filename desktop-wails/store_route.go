package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func (d *Desktop) StoreDownloadRoute() string {
	return "official"
}
func (d *Desktop) SetStoreDownloadRoute(route string) error {
	if route != "official" {
		return fmt.Errorf("下载线路无效")
	}
	dir := accountDataDir()
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(dir, "store-download-route"), []byte(route), 0600)
}
func clientPackageRoute(source, route string) (string, error) {
	return "", fmt.Errorf("模块与主题请登录后通过官方服务下载")
}
