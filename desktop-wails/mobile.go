package main

import (
	"context"
	"fmt"
	"github.com/wailsapp/wails/v3/pkg/application"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"xcsave/modulehub"
)

var mobileRootGranted atomic.Bool

type MobileAccess struct {
	Platform     string `json:"platform"`
	RootRequired bool   `json:"rootRequired"`
	RootGranted  bool   `json:"rootGranted"`
	Message      string `json:"message"`
}

func isMobileHost() bool { return modulehub.MobileHost(runtime.GOOS) }

func (d *Desktop) MobileAccessStatus() MobileAccess {
	s := MobileAccess{Platform: runtime.GOOS, RootRequired: false, RootGranted: mobileRootGranted.Load()}
	if s.Platform == "android" {
		s.Message = "通过系统文件选择器导入与导出存档，无需 Root。仅访问本应用及用户选择的文件，不扫描其他应用的私有目录。"
	}
	if s.Platform == "ios" {
		s.Message = "iPhone 和 iPad 通过系统文件选择器导入与导出存档，仅访问本应用及用户授权的文件，不能直接读取其他应用的私有存档。"
	}
	return s
}

// This is an explicit, bounded permission probe on an already-rooted device.
// It neither roots the device nor changes its security configuration.
func (d *Desktop) RequestMobileRoot() (MobileAccess, error) {
	if runtime.GOOS != "android" {
		return d.MobileAccessStatus(), fmt.Errorf("此授权仅适用于 Android")
	}
	mobileRootGranted.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "su", "-c", "id").Output()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(output)), "uid=0(") {
		return d.MobileAccessStatus(), fmt.Errorf("未获得 Root 授权。请在已 Root 的设备上允许 xcsave 的授权请求")
	}
	mobileRootGranted.Store(true)
	return d.MobileAccessStatus(), nil
}

func configureMobileOptions(o *application.Options) {
	if !isMobileHost() {
		return
	}
	o.SingleInstance = nil
	o.DisableDefaultSignalHandler = true
	o.Description = "xcsave · 随身存档库"
	o.IOS.DisableBounce = true
	o.IOS.DisableLinkPreview = true
}
