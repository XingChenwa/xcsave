package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Keep host compatibility independent of the Go toolchain's version syntax.
// Desktop versions and module requirements use SemVer, including prereleases.
var moduleVersionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

type moduleVersion struct {
	core [3]uint64
	pre  []string
}

func parseModuleVersion(value string) (moduleVersion, error) {
	var version moduleVersion
	match := moduleVersionPattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return version, fmt.Errorf("无效的版本号 %q（需要 major.minor.patch）", value)
	}
	for index := range version.core {
		number, err := strconv.ParseUint(match[index+1], 10, 64)
		if err != nil {
			return version, fmt.Errorf("版本号超出范围：%q", value)
		}
		version.core[index] = number
	}
	if match[4] != "" {
		version.pre = strings.Split(match[4], ".")
		for _, part := range version.pre {
			if numericVersionPart(part) && len(part) > 1 && part[0] == '0' {
				return version, fmt.Errorf("预发布版本的数字不能有前导零：%q", value)
			}
		}
	}
	return version, nil
}

func numericVersionPart(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return value != ""
}

func compareModuleVersions(left, right moduleVersion) int {
	for index := range left.core {
		if left.core[index] < right.core[index] {
			return -1
		}
		if left.core[index] > right.core[index] {
			return 1
		}
	}
	if len(left.pre) == 0 && len(right.pre) == 0 {
		return 0
	}
	if len(left.pre) == 0 {
		return 1
	}
	if len(right.pre) == 0 {
		return -1
	}
	for index := 0; index < len(left.pre) && index < len(right.pre); index++ {
		a, b := left.pre[index], right.pre[index]
		if a == b {
			continue
		}
		aNumeric, bNumeric := numericVersionPart(a), numericVersionPart(b)
		if aNumeric && !bNumeric {
			return -1
		}
		if !aNumeric && bNumeric {
			return 1
		}
		if aNumeric && len(a) != len(b) {
			if len(a) < len(b) {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	}
	if len(left.pre) < len(right.pre) {
		return -1
	}
	if len(left.pre) > len(right.pre) {
		return 1
	}
	return 0
}

func checkModuleHostVersion(minimum string) error {
	if strings.TrimSpace(minimum) == "" {
		return nil
	}
	required, err := parseModuleVersion(minimum)
	if err != nil {
		return fmt.Errorf("minHostVersion 无效：%w", err)
	}
	current, err := parseModuleVersion(betaVersion)
	if err != nil {
		return fmt.Errorf("无法检查宿主版本：%w", err)
	}
	if compareModuleVersions(current, required) < 0 {
		return fmt.Errorf("模块需要宿主 %s 或更新版本，当前为 %s，请先升级宿主", minimum, betaVersion)
	}
	return nil
}
