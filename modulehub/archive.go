package modulehub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const MaxPackageBytes int64 = 512 << 20
const MaxExtractBytes uint64 = 2 << 30
const MaxFiles = 20000

type Package struct {
	Manifest Manifest
	Prefix   string
	SHA256   string
	Size     int64
}

func SafeMember(name string) (string, error) {
	if strings.ContainsAny(name, "\\:\x00*?<>|\"") || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("非法 ZIP 路径 %q", name)
	}
	clean := strings.TrimSuffix(name, "/")
	if clean == "" || path.Clean(clean) != clean {
		return "", fmt.Errorf("非法 ZIP 路径 %q", name)
	}
	for _, part := range strings.Split(clean, "/") {
		for _, char := range part {
			if char < 32 {
				return "", fmt.Errorf("路径包含控制字符")
			}
		}
		if part == "." || part == ".." || strings.TrimRight(part, ". ") != part {
			return "", fmt.Errorf("非法路径分段 %q", part)
		}
		stem := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" || (len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '1' && stem[3] <= '9') {
			return "", fmt.Errorf("保留文件名 %q", part)
		}
	}
	return clean, nil
}
func Within(root, target string) error {
	r, e := filepath.Abs(root)
	if e != nil {
		return e
	}
	t, e := filepath.Abs(target)
	if e != nil {
		return e
	}
	rel, e := filepath.Rel(r, t)
	if e != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("目标不在指定目录内")
	}
	return nil
}
func HashFile(filename string) (string, int64, error) {
	f, e := os.Open(filename)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, e
}

func InspectPackage(filename string) (Package, error) {
	var info Package
	hash, size, err := HashFile(filename)
	if err != nil {
		return info, err
	}
	if size > MaxPackageBytes {
		return info, fmt.Errorf("安装包超过大小限制")
	}
	z, err := zip.OpenReader(filename)
	if err != nil {
		return info, fmt.Errorf("安装包不是有效 ZIP：%w", err)
	}
	defer z.Close()
	if len(z.File) > MaxFiles {
		return info, fmt.Errorf("安装包文件过多")
	}
	seen := map[string]bool{}
	var total uint64
	var manifest *zip.File
	var nested []*zip.File
	for _, f := range z.File {
		name, e := SafeMember(f.Name)
		if e != nil {
			return info, e
		}
		key := strings.ToLower(name)
		if seen[key] {
			return info, fmt.Errorf("重复文件路径 %q", name)
		}
		seen[key] = true
		if f.Mode()&os.ModeSymlink != 0 || (!f.FileInfo().IsDir() && !f.Mode().IsRegular()) {
			return info, fmt.Errorf("不允许符号链接或特殊文件")
		}
		if f.UncompressedSize64 > uint64(MaxPackageBytes) || total > MaxExtractBytes-f.UncompressedSize64 {
			return info, fmt.Errorf("解压后文件超过大小限制")
		}
		total += f.UncompressedSize64
		if f.Name == "module.json" {
			manifest = f
		}
		if strings.HasSuffix(f.Name, "/module.json") && strings.Count(f.Name, "/") == 1 {
			nested = append(nested, f)
		}
	}
	if manifest == nil {
		if len(nested) != 1 {
			return info, fmt.Errorf("ZIP 根目录或单个顶层文件夹内必须有 module.json")
		}
		manifest = nested[0]
		info.Prefix = strings.TrimSuffix(manifest.Name, "module.json")
	}
	if manifest.UncompressedSize64 > 1<<20 {
		return info, fmt.Errorf("module.json 过大")
	}
	r, err := manifest.Open()
	if err != nil {
		return info, err
	}
	data, err := io.ReadAll(io.LimitReader(r, (1<<20)+1))
	_ = r.Close()
	if err != nil {
		return info, err
	}
	if err = json.Unmarshal(data, &info.Manifest); err != nil {
		return info, fmt.Errorf("module.json 无效：%w", err)
	}
	if err = ValidateManifest(info.Manifest); err != nil {
		return info, err
	}
	for _, f := range z.File {
		if !f.FileInfo().IsDir() && !strings.HasPrefix(f.Name, info.Prefix) {
			return info, fmt.Errorf("安装包包含模块目录外的文件")
		}
	}
	for _, asset := range []string{info.Manifest.Assets.Cover, info.Manifest.Assets.Icon, info.Manifest.Assets.Hero} {
		if asset != "" {
			if _, e := SafeMember(asset); e != nil {
				return info, e
			}
			if !seen[strings.ToLower(info.Prefix+asset)] {
				return info, fmt.Errorf("资产不存在：%s", asset)
			}
		}
	}
	if command := info.Manifest.Entry.Command; info.Manifest.Entry.Type == "wasm" || strings.ContainsAny(command, "/\\") || strings.HasPrefix(command, ".") {
		if _, e := SafeMember(command); e != nil {
			return info, e
		}
		if !seen[strings.ToLower(info.Prefix+command)] {
			return info, fmt.Errorf("入口程序不存在：%s", command)
		}
	}
	if root := info.Manifest.Entry.WebRoot; root != "" {
		if !seen[strings.ToLower(info.Prefix+root+"/index.html")] {
			return info, fmt.Errorf("网页入口缺少 webRoot/index.html")
		}
		if assets := info.Manifest.Entry.WebAssets; assets != "" && !seen[strings.ToLower(info.Prefix+assets)] {
			return info, fmt.Errorf("网页入口缺少 webAssets 目录文件")
		}
	}
	info.SHA256, info.Size = hash, size
	if info.Manifest.Entry.Type == "wasm" {
		found := false
		for _, f := range z.File {
			if f.Name != info.Prefix+info.Manifest.Entry.Command {
				continue
			}
			if f.UncompressedSize64 < 8 || f.UncompressedSize64 > 32<<20 {
				return info, fmt.Errorf("WASI 程序必须在 32 MiB 以内")
			}
			r, e := f.Open()
			if e != nil {
				return info, e
			}
			var header [8]byte
			_, e = io.ReadFull(r, header[:])
			_ = r.Close()
			if e != nil || !bytes.Equal(header[:], []byte{0, 97, 115, 109, 1, 0, 0, 0}) {
				return info, fmt.Errorf("WASI 程序文件头无效")
			}
			found = true
		}
		if !found {
			return info, fmt.Errorf("缺少 WASI 程序")
		}
	}
	return info, nil
}

