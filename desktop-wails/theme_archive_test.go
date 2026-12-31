package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const themeTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="

type themeTestEntry struct {
	name, value string
}

func TestThemeArchiveSenrenBanka(t *testing.T) {
	root := filepath.Join("..", "examples", "themes", "senren-banka")
	read := func(parts ...string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	src := read("..", "examples", "themes", "senren-banka.xcsave-theme.zip")
	var host Desktop
	result, err := host.ReadThemeArchive(base64.StdEncoding.EncodeToString(src))
	if err != nil {
		t.Fatal(err)
	}
	var pkg themeArchive
	if err := json.Unmarshal([]byte(result), &pkg); err != nil {
		t.Fatal(err)
	}
	if pkg.Source != string(read(root, "theme.json")) {
		t.Fatal("packaged theme.json differs from the bundled theme")
	}
	images, err := os.ReadDir(filepath.Join(root, "images"))
	if err != nil {
		t.Fatal(err)
	}
	if len(images) == 0 || len(pkg.Assets) != len(images) {
		t.Fatalf("image count mismatch: package %d, bundled theme %d", len(pkg.Assets), len(images))
	}
	for _, image := range images {
		name := "images/" + image.Name()
		data := read(root, name)
		want := "data:" + http.DetectContentType(data) + ";base64," + base64.StdEncoding.EncodeToString(data)
		if pkg.Assets[name] != want {
			t.Errorf("packaged image %q differs from the bundled theme", name)
		}
	}
	out, err := encodeThemeArchive(pkg.Source, pkg.Assets)
	if err != nil {
		t.Fatal(err)
	}
	got, err := host.ReadThemeArchive(base64.StdEncoding.EncodeToString(out))
	if err != nil || got != result {
		t.Fatal("theme changed during re-export", err)
	}
}

func themeTestZIP(t *testing.T, entries ...themeTestEntry) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.value == "symlink" {
			h.SetMode(os.ModeSymlink | 0777)
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(e.value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestThemeArchiveRoundTrip(t *testing.T) {
	source := "{\n  \"id\": \"pine\", \"name\": \"松林\"\n}\n"
	assets := map[string]string{
		"images/山谷 1.png":  "data:image/png;base64," + themeTestPNG,
		"images/Été.JPEG":  "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("\xff\xd8\xff\xdb")),
		"images/mask.webp": "data:image/webp;base64," + base64.StdEncoding.EncodeToString([]byte("RIFF\x00\x00\x00\x00WEBPVP8L")),
	}
	data, err := encodeThemeArchive(source, assets)
	if err != nil {
		t.Fatal(err)
	}
	png, _ := base64.StdEncoding.DecodeString(themeTestPNG)
	manifestOnly := themeTestZIP(t, themeTestEntry{"theme.json", source})
	finder := themeTestZIP(t,
		themeTestEntry{"松林/", ""}, themeTestEntry{"松林/.DS_Store", "ignored"},
		themeTestEntry{"__MACOSX/松林/images/._山谷 1.png", "ignored"},
		themeTestEntry{"松林/images/", ""}, themeTestEntry{"松林/images/山谷 1.png", string(png)},
		themeTestEntry{"松林/theme.json", "\uFEFF" + source},
	)
	for encoded, want := range map[string]map[string]string{
		base64.StdEncoding.EncodeToString(data): assets,
		manifestOnly:                            {},
		finder:                                  {"images/山谷 1.png": assets["images/山谷 1.png"]},
	} {
		raw, err := new(Desktop).ReadThemeArchive(encoded)
		if err != nil {
			t.Fatal(err)
		}
		var got themeArchive
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		if got.Source != source || got.Assets == nil || !maps.Equal(got.Assets, want) {
			t.Fatalf("theme changed during import: %+v", got)
		}
	}
}

func TestThemeArchiveRejectsInvalidMembers(t *testing.T) {
	manifest := themeTestEntry{"theme.json", "{}"}
	raw, _ := base64.StdEncoding.DecodeString(themeTestPNG)
	png := themeTestEntry{"images/a.png", string(raw)}
	for _, test := range []struct {
		name    string
		members []themeTestEntry
		want    error
	}{
		{"missing", []themeTestEntry{png}, errThemeArchive},
		{"bad json", []themeTestEntry{{"theme.json", "{"}}, errThemeArchive},
		{"bad utf8", []themeTestEntry{{"theme.json", "\"\xff\""}}, errThemeArchive},
		{"two manifests", []themeTestEntry{manifest, {"theme/theme.json", "{}"}}, errThemeArchive},
		{"deep wrapper", []themeTestEntry{{"outer/inner/theme.json", "{}"}}, errThemeArchive},
		{"mixed wrapper", []themeTestEntry{{"outer/theme.json", "{}"}, png}, errThemeArchive},
		{"parent", []themeTestEntry{manifest, {"images/../a.png", png.value}}, errThemeArchive},
		{"absolute", []themeTestEntry{manifest, {"/images/a.png", png.value}}, errThemeArchive},
		{"backslash", []themeTestEntry{manifest, {"images\\a.png", png.value}}, errThemeArchive},
		{"duplicate", []themeTestEntry{manifest, png, png}, errThemeArchive},
		{"case collision", []themeTestEntry{manifest, png, {"images/A.PNG", png.value}}, errThemeArchive},
		{"link", []themeTestEntry{manifest, {"images/icon.png", "symlink"}}, errThemeArchive},
		{"link in metadata", []themeTestEntry{manifest, {"__MACOSX/.DS_Store", "symlink"}}, errThemeArchive},
		{"nested images", []themeTestEntry{manifest, {"images/dark/a.png", png.value}}, errThemeImage},
		{"wrong mime", []themeTestEntry{manifest, {"images/a.jpg", png.value}}, errThemeImage},
		{"script", []themeTestEntry{manifest, {"images/a.png", "<svg/>"}}, errThemeImage},
		{"long name", []themeTestEntry{manifest, {"images/" + strings.Repeat("山", 118) + ".png", png.value}}, errThemeImage},
		{"large manifest", []themeTestEntry{{"theme.json", strings.Repeat(" ", themeManifestLimit) + "{}"}}, errThemeSize},
		{"large image", []themeTestEntry{manifest, {"images/x.png", strings.Repeat("0", themeImageLimit+1)}}, errThemeSize},
	} {
		t.Run(test.name, func(t *testing.T) {
			out, err := new(Desktop).ReadThemeArchive(themeTestZIP(t, test.members...))
			if err != test.want || out != "" {
				t.Fatalf("want %v, got %v", test.want, err)
			}
		})
	}
}

func TestThemeArchiveLimits(t *testing.T) {
	full := "\x89PNG\r\n\x1a\n" + strings.Repeat("0", themeImageLimit-8)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(full))
	members := []themeTestEntry{{"theme.json", "{}"}}
	assets := make(map[string]string)
	for i := range themeImagesLimit/themeImageLimit + 1 {
		item := themeTestEntry{fmt.Sprintf("images/%d.png", i), full}
		members = append(members, item)
		assets[item.name] = uri
	}
	check := func() {
		t.Helper()
		if _, err := new(Desktop).ReadThemeArchive(themeTestZIP(t, members...)); err != errThemeSize {
			t.Fatalf("invalid archive size accepted on import: %v", err)
		}
		if _, err := encodeThemeArchive("{}", assets); err != errThemeSize {
			t.Fatalf("invalid archive size accepted on export: %v", err)
		}
	}
	check()
	members = members[:1]
	clear(assets)
	small, _ := base64.StdEncoding.DecodeString(themeTestPNG)
	for len(assets) <= themeImageCount {
		name := fmt.Sprintf("images/%d.png", len(assets))
		members = append(members, themeTestEntry{name, string(small)})
		assets[name] = "data:image/png;base64," + themeTestPNG
	}
	check()
	if _, err := new(Desktop).ReadThemeArchive(strings.Repeat("0", base64.StdEncoding.EncodedLen(themeArchiveLimit)+1)); err != errThemeSize {
		t.Fatalf("oversized ZIP accepted: %v", err)
	}
}

func TestThemeArchiveCorruption(t *testing.T) {
	data, err := encodeThemeArchive("{}", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Alter the stored manifest but leave it valid JSON. The ZIP CRC must fail.
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) != 1 {
		t.Fatal("manifest missing")
	}
	i, err := z.File[0].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	copy(data[i:], "[]")
	for _, encoded := range []string{"!!!", "QUJD", base64.StdEncoding.EncodeToString(data)} {
		if out, err := new(Desktop).ReadThemeArchive(encoded); err != errThemeArchive || out != "" {
			t.Errorf("invalid ZIP accepted: %v", err)
		}
	}
}

func TestThemeArchiveExport(t *testing.T) {
	if _, err := new(Desktop).ExportThemeArchive("../path", "{}", nil); err != errThemeArchive {
		t.Fatalf("invalid ID: %v", err)
	}
	png := "data:image/png;base64," + themeTestPNG
	for _, assets := range []map[string]string{
		{"images/a.png": "https://example.com/a.png"},
		{"images/a.png": "data:image/png;base64,!!"},
		{"images/a.png": png, "images/A.png": png},
		{"images/a.jpg": png},
		{"images/.hidden.png": png},
		{"images/../a.png": png},
	} {
		if _, err := encodeThemeArchive("{}", assets); err != errThemeImage {
			t.Fatalf("unexpected asset validation: %v", err)
		}
	}
	if saved, err := saveThemeArchive("", nil); saved || err != nil {
		t.Fatal("cancellation must leave files alone")
	}
	path := filepath.Join(t.TempDir(), "theme")
	if saved, err := saveThemeArchive(path, []byte("first")); !saved || err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved, err := saveThemeArchive(path+".zip", []byte("second")); saved || err != errThemeStorage {
		t.Fatalf("overwrote existing archive: %v", err)
	}
	if data, err := os.ReadFile(path + ".zip"); err != nil || string(data) != "first" {
		t.Fatal("original archive changed")
	}
}
