package main

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

func insideDirectory(root, target string) bool {
	root, err := filepath.Abs(root)
	if err != nil {
		return true
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return true
	}
	relative, err := filepath.Rel(root, target)
	return err == nil && (relative == "." || filepath.IsLocal(relative))
}

// archiveDirectory copies only regular local files. ZIP entries use paths
// relative to the selected source, never paths from its metadata.
func archiveDirectory(source, target string) (saved string, err error) {
	root, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("源目录路径不是文件夹")
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return "", err
	}
	target = filepath.Join(parent, filepath.Base(absolute))
	if insideDirectory(root, target) {
		return "", fmt.Errorf("导出位置不能位于当前源目录内")
	}
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return "", fmt.Errorf("目标文件已存在，请另选名称")
	}
	if err != nil {
		return "", err
	}
	defer func() {
		_ = output.Close()
		if err != nil {
			_ = os.Remove(target)
		}
	}()
	writer := zip.NewWriter(output)
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(relative) {
			return fmt.Errorf("源目录文件路径无效")
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return fmt.Errorf("源目录包含不支持的链接或特殊文件：%s", relative)
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		if info.IsDir() {
			header.Name += "/"
			_, err = writer.CreateHeader(header)
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		defer input.Close()
		before, err := input.Stat()
		if err != nil {
			return err
		}
		if !os.SameFile(info, before) || !before.Mode().IsRegular() {
			return fmt.Errorf("源目录文件已变化，请保存后重试")
		}
		header.Method = zip.Deflate
		destination, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		count, err := io.Copy(destination, input)
		if err != nil {
			return err
		}
		after, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(before, after) || count != before.Size() || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
			return fmt.Errorf("源目录文件已变化，请保存后重试")
		}
		return nil
	})
	closeErr := writer.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err = output.Sync(); err != nil {
		return "", err
	}
	if err = output.Close(); err != nil {
		return "", err
	}
	return target, nil
}