func ExtractPackage(filename, destination string, info Package) error {
	z, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer z.Close()
	if err = os.MkdirAll(destination, 0700); err != nil {
		return err
	}
	for _, f := range z.File {
		if !strings.HasPrefix(f.Name, info.Prefix) {
			return fmt.Errorf("文件越出模块目录")
		}
		rel := strings.TrimPrefix(f.Name, info.Prefix)
		if rel == "" {
			continue
		}
		clean, e := SafeMember(rel)
		if e != nil {
			return e
		}
		target := filepath.Join(destination, filepath.FromSlash(clean))
		if e = Within(destination, target); e != nil {
			return e
		}
		if f.FileInfo().IsDir() {
			if e = os.MkdirAll(target, 0700); e != nil {
				return e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		r, e := f.Open()
		if e != nil {
			return e
		}
		mode := os.FileMode(0600)
		if f.Mode()&0111 != 0 {
			mode = 0700
		}
		out, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if e != nil {
			_ = r.Close()
			return e
		}
		copied, copyErr := io.Copy(out, io.LimitReader(r, int64(f.UncompressedSize64)+1))
		closeErr := out.Close()
		_ = r.Close()
		if copyErr != nil {
			return copyErr
		}
		if copied != int64(f.UncompressedSize64) {
			return fmt.Errorf("解压文件大小与 ZIP 清单不一致")
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
func PackageAsset(filename string, info Package, asset string) ([]byte, error) {
	if asset == "" {
		return nil, nil
	}
	if _, e := SafeMember(asset); e != nil {
		return nil, e
	}
	z, e := zip.OpenReader(filename)
	if e != nil {
		return nil, e
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name == info.Prefix+asset {
			if f.UncompressedSize64 > 2<<20 {
				return nil, fmt.Errorf("图片超过 2MB")
			}
			r, e := f.Open()
			if e != nil {
				return nil, e
			}
			defer r.Close()
			return io.ReadAll(io.LimitReader(r, (2<<20)+1))
		}
	}
	return nil, fmt.Errorf("图片不存在")
}
