package main

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// BackupExistingWorkspace saves an ordinary ZIP snapshot of an existing local
// workspace. It never prepares, converts or transfers a save.
func (d *Desktop) BackupExistingWorkspace(path string) (string, error) {
	manifest, err := d.PS5ExistingRawWorkspace(path)
	if err != nil {
		return "", err
	}
	folders, err := workspaceBackupFolders(manifest)
	if err != nil {
		return "", err
	}
	directory := filepath.Join(append([]string{accountDataDir(), "workspace-backups"}, folders...)...)
	if insideWorkspace(manifest.WorkspaceDir, directory) {
		return "", fmt.Errorf("备份目录不能位于当前工作区内")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(directory, "workspace-"+time.Now().UTC().Format("20060102-150405.000000000")+".zip")
	return archiveLocalWorkspace(manifest.WorkspaceDir, target)
}

// ExportExistingWorkspace prompts for an ordinary local ZIP. Cancelling returns
// an empty path. Existing targets are never overwritten.
func (d *Desktop) ExportExistingWorkspace(path string) (string, error) {
	manifest, err := d.PS5ExistingRawWorkspace(path)
	if err != nil {
		return "", err
	}
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("文件保存窗口暂不可用")
	}
	folders, err := workspaceBackupFolders(manifest)
	if err != nil {
		return "", err
	}
	target, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:                "导出工作区 ZIP / Export workspace ZIP",
		Filename:             "xcsave-" + folders[2] + "-" + folders[3] + "-" + time.Now().Format("20060102-150405") + ".zip",
		CanCreateDirectories: true,
		Filters:              []application.FileFilter{{DisplayName: "ZIP (*.zip)", Pattern: "*.zip"}},
	}).PromptForSingleSelection()
	if err != nil || target == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(target), ".zip") {
		target += ".zip"
	}
	return archiveLocalWorkspace(manifest.WorkspaceDir, target)
}

func insideWorkspace(root, target string) bool {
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

// archiveLocalWorkspace copies only regular local files. ZIP entries use paths
// relative to the selected workspace, never paths from its metadata.
func archiveLocalWorkspace(workspace, target string) (saved string, err error) {
	root, err := filepath.EvalSymlinks(workspace)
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
		return "", fmt.Errorf("工作区路径不是文件夹")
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
	if insideWorkspace(root, target) {
		return "", fmt.Errorf("导出位置不能位于当前工作区内")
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
			return fmt.Errorf("工作区文件路径无效")
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return fmt.Errorf("工作区包含不支持的链接或特殊文件：%s", relative)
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
			return fmt.Errorf("工作区文件已变化，请保存后重试")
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
			return fmt.Errorf("工作区文件已变化，请保存后重试")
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
