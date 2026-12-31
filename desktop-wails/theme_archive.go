package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	themeManifestLimit = 64 << 10
	themeImageLimit    = 4 << 20
	themeImagesLimit   = 12 << 20
	themeImageCount    = 24
	themeArchiveLimit  = 14 << 20
)

var (
	errThemeArchive = errors.New("archive")
	errThemeImage   = errors.New("image")
	errThemeSize    = errors.New("size")
	errThemeStorage = errors.New("storage")
	themeID         = regexp.MustCompile("^[a-z][a-z0-9._-]{0,63}$")
	themeImageName  = regexp.MustCompile("^images/[\\pL\\pN_-][\\pL\\pN _.-]*\\.(?i:png|jpe?g|webp)$")
)

// Only the manifest and verified inline image data cross the Wails bridge.
// No archive member is extracted to a path on the host.
type themeArchive struct {
	Source string            `json:"source"`
	Assets map[string]string `json:"assets"`
}

func themeImageType(name string) string {
	if utf8.RuneCountInString(name) > 128 || !themeImageName.MatchString(name) {
		return ""
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	}
	return ""
}

func checkThemeSource(source string) error {
	if len(source) > themeManifestLimit {
		return errThemeSize
	}
	// Theme-specific fields are validated by the frontend's theme engine.
	if !utf8.ValidString(source) || !json.Valid([]byte(source)) {
		return errThemeArchive
	}
	return nil
}

func readThemeMember(f *zip.File, limit int) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, errThemeSize
	}
	r, err := f.Open()
	if err != nil {
		return nil, errThemeArchive
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if len(data) > limit {
		return nil, errThemeSize
	}
	if err != nil || uint64(len(data)) != f.UncompressedSize64 {
		return nil, errThemeArchive
	}
	return data, nil
}

// Accept either theme.json at the root or one enclosing directory, as created
// when compressing a theme folder in Finder or Windows Explorer.
func themeArchiveFiles(z *zip.Reader) (*zip.File, []*zip.File, error) {
	if len(z.File) > 128 { // Includes optional directory records and Finder metadata.
		return nil, nil, errThemeSize
	}
	var manifest *zip.File
	var images []*zip.File
	seen := make(map[string]bool)
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") ||
			seen[key] || f.Flags&1 != 0 || f.Mode().Type()&^fs.ModeDir != 0 {
			return nil, nil, errThemeArchive
		}
		seen[key] = true
		if f.Mode().IsDir() || strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		if path.Base(name) == "theme.json" {
			if manifest != nil || strings.Count(name, "/") > 1 {
				return nil, nil, errThemeArchive
			}
			manifest = f
			continue
		}
		images = append(images, f)
	}
	if manifest == nil {
		return nil, nil, errThemeArchive
	}
	if len(images) > themeImageCount {
		return nil, nil, errThemeSize
	}
	return manifest, images, nil
}

func (d *Desktop) ReadThemeArchive(encoded string) (string, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(themeArchiveLimit) {
		return "", errThemeSize
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return "", errThemeArchive
	}
	if len(data) > themeArchiveLimit {
		return "", errThemeSize
	}
	return decodeThemePackage(data)
}

func decodeThemePackage(data []byte) (string, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errThemeArchive
	}
	manifest, images, err := themeArchiveFiles(z)
	if err != nil {
		return "", err
	}
	source, err := readThemeMember(manifest, themeManifestLimit)
	if err != nil {
		return "", err
	}
	result := themeArchive{Source: strings.TrimPrefix(string(source), "\uFEFF"), Assets: make(map[string]string)}
	if err := checkThemeSource(result.Source); err != nil {
		return "", err
	}
	prefix := strings.TrimSuffix(manifest.Name, "theme.json")
	remaining := themeImagesLimit
	for _, f := range images {
		name, ok := strings.CutPrefix(f.Name, prefix)
		if !ok {
			return "", errThemeArchive
		}
		mime := themeImageType(name)
		if mime == "" {
			return "", errThemeImage
		}
		image, err := readThemeMember(f, min(themeImageLimit, remaining))
		if err != nil {
			return "", err
		}
		if http.DetectContentType(image) != mime {
			return "", errThemeImage
		}
		remaining -= len(image)
		result.Assets[name] = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(image)
	}
	out, err := json.Marshal(result)
	if err != nil {
		return "", errThemeArchive
	}
	return string(out), nil
}

func encodeThemeArchive(source string, assets map[string]string) ([]byte, error) {
	if err := checkThemeSource(source); err != nil {
		return nil, err
	}
	if len(assets) > themeImageCount {
		return nil, errThemeSize
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	now := time.Now().UTC()
	add := func(name string, data []byte) error {
		// Images are already compressed. Store them without recompression.
		header := &zip.FileHeader{Name: name, Method: zip.Store, Modified: now}
		header.SetMode(0644)
		w, err := z.CreateHeader(header)
		if err != nil {
			return errThemeArchive
		}
		if _, err := w.Write(data); err != nil {
			return errThemeArchive
		}
		return nil
	}
	if err := add("theme.json", []byte(source)); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	remaining := themeImagesLimit
	for _, name := range slices.Sorted(maps.Keys(assets)) {
		mime := themeImageType(name)
		payload, ok := strings.CutPrefix(assets[name], "data:"+mime+";base64,")
		key := strings.ToLower(name)
		if !ok || mime == "" || seen[key] {
			return nil, errThemeImage
		}
		seen[key] = true
		limit := min(themeImageLimit, remaining)
		if len(payload) > base64.StdEncoding.EncodedLen(limit) {
			return nil, errThemeSize
		}
		image, err := base64.StdEncoding.Strict().DecodeString(payload)
		if err != nil || http.DetectContentType(image) != mime {
			return nil, errThemeImage
		}
		if len(image) > limit {
			return nil, errThemeSize
		}
		remaining -= len(image)
		if err := add(name, image); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, errThemeArchive
	}
	if buf.Len() > themeArchiveLimit {
		return nil, errThemeSize
	}
	return buf.Bytes(), nil
}

func (d *Desktop) ExportThemeArchive(id string, source string, assets map[string]string) (bool, error) {
	if !themeID.MatchString(id) {
		return false, errThemeArchive
	}
	data, err := encodeThemeArchive(source, assets)
	if err != nil {
		return false, err
	}
	app := application.Get()
	if app == nil {
		return false, errThemeStorage
	}
	name := id + ".xcsave-theme.zip"
	if !filepath.IsLocal(name) {
		name = "theme-" + name
	}
	target, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title: "导出主题 / Export theme", Filename: name, CanCreateDirectories: true,
		Filters: []application.FileFilter{{DisplayName: "xcsave theme (*.zip)", Pattern: "*.zip"}},
	}).PromptForSingleSelection()
	if err != nil {
		return false, errThemeStorage
	}
	return saveThemeArchive(target, data)
}

func saveThemeArchive(target string, data []byte) (bool, error) {
	if target == "" {
		return false, nil
	}
	if !strings.EqualFold(filepath.Ext(target), ".zip") {
		target += ".zip"
	}
	if err := writeExclusive(target, data); err != nil {
		return false, errThemeStorage
	}
	return true, nil
}
