package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"xcsave/modulehub"
)

type bundledModuleFile struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type bundledModule struct {
	Manifest json.RawMessage              `json:"manifest"`
	Package  string                       `json:"package"`
	SHA256   string                       `json:"sha256"`
	Size     int64                        `json:"size"`
	Files    map[string]bundledModuleFile `json:"files"`
}
type bundledModuleIndex struct {
	SchemaVersion int             `json:"schemaVersion"`
	Modules       []bundledModule `json:"modules"`
}

var signedModuleIndex = sync.OnceValues(func() (bundledModuleIndex, error) {
	return readBundledModuleIndex(bundledModuleSource())
})

func readBundledModuleIndex(source fs.FS) (bundledModuleIndex, error) {
	var index bundledModuleIndex
	if source == nil {
		return index, fmt.Errorf("当前应用没有内置模块资源")
	}
	raw, err := fs.ReadFile(source, "index.json")
	if err != nil {
		return index, err
	}
	if err = json.Unmarshal(raw, &index); err != nil {
		return index, err
	}
	if index.SchemaVersion != 1 || len(index.Modules) == 0 || len(index.Modules) > 1000 {
		return index, fmt.Errorf("内置模块目录无效")
	}
	seen := map[string]bool{}
	for _, entry := range index.Modules {
		var m externalModuleManifest
		if err = json.Unmarshal(entry.Manifest, &m); err != nil {
			return index, err
		}
		if !externalModuleIDPattern(m.ID) || seen[m.ID] || m.Entry.Type != "wasm" {
			return index, fmt.Errorf("内置模块身份无效")
		}
		seen[m.ID] = true
		if entry.Package != "packages/"+m.ID+".zip" || !modulehub.HashPattern.MatchString(entry.SHA256) || entry.Size <= 0 || entry.Size > modulehub.MaxPackageBytes || len(entry.Files) == 0 || len(entry.Files) > modulehub.MaxFiles {
			return index, fmt.Errorf("内置模块校验信息无效")
		}
		for name, file := range entry.Files {
			if _, err = modulehub.SafeMember(name); err != nil {
				return index, err
			}
			if !modulehub.HashPattern.MatchString(file.SHA256) || file.Size < 0 || file.Size > modulehub.MaxPackageBytes {
				return index, fmt.Errorf("内置模块文件信息无效")
			}
		}
		shared := modulehub.Entry{Type: m.Entry.Type, Command: m.Entry.Command, Transport: m.Entry.Transport, WebRoot: m.Entry.WebRoot, WebAssets: m.Entry.WebAssets}
		if err = modulehub.ModuleHostCompatible(shared, m.Hosts, "ios"); err != nil {
			return index, err
		}
	}
	return index, nil
}

// Catalog discovery does not extract 49 packages or start any module.
func bundledModulePackages() ([]externalModulePackage, error) {
	index, err := signedModuleIndex()
	if err != nil {
		return nil, err
	}
	packages := make([]externalModulePackage, 0, len(index.Modules))
	for _, entry := range index.Modules {
		var m externalModuleManifest
		if err = json.Unmarshal(entry.Manifest, &m); err != nil {
			return nil, err
		}
		// Artwork stays in the archive until selected. The host never reads an
		// unverified mutable image path while displaying the signed catalog.
		m.Assets = externalModuleAssets{}
		packages = append(packages, externalModulePackage{Dir: filepath.Join(externalModulesRoot(), m.ID), Manifest: m})
	}
	return packages, nil
}

func hostModulePackages() []externalModulePackage {
	if modulehub.MobileHost(runtime.GOOS) {
		return nativeModulePackages()
	}
	return scanExternalModulePackages(externalModulesRoot())
}

func verifyBundledModuleDirectory(root string, entry bundledModule) error {
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(name string, info fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if info.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("内置模块不能包含链接")
		}
		if info.IsDir() {
			return nil
		}
		if !info.Type().IsRegular() {
			return fmt.Errorf("内置模块包含特殊文件")
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		expected, ok := entry.Files[rel]
		if !ok {
			return fmt.Errorf("内置模块出现未签入应用的文件：%s", rel)
		}
		hash, size, err := modulehub.HashFile(name)
		if err != nil {
			return err
		}
		if hash != expected.SHA256 || size != expected.Size {
			return fmt.Errorf("内置模块文件被更改：%s", rel)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) != len(entry.Files) {
		return fmt.Errorf("内置模块文件不完整")
	}
	return nil
}

func prepareBundledModule(source fs.FS, entry bundledModule, root string) (externalModulePackage, error) {
	var manifest externalModuleManifest
	if err := json.Unmarshal(entry.Manifest, &manifest); err != nil {
		return externalModulePackage{}, err
	}
	if !externalModuleIDPattern(manifest.ID) {
		return externalModulePackage{}, fmt.Errorf("内置模块 ID 无效")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return externalModulePackage{}, err
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return externalModulePackage{}, fmt.Errorf("内置模块目录无效")
	}
	target := filepath.Join(root, manifest.ID)
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		stage, err := os.MkdirTemp(root, ".bundled-")
		if err != nil {
			return externalModulePackage{}, err
		}
		defer os.RemoveAll(stage)
		input, err := source.Open(entry.Package)
		if err != nil {
			return externalModulePackage{}, err
		}
		defer input.Close()
		archive := filepath.Join(stage, "package.zip")
		output, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return externalModulePackage{}, err
		}
		hash := sha256.New()
		size, err := io.Copy(io.MultiWriter(output, hash), io.LimitReader(input, entry.Size+1))
		closeErr := output.Close()
		if err != nil {
			return externalModulePackage{}, err
		}
		if closeErr != nil {
			return externalModulePackage{}, closeErr
		}
		if size != entry.Size || hex.EncodeToString(hash.Sum(nil)) != entry.SHA256 {
			return externalModulePackage{}, fmt.Errorf("应用内模块包校验失败")
		}
		info, err := modulehub.InspectPackage(archive)
		if err != nil {
			return externalModulePackage{}, err
		}
		if info.Manifest.ID != manifest.ID || info.Manifest.Version != manifest.Version {
			return externalModulePackage{}, fmt.Errorf("内置模块身份不匹配")
		}
		content := filepath.Join(stage, "content")
		if err = modulehub.ExtractPackage(archive, content, info); err != nil {
			return externalModulePackage{}, err
		}
		if err = verifyBundledModuleDirectory(content, entry); err != nil {
			return externalModulePackage{}, err
		}
		if err = os.Rename(content, target); err != nil {
			return externalModulePackage{}, err
		}
	} else if err != nil {
		return externalModulePackage{}, err
	}
	if err := verifyBundledModuleDirectory(target, entry); err != nil {
		return externalModulePackage{}, err
	}
	return loadExternalModulePackage(target)
}

func prepareIOSBundledModule(id string) error {
	index, err := signedModuleIndex()
	if err != nil {
		return err
	}
	for _, entry := range index.Modules {
		var m externalModuleManifest
		if err = json.Unmarshal(entry.Manifest, &m); err != nil {
			return err
		}
		if m.ID == strings.TrimSpace(id) {
			_, err = prepareBundledModule(bundledModuleSource(), entry, externalModulesRoot())
			return err
		}
	}
	return fmt.Errorf("此模块未包含在当前 iOS 应用中，请通过 App Store 或 TestFlight 更新")
}
