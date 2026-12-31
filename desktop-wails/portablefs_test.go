package main

import (
	"os"
	"path/filepath"
	"testing"

	wazsys "github.com/tetratelabs/wazero/experimental/sys"
)

func TestPortableRootMkdirMissingAncestor(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	mounted := &portableRootFS{root: root}
	if errno := mounted.Mkdir("missing/child", 0700); errno != wazsys.ENOENT {
		t.Fatalf("pathlib needs ENOENT, got %v", errno)
	}
	if errno := mounted.Mkdir("missing", 0700); errno != 0 {
		t.Fatal(errno)
	}
	if errno := mounted.Mkdir("missing/child", 0700); errno != 0 {
		t.Fatal(errno)
	}
}

func TestPortableRootDirectoryEnumeration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "module.py"), []byte("# fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fs := &portableRootFS{root: root, readOnly: true}
	file, errno := fs.OpenFile(".", wazsys.O_RDONLY|wazsys.O_DIRECTORY, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	defer file.Close()
	entries, errno := file.Readdir(16)
	if errno != 0 {
		t.Fatal(errno)
	}
	if len(entries) != 1 || entries[0].Name != "module.py" {
		t.Fatal(entries)
	}
	for _, name := range []string{"module.py", "./module.py", "/module.py"} {
		if _, errno := fs.Lstat(name); errno != 0 {
			t.Fatalf("Lstat(%q): %v", name, errno)
		}
	}
	for _, name := range []string{"../module.py", "/../module.py", "C:/module.py", "..\\module.py"} {
		if _, errno := fs.Lstat(name); errno == 0 {
			t.Fatalf("Lstat accepted escaping path %q", name)
		}
	}
}

func TestPortableRootAtomicWritesAndReadOnlyMount(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fs := &portableRootFS{root: root}
	if errno := fs.Mkdir("/nested", 0700); errno != 0 {
		t.Fatal(errno)
	}
	file, errno := fs.OpenFile("/nested/new", wazsys.O_RDWR|wazsys.O_CREAT|wazsys.O_EXCL, 0600)
	if errno != 0 {
		t.Fatal(errno)
	}
	if _, errno = file.Write([]byte("saved")); errno != 0 {
		t.Fatal(errno)
	}
	if errno = file.Sync(); errno != 0 {
		t.Fatal(errno)
	}
	if errno = file.Truncate(5); errno != 0 {
		t.Fatal(errno)
	}
	file.Close()
	if errno = fs.Rename("/nested/new", "/nested/saved"); errno != 0 {
		t.Fatal(errno)
	}
	if info, errno := fs.Stat("/nested/saved"); errno != 0 || info.Size != 5 {
		t.Fatal(info, errno)
	}
	readOnly := &portableRootFS{root: root, readOnly: true}
	if _, errno = readOnly.OpenFile("nested/saved", wazsys.O_WRONLY|wazsys.O_TRUNC, 0600); errno != wazsys.EROFS {
		t.Fatal(errno)
	}
	if errno = readOnly.Unlink("/nested/saved"); errno != wazsys.EROFS {
		t.Fatal(errno)
	}
	if raw, err := root.ReadFile("nested/saved"); err != nil || string(raw) != "saved" {
		t.Fatal(string(raw), err)
	}
	if errno = fs.Unlink("/nested/saved"); errno != 0 {
		t.Fatal(errno)
	}
}
