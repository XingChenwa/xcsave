package enginebridge

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxFile int64 = 512 << 20
const maxTotal int64 = 2 << 30
const maxFiles = 20000

func contained(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func prepareWorkspace(input, destination string) (string, error) {
	info, err := os.Lstat(input)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("所选存档不存在或路径发生重定向")
	}
	if info.IsDir() {
		if contained(input, destination) {
			return "", errors.New("工作区不能包含模块自身资料目录")
		}
		var total int64
		count := 0
		err = filepath.WalkDir(input, func(file string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, e := filepath.Rel(input, file)
			if e != nil || !contained(input, file) || entry.Type()&os.ModeSymlink != 0 {
				return errors.New("工作区包含不受支持的重定向")
			}
			out := filepath.Join(destination, rel)
			if entry.IsDir() {
				return os.MkdirAll(out, 0700)
			}
			count++
			st, e := entry.Info()
			if e != nil || !st.Mode().IsRegular() || count > maxFiles || st.Size() > maxFile || st.Size() > maxTotal-total {
				return errors.New("工作区文件数量或大小超过限制")
			}
			total += st.Size()
			return copyFile(file, out, st.Size())
		})
	} else if info.Mode().IsRegular() && info.Size() <= maxFile {
		// Native document stores deliberately use opaque, extensionless payload
		// names. Identify an archive by its bytes, never its display filename.
		file, openErr := os.Open(input)
		if openErr != nil {
			return "", errors.New("无法读取所选工作区")
		}
		var magic [4]byte
		_, readErr := io.ReadFull(file, magic[:])
		file.Close()
		if readErr != nil || string(magic[:2]) != "PK" {
			return "", errors.New("本机编辑器需要完整工作区 ZIP；单独游戏文件缺少同槽元数据，请先在原备份中准备工作副本")
		}
		err = unpack(input, destination)
	} else {
		return "", errors.New("本机编辑器需要完整工作区 ZIP；单独游戏文件缺少同槽元数据，请先在原备份中准备工作副本")
	}
	if err != nil {
		return "", errors.New("无法准备工作副本：" + err.Error())
	}
	if st, e := os.Stat(filepath.Join(destination, "workspace.json")); e == nil && st.Mode().IsRegular() {
		return destination, nil
	}
	entries, e := os.ReadDir(destination)
	if e == nil && len(entries) == 1 && entries[0].IsDir() {
		child := filepath.Join(destination, entries[0].Name())
		if st, e := os.Stat(filepath.Join(child, "workspace.json")); e == nil && st.Mode().IsRegular() {
			return child, nil
		}
	}
	return "", errors.New("ZIP 中未找到完整工作区清单；需要 workspace.json 与 image-* 存档目录")
}

func copyFile(source, destination string, size int64) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if err = os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	written, err := io.Copy(out, io.LimitReader(in, size+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if written != size {
		return errors.New("源文件在导入期间发生变化")
	}
	return nil
}

func unpack(source, destination string) error {
	archive, err := zip.OpenReader(source)
	if err != nil {
		return errors.New("无法读取 ZIP")
	}
	defer archive.Close()
	if len(archive.File) > maxFiles {
		return errors.New("ZIP 文件数量超过限制")
	}
	var total uint64
	seen := map[string]bool{}
	for _, entry := range archive.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if name == "" {
			continue
		}
		if !utf8.ValidString(name) || strings.ContainsAny(name, "\\:\x00") || path.Clean(name) != name || !filepath.IsLocal(filepath.FromSlash(name)) || entry.Mode()&os.ModeSymlink != 0 {
			return errors.New("ZIP 包含无效路径或符号链接")
		}
		key := strings.ToLower(name)
		if seen[key] {
			return errors.New("ZIP 包含重复文件名")
		}
		seen[key] = true
		out := filepath.Join(destination, filepath.FromSlash(name))
		if !contained(destination, out) {
			return errors.New("ZIP 路径超出工作副本")
		}
		if entry.FileInfo().IsDir() {
			if err = os.MkdirAll(out, 0700); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(maxFile) || entry.UncompressedSize64 > uint64(maxTotal)-total {
			return errors.New("ZIP 文件类型或大小超过限制")
		}
		total += entry.UncompressedSize64
		if err = os.MkdirAll(filepath.Dir(out), 0700); err != nil {
			return err
		}
		in, e := entry.Open()
		if e != nil {
			return e
		}
		file, e := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			in.Close()
			return e
		}
		n, e := io.Copy(file, io.LimitReader(in, int64(entry.UncompressedSize64)+1))
		ce := file.Close()
		in.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if n != int64(entry.UncompressedSize64) {
			return errors.New("ZIP 文件长度不一致")
		}
	}
	return nil
}

func (s *session) export() (string, error) {
	root := filepath.Join(s.dataDir, "exports")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", errors.New("无法创建导出目录")
	}
	id, err := identity()
	if err != nil {
		return "", err
	}
	file := filepath.Join(root, s.moduleID+"-"+id[:12]+".zip")
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", errors.New("无法准备导出文件")
	}
	archive := zip.NewWriter(out)
	var total int64
	count := 0
	err = filepath.WalkDir(s.workspace, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("工作副本发生重定向")
		}
		if entry.IsDir() {
			return nil
		}
		count++
		info, e := entry.Info()
		if e != nil || !info.Mode().IsRegular() || count > maxFiles || info.Size() > maxFile || info.Size() > maxTotal-total {
			return errors.New("导出文件数量或大小超过限制")
		}
		total += info.Size()
		rel, e := filepath.Rel(s.workspace, file)
		if e != nil || !contained(s.workspace, file) {
			return errors.New("导出路径无效")
		}
		header, e := zip.FileInfoHeader(info)
		if e != nil {
			return e
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		writer, e := archive.CreateHeader(header)
		if e != nil {
			return e
		}
		reader, e := os.Open(file)
		if e != nil {
			return e
		}
		n, e := io.Copy(writer, io.LimitReader(reader, info.Size()+1))
		reader.Close()
		if e != nil {
			return e
		}
		if n != info.Size() {
			return errors.New("文件在导出期间发生变化")
		}
		return nil
	})
	closeZip := archive.Close()
	closeFile := out.Close()
	if err != nil || closeZip != nil || closeFile != nil {
		return "", errors.New("工作副本导出失败，请检查可用空间")
	}
	return file, nil
}
