package modulehub

import (
	"fmt"
	"strings"
)

const PortableMinHost = "1.0.31"
const PortableStreamMinHost = "1.0.46"
const PortableStreamTransport = "stdio-stream-v1"
const PortableWebMinHost = "1.0.47"

func MobileHost(os string) bool { return os == "android" || os == "ios" }

// A portable package is published once, separately from native OS packages.
func ModuleTargetMatches(release Release, os, arch string) bool {
	if len(release.Hosts) > 0 {
		supported := false
		for _, host := range release.Hosts {
			supported = supported || host == os
		}
		if !supported {
			return false
		}
	}
	return release.OS == os && release.Arch == arch || release.OS == "any" && release.Arch == "wasm32"
}

func ValidateModuleEntry(e Entry, hosts []string, minimum string) error {
	seen := map[string]bool{}
	for _, host := range hosts {
		if seen[host] || (host != "windows" && host != "darwin" && host != "linux" && host != "android" && host != "ios") {
			return fmt.Errorf("hosts 含未知或重复的客户端系统")
		}
		seen[host] = true
	}
	if e.Type == "wasm" {
		if e.WebRoot != "" {
			if _, err := SafeMember(e.WebRoot); err != nil || e.Transport != PortableStreamTransport {
				return fmt.Errorf("WASM 网页入口需要安全的 webRoot 路径和 stdio-stream-v1")
			}
			if c, err := CompareVersions(minimum, PortableWebMinHost); err != nil || c < 0 {
				return fmt.Errorf("WASM 网页模块需要 minHostVersion 至少为 %s", PortableWebMinHost)
			}
		}
		if e.WebAssets != "" {
			if _, err := SafeMember(e.WebAssets); err != nil || e.WebRoot == "" {
				return fmt.Errorf("webAssets 需要安全的模块内路径和 webRoot")
			}
		}
		if e.Transport != "" && e.Transport != PortableStreamTransport {
			return fmt.Errorf("未知的 WASM 请求传输方式")
		}
		if e.Transport == PortableStreamTransport {
			if c, err := CompareVersions(minimum, PortableStreamMinHost); err != nil || c < 0 {
				return fmt.Errorf("持续运行的 WASM 模块需要 minHostVersion 至少为 %s", PortableStreamMinHost)
			}
		}
		if _, err := SafeMember(e.Command); err != nil || !strings.HasSuffix(e.Command, ".wasm") || e.URL != "" || len(e.Args) != 0 || len(e.Env) != 0 || e.WorkingDir != "" {
			return fmt.Errorf("WASM 入口需要模块内的 .wasm 文件，不支持 URL、args、env 或 workingDir")
		}
		if c, err := CompareVersions(minimum, PortableMinHost); err != nil || c < 0 {
			return fmt.Errorf("WASM 模块需要 minHostVersion 至少为 %s", PortableMinHost)
		}
		return nil
	}
	if e.WebRoot != "" || e.WebAssets != "" || e.Transport != "" || e.Type != "external" || e.Command == "" && e.URL == "" {
		return fmt.Errorf("模块入口需要 external 或 wasm")
	}
	for _, host := range hosts {
		if MobileHost(host) {
			return fmt.Errorf("手机端模块请使用 WASM 入口，不能启动桌面后端程序")
		}
	}
	return nil
}

func ModuleHostCompatible(e Entry, hosts []string, host string) error {
	if len(hosts) > 0 {
		found := false
		for _, h := range hosts {
			found = found || h == host
		}
		if !found {
			return fmt.Errorf("此模块未声明支持 %s", host)
		}
	}
	if MobileHost(host) && e.Type != "wasm" {
		return fmt.Errorf("此模块需要桌面后端，开发者可将解析器编译为 WASI 以支持安卓和 iOS")
	}
	return nil
}
