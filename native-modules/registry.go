// Package nativemodules contains the editors compiled into mobile clients.
package nativemodules

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"xcsave/native-modules/gta6"
	"xcsave/native-modules/nioh3"
)

// These are data resources accompanying the compiled Go implementations.
// No executable file or downloadable package is read by this registry.
//
//go:embed manifests/*.json assets
var resources embed.FS

var moduleIDs = []string{"gta6-standard-editor", "nioh3-save-editor"}

type Config struct {
	WorkspaceID, WorkspaceDir, DataDir, Configuration, Token, AssetsDir string
}

func Manifests() [][]byte {
	out := make([][]byte, 0, len(moduleIDs))
	for _, id := range moduleIDs {
		raw, err := resources.ReadFile("manifests/" + id + ".json")
		if err != nil {
			panic(err)
		}
		out = append(out, raw)
	}
	return out
}

func supported(id string) bool {
	for _, known := range moduleIDs {
		if id == known {
			return true
		}
	}
	return false
}

// PrepareAssets materialises only the selected editor's immutable data.
// Existing data is compared with the signed application resources, and links
// or unexpected files are rejected before the editor receives a path.
func PrepareAssets(id, directory string) (string, error) {
	if !supported(id) {
		return "", fmt.Errorf("原生模块未编入当前应用")
	}
	raw, _ := resources.ReadFile("manifests/" + id + ".json")
	var identity struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &identity); err != nil {
		return "", err
	}
	root := filepath.Join(directory, id, identity.Version)
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	for check := root; ; check = filepath.Dir(check) {
		st, err := os.Lstat(check)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("原生模块资源目录不可用")
		}
		if check == filepath.Dir(check) {
			break
		}
	}
	source, _ := fs.Sub(resources, "assets/"+id)
	expected := map[string]bool{}
	err := fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		if st, e := os.Lstat(target); e == nil && (st.Mode()&os.ModeSymlink != 0 || st.IsDir() != entry.IsDir()) {
			return fmt.Errorf("原生模块资源路径被替换")
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		expected[name] = true
		want, e := fs.ReadFile(source, name)
		if e != nil {
			return e
		}
		if current, e := os.ReadFile(target); e == nil {
			if !bytes.Equal(current, want) {
				return fmt.Errorf("原生模块资源被修改，请重新安装客户端")
			}
			return nil
		} else if !os.IsNotExist(e) {
			return e
		}
		return os.WriteFile(target, want, 0600)
	})
	if err != nil {
		return "", err
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("原生模块资源不能包含链接")
		}
		if entry.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if !expected[filepath.ToSlash(rel)] {
			return fmt.Errorf("原生模块资源包含额外文件")
		}
		return nil
	})
	return root, err
}

func NewHandler(id string, config Config) (http.Handler, error) {
	if strings.TrimSpace(config.Token) == "" {
		return nil, fmt.Errorf("缺少原生模块会话")
	}
	switch id {
	case "gta6-standard-editor":
		return gta6.NewHandler(config.AssetsDir, config.WorkspaceDir, config.WorkspaceID, config.Token), nil
	case "nioh3-save-editor":
		return nioh3.NewHandler(config.WorkspaceID, config.WorkspaceDir, config.DataDir, config.Configuration, config.Token), nil
	default:
		return nil, fmt.Errorf("原生模块未编入当前应用")
	}
}
