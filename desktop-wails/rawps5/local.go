package rawps5

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"xcsavebeta/sfo"
)

// LocalImage identifies an unbound local import. Only encrypted inputs
// have a copied file and digest. No console IDs or credentials are imported.
type LocalImage struct {
	Leaf, Local, Digest, TitleID, Title string
	Size                                int64
}

// An image may also be picked out of an xcsave files/ directory, whose
// filenames start with the download entry and file index.
var imageSourceName = regexp.MustCompile(`^(?:[0-9]+-[0-9]+-)?(sdimg_[A-Za-z0-9_.-]+)$`)
var titleDirectory = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}$`)

func imageTitleHint(n, label string) string {
	parts := strings.Split(path.Dir(n), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if id := strings.ToUpper(parts[i]); titleDirectory.MatchString(id) {
			return id
		}
	}
	if id := strings.ToUpper(label); titleDirectory.MatchString(id) {
		return id
	}
	return ""
}

// ImportLocal copies into a private staging directory. Nothing here invokes
// a network service. Folder and ZIP inputs use the same validation and layout.
func ImportLocal(source, stage string) ([]LocalImage, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return nil, err
	}
	var tree fs.FS
	var names []string
	label := filepath.Base(source)
	switch {
	case info.IsDir():
		abs, e := filepath.Abs(source)
		if e != nil {
			return nil, e
		}
		if sub, e := filepath.Rel(abs, stage); e == nil && (sub == "." || filepath.IsLocal(sub)) {
			return nil, fmt.Errorf("请选择具体的存档文件夹，不要选择整个存档库")
		}
		root, e := os.OpenRoot(source)
		if e != nil {
			return nil, e
		}
		defer root.Close()
		tree = root.FS()
	case info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(source), ".zip"):
		label = strings.TrimSuffix(label, filepath.Ext(label))
		archive, _, e := openZipMembers(source)
		if e != nil {
			return nil, e
		}
		defer archive.Close()
		tree = archive
	case info.Mode().IsRegular() && imageSourceName.MatchString(label):
		root, e := os.OpenRoot(filepath.Dir(source))
		if e != nil {
			return nil, e
		}
		defer root.Close()
		tree = root.FS()
		names = []string{label}
	default:
		return nil, fmt.Errorf("请选择 sdimg_ 镜像、ZIP 或存档文件夹")
	}
	sizes := map[string]int64{}
	slots := map[string]bool{}
	var total int64
	seen := map[string]bool{}
	check := func(n string, info fs.FileInfo) error {
		if !info.Mode().IsRegular() || !filepath.IsLocal(n) {
			return fmt.Errorf("文件类型或路径无效")
		}
		if _, _, err := splitSafeZipPath(n); err != nil {
			return err
		}
		if len(n) > 1024 || seen[strings.ToLower(n)] {
			return fmt.Errorf("存档包含重复路径或文件名过长")
		}
		seen[strings.ToLower(n)] = true
		if len(seen) > maxArchiveFiles || info.Size() < 0 || info.Size() > maxArchiveBytes-total {
			return fmt.Errorf("存档超过 4096 个文件或 1 GiB")
		}
		sizes[n] = info.Size()
		total += info.Size()
		if path.Base(n) == "param.sfo" && path.Base(path.Dir(n)) == "sce_sys" {
			slots[path.Dir(path.Dir(n))] = true
		}
		return nil
	}
	if len(names) == 0 {
		err = fs.WalkDir(tree, ".", func(n string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("存档中不能包含链接")
			}
			if d.IsDir() {
				return nil
			}
			i, e := d.Info()
			if e != nil {
				return e
			}
			if e = check(n, i); e != nil {
				return e
			}
			names = append(names, n)
			return nil
		})
	} else {
		err = check(label, info)
	}
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("没有找到存档文件")
	}
	copyOne := func(dst io.Writer, n string) error {
		f, e := tree.Open(n)
		if e != nil {
			return e
		}
		defer f.Close()
		actual, e := io.Copy(dst, io.LimitReader(f, sizes[n]+1))
		if e != nil || actual != sizes[n] {
			return fmt.Errorf("文件读取失败或已变化，请重新导入")
		}
		return nil
	}
	var images []LocalImage
	if len(slots) == 0 {
		if len(names) > maxImportImages {
			return nil, fmt.Errorf("镜像数量超限")
		}
		if err = os.MkdirAll(filepath.Join(stage, "files"), 0700); err != nil {
			return nil, err
		}
		for i, n := range names {
			match := imageSourceName.FindStringSubmatch(path.Base(n))
			if match == nil || sizes[n] <= 0 || sizes[n] > maxImageBytes {
				return nil, fmt.Errorf("未找到 sce_sys/param.sfo。已解密存档请选择完整槽位，原始镜像请选择 sdimg_ 文件或仅含镜像的目录")
			}
			leaf := match[1]
			local := fmt.Sprintf("files/%d-%s", i, leaf)
			out, e := os.OpenFile(filepath.Join(stage, local), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return nil, e
			}
			h := sha256.New()
			e = copyOne(io.MultiWriter(out, h), n)
			ce := out.Close()
			if e != nil {
				return nil, e
			}
			if ce != nil {
				return nil, ce
			}
			images = append(images, LocalImage{Leaf: leaf, TitleID: imageTitleHint(n, label), Local: local, Size: sizes[n], Digest: hex.EncodeToString(h.Sum(nil))})
		}
		return images, nil
	}
	if len(slots) > maxImportImages {
		return nil, fmt.Errorf("槽位数量超限")
	}
	var roots []string
	for dir := range slots {
		roots = append(roots, dir)
	}
	sort.Strings(roots)
	indices := map[string]int{}
	for i, dir := range roots {
		leaf := path.Base(dir)
		if dir == "." {
			leaf = label
		}
		if validateSafeSegment(leaf, "镜像目录名") != nil || !filepath.IsLocal(leaf) {
			return nil, fmt.Errorf("无效的存档目录名称")
		}
		target := path.Join(dir, "sce_sys/param.sfo")
		if sizes[target] <= 0 || sizes[target] > maxSFOFileBytes {
			return nil, fmt.Errorf("param.sfo 为空或超过大小限制")
		}
		var b strings.Builder
		if err := copyOne(&b, target); err != nil {
			return nil, err
		}
		meta, e := sfo.Parse([]byte(b.String()))
		if e != nil {
			return nil, fmt.Errorf("无法识别所选目录的 param.sfo，请选择完整的已解密存档")
		}
		indices[dir] = i
		images = append(images, LocalImage{Leaf: leaf, TitleID: meta.TitleID(), Title: meta.Title()})
	}

	_, err = createAtomicZip(filepath.Join(stage, "local", "imported.zip"), func(w *zip.Writer) error {
		for _, n := range names {
			dir := path.Dir(n)
			for dir != "." && !slots[dir] {
				dir = path.Dir(dir)
			}
			i, ok := indices[dir]
			if !ok {
				// Recreate host metadata, never trust another workspace's paths.
				if n == "workspace.json" {
					continue
				}
				return fmt.Errorf("所选目录里有不属于存档槽的文件，请选择槽位目录或只包含槽位的 ZIP")
			}
			rel := strings.TrimPrefix(n, dir+"/")
			dst, e := w.Create(fmt.Sprintf("image-%03d/%s/%s", i, images[i].Leaf, rel))
			if e != nil {
				return e
			}
			if e = copyOne(dst, n); e != nil {
				return e
			}
			images[i].Size += sizes[n]
		}
		return nil
	})
	return images, err
}
