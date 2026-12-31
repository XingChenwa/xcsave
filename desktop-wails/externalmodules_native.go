package main

import (
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"fmt"
	"runtime"
	"strings"
)

// Native packages carry their own compiled executable. A system interpreter,
// script, remote URL or executable for another host cannot enter this path.
func checkNativeModuleExecutable(dir, command, hostOS, hostArch string) error {
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("原生模块必须包含本系统的编译程序")
	}
	name, err := resolveExternalModulePath(dir, command)
	if err != nil {
		return fmt.Errorf("原生模块入口必须是模块包内的编译程序：%w", err)
	}
	wrong := fmt.Errorf("模块入口不是 %s / %s 的原生可执行程序", hostOS, hostArch)
	switch hostOS {
	case "windows":
		binary, err := pe.Open(name)
		if err != nil {
			return wrong
		}
		defer binary.Close()
		if binary.FileHeader.Characteristics&pe.IMAGE_FILE_DLL != 0 {
			return wrong
		}
		if hostArch == "amd64" && binary.Machine == pe.IMAGE_FILE_MACHINE_AMD64 || hostArch == "arm64" && binary.Machine == pe.IMAGE_FILE_MACHINE_ARM64 {
			return nil
		}
	case "darwin":
		wanted := macho.CpuAmd64
		if hostArch == "arm64" {
			wanted = macho.CpuArm64
		} else if hostArch != "amd64" {
			return wrong
		}
		if binary, err := macho.Open(name); err == nil {
			defer binary.Close()
			if binary.Cpu == wanted && binary.Type == macho.TypeExec {
				return nil
			}
		} else if fat, err := macho.OpenFat(name); err == nil {
			defer fat.Close()
			for _, binary := range fat.Arches {
				if binary.Cpu == wanted && binary.Type == macho.TypeExec {
					return nil
				}
			}
		}
	case "linux":
		binary, err := elf.Open(name)
		if err != nil {
			return wrong
		}
		defer binary.Close()
		if binary.Type != elf.ET_EXEC && binary.Type != elf.ET_DYN {
			return wrong
		}
		if hostArch == "amd64" && binary.Machine == elf.EM_X86_64 || hostArch == "arm64" && binary.Machine == elf.EM_AARCH64 {
			return nil
		}
	}
	return wrong
}

func currentNativeModuleExecutable(dir string, manifest externalModuleManifest) error {
	if manifest.Entry.Type != "external" {
		return fmt.Errorf("通用运行层已停用，请安装当前系统的原生模块")
	}
	return checkNativeModuleExecutable(dir, manifest.Entry.Command, runtime.GOOS, runtime.GOARCH)
}
