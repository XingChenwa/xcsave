package main

import (
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/tetratelabs/wazero"
	wazsys "github.com/tetratelabs/wazero/experimental/sys"
	wazfs "github.com/tetratelabs/wazero/experimental/sysfs"
	"github.com/tetratelabs/wazero/sys"
)

// os.Root enforces the selected directory for every path operation. Keep
// unsupported filesystem operations unavailable instead of using host paths.
type portableRootFS struct {
	wazsys.UnimplementedFS
	root     *os.Root
	readOnly bool
}

type portableOpenFS struct {
	root      *os.Root
	flags     int
	perm      fs.FileMode
	directory bool
	file      *os.File
}

type portableRootFile struct {
	wazsys.File
	opened   *portableOpenFS
	readOnly bool
}

func (f *portableRootFile) Sync() wazsys.Errno     { return wazsys.UnwrapOSError(f.opened.file.Sync()) }
func (f *portableRootFile) Datasync() wazsys.Errno { return f.Sync() }
func (f *portableRootFile) Truncate(size int64) wazsys.Errno {
	if f.readOnly {
		return wazsys.EROFS
	}
	return wazsys.UnwrapOSError(f.opened.file.Truncate(size))
}

// wazero joins paths relative to a descriptor opened on "." as "/child".
// These are paths within this mounted filesystem, never host absolute paths.
// os.Root continues to enforce the selected directory after normalization.
func portableRootPath(name string) (string, wazsys.Errno) {
	if strings.ContainsAny(name, "\\:\x00") {
		return "", wazsys.EPERM
	}
	name = path.Clean(strings.TrimPrefix(name, "/"))
	if !fs.ValidPath(name) {
		return "", wazsys.EPERM
	}
	return name, 0
}

func (f *portableOpenFS) Open(name string) (fs.File, error) {
	file, err := f.root.OpenFile(name, f.flags, f.perm)
	if err != nil {
		return nil, err
	}
	if f.directory {
		info, e := file.Stat()
		if e != nil || !info.IsDir() {
			file.Close()
			return nil, fs.ErrInvalid
		}
	}
	f.file = file
	return file, nil
}

func (f *portableRootFS) OpenFile(name string, flag wazsys.Oflag, perm fs.FileMode) (wazsys.File, wazsys.Errno) {
	name, errno := portableRootPath(name)
	if errno != 0 {
		return nil, errno
	}
	write := flag&(wazsys.O_RDWR|wazsys.O_WRONLY|wazsys.O_APPEND|wazsys.O_CREAT|wazsys.O_TRUNC) != 0
	if f.readOnly && write {
		return nil, wazsys.EROFS
	}
	flags := os.O_RDONLY
	if flag&wazsys.O_RDWR != 0 {
		flags = os.O_RDWR
	} else if flag&wazsys.O_WRONLY != 0 {
		flags = os.O_WRONLY
	}
	for _, pair := range []struct {
		w wazsys.Oflag
		o int
	}{{wazsys.O_APPEND, os.O_APPEND}, {wazsys.O_CREAT, os.O_CREATE}, {wazsys.O_EXCL, os.O_EXCL}, {wazsys.O_TRUNC, os.O_TRUNC}, {wazsys.O_SYNC, os.O_SYNC}} {
		if flag&pair.w != 0 {
			flags |= pair.o
		}
	}
	opened := &portableOpenFS{root: f.root, flags: flags, perm: perm, directory: flag&wazsys.O_DIRECTORY != 0}
	adapter := &wazfs.AdaptFS{FS: opened}
	file, errno := adapter.OpenFile(name, flag, perm)
	if errno != 0 {
		return nil, errno
	}
	return &portableRootFile{File: file, opened: opened, readOnly: f.readOnly}, 0
}
func (f *portableRootFS) Stat(name string) (sys.Stat_t, wazsys.Errno) {
	name, errno := portableRootPath(name)
	if errno != 0 {
		return sys.Stat_t{}, errno
	}
	info, err := f.root.Stat(name)
	if err != nil {
		return sys.Stat_t{}, wazsys.UnwrapOSError(err)
	}
	return sys.NewStat_t(info), 0
}
func (f *portableRootFS) Lstat(name string) (sys.Stat_t, wazsys.Errno) {
	name, errno := portableRootPath(name)
	if errno != 0 {
		return sys.Stat_t{}, errno
	}
	info, err := f.root.Lstat(name)
	if err != nil {
		return sys.Stat_t{}, wazsys.UnwrapOSError(err)
	}
	return sys.NewStat_t(info), 0
}
func (f *portableRootFS) Mkdir(name string, perm fs.FileMode) wazsys.Errno {
	if f.readOnly {
		return wazsys.EROFS
	}
	name, errno := portableRootPath(name)
	if errno != 0 {
		return errno
	}
	err := f.root.Mkdir(name, perm)
	// Windows reports a missing ancestor as ERROR_PATH_NOT_FOUND. Preserve
	// ENOENT so pathlib.mkdir(parents=True) can create that ancestor; ENOTDIR
	// would incorrectly stop a safe, relative directory creation.
	if os.IsNotExist(err) {
		return wazsys.ENOENT
	}
	return wazsys.UnwrapOSError(err)
}
func (f *portableRootFS) Rename(from, to string) wazsys.Errno {
	if f.readOnly {
		return wazsys.EROFS
	}
	from, errno := portableRootPath(from)
	if errno != 0 {
		return errno
	}
	to, errno = portableRootPath(to)
	if errno != 0 {
		return errno
	}
	return wazsys.UnwrapOSError(f.root.Rename(from, to))
}
func (f *portableRootFS) Unlink(name string) wazsys.Errno {
	if f.readOnly {
		return wazsys.EROFS
	}
	name, errno := portableRootPath(name)
	if errno != 0 {
		return errno
	}
	return wazsys.UnwrapOSError(f.root.Remove(name))
}
func (f *portableRootFS) Rmdir(name string) wazsys.Errno { return f.Unlink(name) }

func mountPortableRoot(config wazero.FSConfig, root *os.Root, path string, readOnly bool) wazero.FSConfig {
	return config.(wazfs.FSConfig).WithSysFSMount(&portableRootFS{root: root, readOnly: readOnly}, path)
}
