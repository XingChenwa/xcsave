package main

import (
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The manifest's platforms describe save data (e.g. PS5), not host OS.
// Local imports may lack the OS/arch filter used by the online catalog.
func checkModulePlatform(dir, command string) error {
	if runtime.GOOS != "darwin" || command == "" {
		return nil
	}
	switch strings.ToLower(filepath.Ext(command)) {
	case ".exe", ".cmd", ".bat", ".com", ".msi":
		return errors.New("此模块使用 Windows 入口，请选择 macOS 版本")
	}
	if !strings.ContainsAny(command, `/\`) && !strings.HasPrefix(command, ".") {
		// A PATH interpreter can be installed separately after import.
		return nil
	}
	if _, err := resolveExternalModulePath(dir, command); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	path := strings.ReplaceAll(command, `\`, "/")
	info, err := root.Stat(path)
	if err != nil {
		return fmt.Errorf("模块入口不可用：%w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return errors.New("模块入口需要是具有执行权限的 macOS 程序或脚本")
	}
	f, err := root.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return checkMacModuleHeader(f, runtime.GOARCH)
}

// Only inspect bounded headers at discovery. macOS itself checks the
// executable, signature and any required Rosetta translation at launch.
func checkMacModuleHeader(r io.Reader, arch string) error {
	var header [8]byte
	_, err := io.ReadFull(r, header[:])
	if err == nil {
		if string(header[:2]) == "#!" {
			return nil
		}
		compatible := func(cpu uint32) bool {
			return cpu == uint32(macho.CpuAmd64) || (arch == "arm64" && cpu == uint32(macho.CpuArm64))
		}
		if binary.LittleEndian.Uint32(header[:]) == macho.Magic64 && compatible(binary.LittleEndian.Uint32(header[4:])) {
			return nil
		}
		// Universal Mach-O files contain a table of 32- or 64-bit offsets.
		magic := binary.BigEndian.Uint32(header[:])
		if magic == macho.MagicFat || magic == 0xcafebabf {
			var record [32]byte
			width := 20
			if magic == 0xcafebabf {
				width = 32
			}
			count := binary.BigEndian.Uint32(header[4:])
			for i := uint32(0); i < count && i < 64; i++ {
				if _, err := io.ReadFull(r, record[:width]); err != nil {
					break
				}
				if compatible(binary.BigEndian.Uint32(record[:4])) {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("此模块入口不兼容 macOS %s，请安装对应架构的程序或可执行脚本", arch)
}

func lookupModuleTool(command string) (string, error) {
	path, err := exec.LookPath(command)
	if runtime.GOOS != "darwin" || !errors.Is(err, exec.ErrNotFound) {
		return path, err
	}
	// Finder-launched apps do not inherit the interactive shell's Homebrew
	// PATH. Limit fallbacks to known interpreters and never search the CWD.
	switch command {
	case "python":
		command = "python3"
		if path, err = exec.LookPath(command); !errors.Is(err, exec.ErrNotFound) {
			return path, err
		}
	case "python3", "node":
	default:
		return path, err
	}
	for _, prefix := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if tool, e := exec.LookPath(filepath.Join(prefix, command)); e == nil {
			return tool, nil
		}
	}
	return path, err
}
