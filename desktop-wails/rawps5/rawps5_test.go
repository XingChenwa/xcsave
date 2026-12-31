package rawps5

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	testAccountAHex         = "0102030405060708"
	testAccountAReversedHex = "0807060504030201"
	testAccountBHex         = "1112131415161718"
)

// --- synthetic param.sfo helper (rawps5 tests do not rely on external fixtures) ---

type testSFOField struct {
	key    string
	format uint16
	value  []byte
}

func buildTestSFO(t *testing.T, fields []testSFOField) []byte {
	t.Helper()
	keyOffsets := make([]int, len(fields))
	keyTableSize := 0
	for i, field := range fields {
		keyOffsets[i] = keyTableSize
		keyTableSize += len(field.key) + 1
	}
	keyTable := 20 + 16*len(fields)
	dataTable := keyTable + keyTableSize
	dataOffsets := make([]int, len(fields))
	data := make([]byte, 0)
	for i, field := range fields {
		dataOffsets[i] = len(data)
		data = append(data, field.value...)
	}
	raw := make([]byte, dataTable+len(data))
	binary.LittleEndian.PutUint32(raw[0:4], 0x46535000)
	binary.LittleEndian.PutUint32(raw[4:8], 0x00000101)
	binary.LittleEndian.PutUint32(raw[8:12], uint32(keyTable))
	binary.LittleEndian.PutUint32(raw[12:16], uint32(dataTable))
	binary.LittleEndian.PutUint32(raw[16:20], uint32(len(fields)))

	keysAt := keyTable
	for i, field := range fields {
		copy(raw[keysAt:], field.key)
		raw[keysAt+len(field.key)] = 0
		keysAt += len(field.key) + 1

		entry := 20 + 16*i
		binary.LittleEndian.PutUint16(raw[entry:entry+2], uint16(keyOffsets[i]))
		binary.LittleEndian.PutUint16(raw[entry+2:entry+4], field.format)
		binary.LittleEndian.PutUint32(raw[entry+4:entry+8], uint32(len(field.value)))
		binary.LittleEndian.PutUint32(raw[entry+8:entry+12], uint32(len(field.value)))
		binary.LittleEndian.PutUint32(raw[entry+12:entry+16], uint32(dataOffsets[i]))
	}
	copy(raw[dataTable:], data)
	return raw
}

// buildAccountSFO creates a TITLE/TITLE_ID/SAVEDATA_DIRECTORY SFO with an
// optional 8-byte ACCOUNT_ID field (share the account format code 0x0004).
func buildAccountSFO(t *testing.T, account []byte) []byte {
	t.Helper()
	fields := []testSFOField{
		{key: "TITLE", format: 0x0204, value: []byte("Raw Test Save")},
		{key: "TITLE_ID", format: 0x0204, value: []byte("PPSA01547")},
		{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("SAVEDATA0000")},
	}
	if account != nil {
		fields = append(fields, testSFOField{key: "ACCOUNT_ID", format: 0x0004, value: account})
	}
	return buildTestSFO(t, fields)
}

func testAccountBytes(t *testing.T, hexValue string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(hexValue)
	if err != nil || len(raw) != 8 {
		t.Fatalf("bad test account %q: %v", hexValue, err)
	}
	return raw
}

// --- synthetic zip helpers ---

type testZipEntry struct {
	name     string
	content  []byte
	mode     fs.FileMode
	dir      bool
	symlink  bool
	modified time.Time
}

func writeTestZip(t *testing.T, zipPath string, entries []testZipEntry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if !entry.modified.IsZero() {
			header.Modified = entry.modified
		}
		switch {
		case entry.symlink:
			header.Method = zip.Store
			header.SetMode(os.ModeSymlink | 0o777)
		case entry.dir || strings.HasSuffix(entry.name, "/"):
			header.Method = zip.Store
			header.SetMode(os.ModeDir | 0o755)
		case entry.mode != 0:
			header.SetMode(entry.mode)
		}
		target, err := writer.CreateHeader(header)
		if err != nil {
			_ = writer.Close()
			_ = file.Close()
			t.Fatalf("create zip member %q: %v", entry.name, err)
		}
		if len(entry.content) > 0 {
			if _, err := target.Write(entry.content); err != nil {
				_ = writer.Close()
				_ = file.Close()
				t.Fatalf("write zip member %q: %v", entry.name, err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func readTestZip(t *testing.T, zipPath string) map[string][]byte {
	t.Helper()
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer reader.Close()
	result := make(map[string][]byte, len(reader.File))
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		stream, err := entry.Open()
		if err != nil {
			t.Fatalf("open zip member %q: %v", entry.Name, err)
		}
		data, err := io.ReadAll(stream)
		_ = stream.Close()
		if err != nil {
			t.Fatalf("read zip member %q: %v", entry.Name, err)
		}
		result[entry.Name] = data
	}
	return result
}

func zipEntryNames(t *testing.T, zipPath string) []string {
	t.Helper()
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer reader.Close()
	names := make([]string, 0, len(reader.File))
	for _, entry := range reader.File {
		names = append(names, entry.Name)
	}
	sort.Strings(names)
	return names
}

func sortedContentKeys(content map[string][]byte) []string {
	names := make([]string, 0, len(content))
	for name := range content {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func assertZipContent(t *testing.T, zipPath string, want map[string][]byte) {
	t.Helper()
	got := readTestZip(t, zipPath)
	if len(got) != len(want) {
		t.Fatalf("zip file count = %d, want %d (got %v)", len(got), len(want), sortedContentKeys(got))
	}
	for name, wantBytes := range want {
		gotBytes, ok := got[name]
		if !ok {
			t.Fatalf("zip is missing %q (got %v)", name, sortedContentKeys(got))
		}
		if !bytes.Equal(gotBytes, wantBytes) {
			t.Fatalf("zip member %q content mismatch (got %d bytes, want %d bytes)", name, len(gotBytes), len(wantBytes))
		}
	}
}

func assertStrings(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func assertNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Fatalf("%s exists, want it to be absent", path)
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat %s: %v", path, err)
	}
}

// --- workspace filesystem helpers ---

func writeWorkspaceFile(t *testing.T, root, rel string, data []byte, perm fs.FileMode) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, perm); err != nil {
		t.Fatal(err)
	}
	if perm != 0 {
		if err := os.Chmod(full, perm); err != nil {
			t.Fatal(err)
		}
	}
}

func listFilesUnder(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(files)
	return files
}

func sha256FileForTest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// --- BuildImportPack tests ---

func TestBuildSingleSlotPackRequiresOwnSFO(t *testing.T) {
	const leaf = "sdimg_sce_sdmemory"
	names := []string{leaf}
	sfo := buildAccountSFO(t, testAccountBytes(t, testAccountAHex))
	for _, tt := range []struct {
		name      string
		files     []testZipEntry
		wantError string
	}{
		{"missing", nil, "sce_sys/param.sfo"},
		{"empty", []testZipEntry{{name: leaf + "/sce_sys/param.sfo"}}, "sce_sys/param.sfo"},
		{"wrong-directory", []testZipEntry{{name: leaf + "/param.sfo", content: sfo}}, "sce_sys/param.sfo"},
		{"different-image", []testZipEntry{{name: "sdimg_other/sce_sys/param.sfo", content: sfo}}, "sce_sys/param.sfo"},
		{"duplicate", []testZipEntry{{name: leaf + "/sce_sys/param.sfo", content: sfo}, {name: "sce_sys/param.sfo", content: sfo}}, "重复"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			batch, out := filepath.Join(dir, "result.zip"), filepath.Join(dir, "imported.zip")
			writeTestZip(t, batch, append(tt.files, testZipEntry{name: leaf + "/memory.dat", content: []byte("opaque")}))
			if _, err := BuildSingleSlotPack(batch, out, names, names); err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("unexpected import result: %v", err)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("incomplete pack published: %v", err)
			}
			if tt.name == "missing" {
				// An all-games request can contain one image. Scope is explicit.
				if _, err := BuildImportPack(batch, out, names, names); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestBuildSingleSlotPackPreservesAllFiles(t *testing.T) {
	const leaf = "sdimg_sce_sdmemory"
	names := []string{leaf}
	for _, root := range []string{leaf + "/", "sce_sdmemory/", ""} {
		dir := t.TempDir()
		batch, out := filepath.Join(dir, "batch.zip"), filepath.Join(dir, "imported.zip")
		files := map[string][]byte{
			"sce_sys/param.sfo":    []byte("opaque metadata"),
			"sce_sys/keystone":     {0, 1, 2, 3},
			"memory.dat":           []byte("ASAV\x00\xff"),
			"chives.dat":           []byte("preserve"),
			"chives.json":          []byte("{}"),
			"extension/nested.bin": {0x77, 0xfe},
		}
		var entries []testZipEntry
		want := make(map[string][]byte)
		for name, data := range files {
			entries = append(entries, testZipEntry{name: root + name, content: data})
			want["image-000/"+leaf+"/"+name] = data
		}
		writeTestZip(t, batch, entries)
		if _, err := BuildSingleSlotPack(batch, out, names, names); err != nil {
			t.Fatal(err)
		}
		assertZipContent(t, out, want)
		if _, err := BuildSingleSlotPack(batch, filepath.Join(dir, "invalid.zip"), []string{leaf, "sdimg_second"}, []string{leaf, "sdimg_second"}); err == nil {
			t.Fatal("accepted two images in single slot mode")
		}
	}
}

func TestBuildImportPackSingleSourceMapping(t *testing.T) {
	dir := t.TempDir()
	batchPath := filepath.Join(dir, "batch.zip")
	sfoBytes := buildAccountSFO(t, testAccountBytes(t, testAccountAHex))
	asavBytes := append([]byte("ASAV"), 0x00, 0x01, 0x02, 0xff)
	writeTestZip(t, batchPath, []testZipEntry{
		{name: "sdimg_SAVEDATASARC0000/", dir: true},
		{name: "sdimg_SAVEDATASARC0000/sce_sys/param.sfo", content: sfoBytes},
		{name: "sdimg_SAVEDATASARC0000/ASAV_STORY", content: asavBytes},
		{name: "SAVEDATASARC0000/stripped-root.bin", content: []byte("stripped root")},
		{name: "unexpected-root/extra.bin", content: []byte("single-source fallback")},
	})

	outputPath := filepath.Join(dir, "local", "imported.zip")
	result, err := BuildImportPack(batchPath, outputPath,
		[]string{"sdimg_SAVEDATASARC0000"}, []string{"leafA"})
	if err != nil {
		t.Fatalf("BuildImportPack() error = %v", err)
	}
	if result.Files != 4 {
		t.Fatalf("ImportResult.Files = %d, want 4", result.Files)
	}
	want := map[string][]byte{
		"image-000/leafA/sce_sys/param.sfo":         sfoBytes,
		"image-000/leafA/ASAV_STORY":                asavBytes,
		"image-000/leafA/stripped-root.bin":         []byte("stripped root"),
		"image-000/leafA/unexpected-root/extra.bin": []byte("single-source fallback"),
	}
	assertZipContent(t, outputPath, want)
	assertStrings(t, "pack entries", zipEntryNames(t, outputPath), sortedContentKeys(want))
}

func TestBuildImportPackMultiSourceMapping(t *testing.T) {
	dir := t.TempDir()
	batchPath := filepath.Join(dir, "batch.zip")
	writeTestZip(t, batchPath, []testZipEntry{
		{name: "A/a.txt", content: []byte("stripped root A")},
		{name: "sdimg_B/sce_sys/param.sfo", content: []byte("sfo for B")},
		{name: "B/sub/b.bin", content: []byte("stripped root B")},
	})
	outputPath := filepath.Join(dir, "imported.zip")
	result, err := BuildImportPack(batchPath, outputPath,
		[]string{"sdimg_A", "sdimg_B"}, []string{"leafA", "leafB"})
	if err != nil {
		t.Fatalf("BuildImportPack() error = %v", err)
	}
	if result.Files != 3 {
		t.Fatalf("ImportResult.Files = %d, want 3", result.Files)
	}
	want := map[string][]byte{
		"image-000/leafA/a.txt":             []byte("stripped root A"),
		"image-001/leafB/sce_sys/param.sfo": []byte("sfo for B"),
		"image-001/leafB/sub/b.bin":         []byte("stripped root B"),
	}
	assertZipContent(t, outputPath, want)
	assertStrings(t, "pack entries", zipEntryNames(t, outputPath), sortedContentKeys(want))
}

func TestBuildImportPackRejectsUnmappedRootWithMultipleSources(t *testing.T) {
	dir := t.TempDir()
	batchPath := filepath.Join(dir, "batch.zip")
	writeTestZip(t, batchPath, []testZipEntry{
		{name: "sdimg_A/ok.txt", content: []byte("ok")},
		{name: "unknown-root/bad.txt", content: []byte("bad")},
	})
	outputPath := filepath.Join(dir, "imported.zip")
	if _, err := BuildImportPack(batchPath, outputPath,
		[]string{"sdimg_A", "sdimg_B"}, []string{"leafA", "leafB"}); err == nil {
		t.Fatal("BuildImportPack() error = nil, want unmatched-root error")
	}
	assertNoFile(t, outputPath)
}

func TestBuildImportPackRejectsBadSourceNames(t *testing.T) {
	dir := t.TempDir()
	batchPath := filepath.Join(dir, "batch.zip")
	writeTestZip(t, batchPath, []testZipEntry{{name: "sdimg_A/file.txt", content: []byte("x")}})

	tooManySources := make([]string, maxImportImages+1)
	tooManyOriginals := make([]string, maxImportImages+1)
	for i := range tooManySources {
		tooManySources[i] = fmt.Sprintf("sdimg_%d", i)
		tooManyOriginals[i] = fmt.Sprintf("leaf%d", i)
	}
	tests := []struct {
		name      string
		sources   []string
		originals []string
	}{
		{name: "no sources", sources: nil, originals: nil},
		{name: "length mismatch", sources: []string{"sdimg_A"}, originals: []string{"leafA", "leafB"}},
		{name: "too many sources", sources: tooManySources, originals: tooManyOriginals},
		{name: "unsafe original name", sources: []string{"sdimg_A"}, originals: []string{"../leaf"}},
		{name: "unsafe source name", sources: []string{"sdimg_A/x"}, originals: []string{"leafA"}},
		{name: "empty original name", sources: []string{"sdimg_A"}, originals: []string{""}},
		{name: "empty source name", sources: []string{""}, originals: []string{"leafA"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "imported.zip")
			if _, err := BuildImportPack(batchPath, outputPath, test.sources, test.originals); err == nil {
				t.Fatal("BuildImportPack() error = nil, want error")
			}
			assertNoFile(t, outputPath)
		})
	}
}

func TestBuildImportPackRejectsUnsafeArchives(t *testing.T) {
	tests := []struct {
		name    string
		entries []testZipEntry
	}{
		{name: "parent traversal", entries: []testZipEntry{{name: "../escape.txt", content: []byte("x")}}},
		{name: "absolute path", entries: []testZipEntry{{name: "/absolute.txt", content: []byte("x")}}},
		{name: "backslash path", entries: []testZipEntry{{name: `dir\evil.txt`, content: []byte("x")}}},
		{name: "drive colon path", entries: []testZipEntry{{name: "C:/evil.txt", content: []byte("x")}}},
		{name: "dot segment", entries: []testZipEntry{{name: "sdimg_A/./dot.txt", content: []byte("x")}}},
		{name: "dotdot segment", entries: []testZipEntry{{name: "sdimg_A/../evil.txt", content: []byte("x")}}},
		{name: "empty segment", entries: []testZipEntry{{name: "sdimg_A//double.txt", content: []byte("x")}}},
		{name: "duplicate exact", entries: []testZipEntry{
			{name: "sdimg_A/dup.txt", content: []byte("one")},
			{name: "sdimg_A/dup.txt", content: []byte("two")},
		}},
		{name: "duplicate case", entries: []testZipEntry{
			{name: "sdimg_A/Dup.txt", content: []byte("one")},
			{name: "sdimg_A/dup.txt", content: []byte("two")},
		}},
		{name: "symlink", entries: []testZipEntry{
			{name: "sdimg_A/link", symlink: true, content: []byte("../outside")},
		}},
		{name: "no files", entries: []testZipEntry{{name: "sdimg_A/", dir: true}}},
		{name: "root only file", entries: []testZipEntry{{name: "sdimg_A", content: []byte("root")}}},
		{name: "mapped duplicate", entries: []testZipEntry{
			{name: "sdimg_A/x", content: []byte("matched")},
			{name: "x", content: []byte("fallback")},
		}},
		{name: "mapped prefix conflict", entries: []testZipEntry{
			{name: "sdimg_A/x", content: []byte("matched")},
			{name: "x/y", content: []byte("fallback")},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			batchPath := filepath.Join(dir, "batch.zip")
			writeTestZip(t, batchPath, test.entries)
			outputPath := filepath.Join(dir, "imported.zip")
			if _, err := BuildImportPack(batchPath, outputPath,
				[]string{"sdimg_A"}, []string{"leafA"}); err == nil {
				t.Fatal("BuildImportPack() error = nil, want error")
			}
			assertNoFile(t, outputPath)
		})
	}
}

func TestBuildImportPackRejectsTooManyMembers(t *testing.T) {
	dir := t.TempDir()
	batchPath := filepath.Join(dir, "batch.zip")
	entries := make([]testZipEntry, 0, maxArchiveFiles+1)
	for i := 0; i < maxArchiveFiles+1; i++ {
		entries = append(entries, testZipEntry{
			name:    fmt.Sprintf("sdimg_A/f%04d.txt", i),
			content: []byte("x"),
		})
	}
	writeTestZip(t, batchPath, entries)
	outputPath := filepath.Join(dir, "imported.zip")
	if _, err := BuildImportPack(batchPath, outputPath,
		[]string{"sdimg_A"}, []string{"leafA"}); err == nil {
		t.Fatal("BuildImportPack() error = nil, want too-many-files error")
	}
	assertNoFile(t, outputPath)
}

// --- WritePack / ExtractPack tests ---

func TestWritePackExtractPackRoundTrip(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	sfoA := buildAccountSFO(t, testAccountBytes(t, testAccountAHex))
	sfoB := buildAccountSFO(t, testAccountBytes(t, testAccountBHex))
	files := map[string][]byte{
		"image-000/leafA/sce_sys/param.sfo": sfoA,
		"image-000/leafA/memory.dat":        []byte("ASAV-like-game-file"),
		"image-000/leafA/empty.bin":         {},
		"image-000/leafA/sub/deep/data.bin": {0x00, 0xff, 0x10, 0x20},
		"image-000/leafA/exec.sh":           []byte("#!/bin/sh\necho hi\n"),
		"image-000/leafA/workspace.json":    []byte("nested metadata is a normal save file"),
		"image-001/leafB/save.bin":          []byte("second image"),
		"image-001/leafB/sce_sys/param.sfo": sfoB,
	}
	for rel, data := range files {
		perm := fs.FileMode(0o644)
		if rel == "image-000/leafA/exec.sh" {
			perm = 0o755
		}
		writeWorkspaceFile(t, workspace, rel, data, perm)
	}
	// Entries that WritePack must skip.
	writeWorkspaceFile(t, workspace, "workspace.json", []byte(`{"id":"test"}`), 0o644)
	writeWorkspaceFile(t, workspace, ".git/config", []byte("[core]"), 0o644)
	writeWorkspaceFile(t, workspace, ".xcsave-backup", []byte("temp"), 0o644)
	writeWorkspaceFile(t, workspace, "notes.txt", []byte("not part of the pack"), 0o644)
	writeWorkspaceFile(t, workspace, "image-000/leafA/.hidden", []byte("hidden"), 0o644)
	writeWorkspaceFile(t, workspace, "image-000/leafA/.cache/cached.bin", []byte("hidden dir"), 0o644)
	writeWorkspaceFile(t, workspace, "image-002/.hiddenleaf/file.bin", []byte("hidden leaf"), 0o644)
	writeWorkspaceFile(t, workspace, "image-1234/leaf/file.txt", []byte("not a three-digit image"), 0o644)

	editedZip := filepath.Join(root, "edited.zip")
	if err := WritePack(workspace, editedZip); err != nil {
		t.Fatalf("WritePack() error = %v", err)
	}
	wantNames := sortedContentKeys(files)
	assertStrings(t, "edited pack entries", zipEntryNames(t, editedZip), wantNames)
	assertZipContent(t, editedZip, files)

	// Same workspace state must produce identical bytes.
	editedZip2 := filepath.Join(root, "edited2.zip")
	if err := WritePack(workspace, editedZip2); err != nil {
		t.Fatalf("second WritePack() error = %v", err)
	}
	first, err := os.ReadFile(editedZip)
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(editedZip2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("WritePack() output is not deterministic for an unchanged workspace")
	}

	extracted := filepath.Join(root, "extracted")
	if err := ExtractPack(editedZip, extracted); err != nil {
		t.Fatalf("ExtractPack() error = %v", err)
	}
	assertStrings(t, "extracted files", listFilesUnder(t, extracted), wantNames)
	for rel, want := range files {
		got, err := os.ReadFile(filepath.Join(extracted, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read extracted %s: %v", rel, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("extracted %s content mismatch", rel)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(extracted, "image-000", "leafA", "exec.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("extracted exec.sh mode = %o, want 755", info.Mode().Perm())
		}
		plain, err := os.Stat(filepath.Join(extracted, "image-000", "leafA", "memory.dat"))
		if err != nil {
			t.Fatal(err)
		}
		if plain.Mode().Perm() != 0o644 {
			t.Fatalf("extracted memory.dat mode = %o, want 644", plain.Mode().Perm())
		}
	}
}

func TestExtractPackOverwritesExistingFilesAndKeepsUnrelated(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "pack.zip")
	writeTestZip(t, pack, []testZipEntry{
		{name: "image-000/leaf/file.txt", content: []byte("new content")},
		{name: "image-001/leaf/other.txt", content: []byte("also new")},
	})
	workspace := filepath.Join(root, "workspace")
	writeWorkspaceFile(t, workspace, "image-000/leaf/file.txt", []byte("old content"), 0o644)
	writeWorkspaceFile(t, workspace, "stale.txt", []byte("keep me"), 0o644)

	if err := ExtractPack(pack, workspace); err != nil {
		t.Fatalf("ExtractPack() error = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(workspace, "image-000", "leaf", "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new content" {
		t.Fatalf("overwritten file = %q, want %q", got, "new content")
	}
	for rel, want := range map[string]string{
		"stale.txt":                "keep me",
		"image-001/leaf/other.txt": "also new",
	} {
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", rel, data, want)
		}
	}
	assertStrings(t, "workspace files", listFilesUnder(t, workspace), []string{
		"image-000/leaf/file.txt",
		"image-001/leaf/other.txt",
		"stale.txt",
	})
}

func TestExtractPackCreatesParentsForNestedAndExplicitDirectories(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "pack.zip")
	writeTestZip(t, pack, []testZipEntry{
		{name: "image-000/", dir: true},
		{name: "image-000/leaf/", dir: true},
		{name: "image-000/leaf/sub/", dir: true},
		{name: "image-000/leaf/sub/file.txt", content: []byte("nested")},
		{name: "image-001/leaf2/deep/er/other.bin", content: []byte{1, 2, 3}},
	})
	workspace := filepath.Join(root, "new", "workspace")
	if err := ExtractPack(pack, workspace); err != nil {
		t.Fatalf("ExtractPack() error = %v", err)
	}
	assertStrings(t, "workspace files", listFilesUnder(t, workspace), []string{
		"image-000/leaf/sub/file.txt",
		"image-001/leaf2/deep/er/other.bin",
	})
	if got, err := os.ReadFile(filepath.Join(workspace, "image-000", "leaf", "sub", "file.txt")); err != nil || string(got) != "nested" {
		t.Fatalf("nested file = %q / %v", got, err)
	}
}

func TestExtractPackRejectsUnsafePacks(t *testing.T) {
	tests := []struct {
		name    string
		entries []testZipEntry
	}{
		{name: "parent traversal", entries: []testZipEntry{{name: "image-000/leaf/../../../escape.txt", content: []byte("x")}}},
		{name: "absolute path", entries: []testZipEntry{{name: "/absolute.txt", content: []byte("x")}}},
		{name: "backslash path", entries: []testZipEntry{{name: `image-000\leaf\evil.txt`, content: []byte("x")}}},
		{name: "drive colon path", entries: []testZipEntry{{name: "C:/evil.txt", content: []byte("x")}}},
		{name: "dotdot segment", entries: []testZipEntry{{name: "image-000/leaf/../../evil.txt", content: []byte("x")}}},
		{name: "symlink member", entries: []testZipEntry{{name: "image-000/leaf/link", symlink: true, content: []byte("../outside")}}},
		{name: "non-image top-level file", entries: []testZipEntry{
			{name: "workspace.json", content: []byte(`{"id":"x"}`)},
			{name: "image-000/leaf/file.txt", content: []byte("x")},
		}},
		{name: "non-image top-level directory", entries: []testZipEntry{
			{name: "notes/", dir: true},
			{name: "image-000/leaf/file.txt", content: []byte("x")},
		}},
		{name: "flat image file", entries: []testZipEntry{{name: "image-000/file.txt", content: []byte("x")}}},
		{name: "image root is file", entries: []testZipEntry{{name: "image-000", content: []byte("x")}}},
		{name: "multiple leaves", entries: []testZipEntry{
			{name: "image-000/leafA/a.txt", content: []byte("a")},
			{name: "image-000/leafB/b.txt", content: []byte("b")},
		}},
		{name: "duplicate exact", entries: []testZipEntry{
			{name: "image-000/leaf/a.txt", content: []byte("one")},
			{name: "image-000/leaf/a.txt", content: []byte("two")},
		}},
		{name: "duplicate case", entries: []testZipEntry{
			{name: "image-000/leaf/A.txt", content: []byte("one")},
			{name: "image-000/leaf/a.txt", content: []byte("two")},
		}},
		{name: "empty archive", entries: nil},
		{name: "only directories", entries: []testZipEntry{
			{name: "image-000/", dir: true},
			{name: "image-000/leaf/", dir: true},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			pack := filepath.Join(root, "pack.zip")
			writeTestZip(t, pack, test.entries)
			workspace := filepath.Join(root, "workspace")
			if err := ExtractPack(pack, workspace); err == nil {
				t.Fatal("ExtractPack() error = nil, want error")
			}
			assertNoFile(t, workspace)
			assertNoFile(t, filepath.Join(root, "escape.txt"))
		})
	}
}

func TestExtractPackRejectsConflictingSymlinks(t *testing.T) {
	t.Run("directory component symlink", func(t *testing.T) {
		root := t.TempDir()
		workspace := filepath.Join(root, "workspace")
		outside := filepath.Join(root, "outside")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(workspace, "image-000")); err != nil {
			t.Skipf("symlink unavailable on this system: %v", err)
		}
		pack := filepath.Join(root, "pack.zip")
		writeTestZip(t, pack, []testZipEntry{
			{name: "image-000/leaf/file.txt", content: []byte("payload")},
		})
		if err := ExtractPack(pack, workspace); err == nil {
			t.Fatal("ExtractPack() error = nil, want symlink conflict error")
		}
		assertNoFile(t, filepath.Join(outside, "leaf", "file.txt"))
	})

	t.Run("target file symlink", func(t *testing.T) {
		root := t.TempDir()
		workspace := filepath.Join(root, "workspace")
		outside := filepath.Join(root, "outside")
		if err := os.MkdirAll(filepath.Join(workspace, "image-000", "leaf"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		outsideTarget := filepath.Join(outside, "target.txt")
		if err := os.WriteFile(outsideTarget, []byte("original"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideTarget, filepath.Join(workspace, "image-000", "leaf", "file.txt")); err != nil {
			t.Skipf("symlink unavailable on this system: %v", err)
		}
		pack := filepath.Join(root, "pack.zip")
		writeTestZip(t, pack, []testZipEntry{
			{name: "image-000/leaf/file.txt", content: []byte("payload")},
		})
		if err := ExtractPack(pack, workspace); err == nil {
			t.Fatal("ExtractPack() error = nil, want target symlink conflict error")
		}
		data, err := os.ReadFile(outsideTarget)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "original" {
			t.Fatalf("outside symlink target changed to %q", data)
		}
	})
}

func TestWritePackRejectsInvalidWorkspaces(t *testing.T) {
	t.Run("symlink inside image tree", func(t *testing.T) {
		root := t.TempDir()
		workspace := filepath.Join(root, "workspace")
		writeWorkspaceFile(t, workspace, "image-000/leaf/target.txt", []byte("target"), 0o644)
		if err := os.Symlink(filepath.Join("..", "..", "target.txt"), filepath.Join(workspace, "image-000", "leaf", "link.txt")); err != nil {
			t.Skipf("symlink unavailable on this system: %v", err)
		}
		output := filepath.Join(root, "out.zip")
		if err := WritePack(workspace, output); err == nil {
			t.Fatal("WritePack() error = nil, want symlink error")
		}
		assertNoFile(t, output)
	})

	t.Run("symlink workspace root", func(t *testing.T) {
		root := t.TempDir()
		realDir := filepath.Join(root, "real")
		writeWorkspaceFile(t, realDir, "image-000/leaf/file.txt", []byte("data"), 0o644)
		linkDir := filepath.Join(root, "linked")
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Skipf("symlink unavailable on this system: %v", err)
		}
		output := filepath.Join(root, "out.zip")
		if err := WritePack(linkDir, output); err == nil {
			t.Fatal("WritePack() error = nil, want workspace-root symlink error")
		}
		assertNoFile(t, output)
	})

	tests := []struct {
		name   string
		layout map[string][]byte
	}{
		{
			name: "multiple leaves",
			layout: map[string][]byte{
				"image-000/leafA/a.txt": []byte("a"),
				"image-000/leafB/b.txt": []byte("b"),
			},
		},
		{
			name: "image root is a file",
			layout: map[string][]byte{
				"image-000": []byte("file at image root"),
			},
		},
		{
			name: "leaf is a file",
			layout: map[string][]byte{
				"image-000/leaf": []byte("file at leaf level"),
			},
		},
		{name: "empty workspace", layout: map[string][]byte{}},
		{
			name: "only skipped top-level entries",
			layout: map[string][]byte{
				"workspace.json":           []byte(`{"id":"x"}`),
				".git/config":              []byte("[core]"),
				"notes.txt":                []byte("notes"),
				"image-1234/leaf/file.txt": []byte("bad image digits"),
			},
		},
		{
			name: "only hidden image files",
			layout: map[string][]byte{
				"image-000/leaf/.hidden": []byte("hidden"),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			workspace := filepath.Join(root, "workspace")
			if err := os.MkdirAll(workspace, 0o755); err != nil {
				t.Fatal(err)
			}
			for rel, data := range test.layout {
				writeWorkspaceFile(t, workspace, rel, data, 0o644)
			}
			output := filepath.Join(root, "out.zip")
			if err := WritePack(workspace, output); err == nil {
				t.Fatal("WritePack() error = nil, want error")
			}
			assertNoFile(t, output)
		})
	}
}

func TestWritePackExcludesOutputInsideWorkspace(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	writeWorkspaceFile(t, workspace, "image-000/leaf/a.txt", []byte("alpha"), 0o644)
	writeWorkspaceFile(t, workspace, "image-001/leaf/b.txt", []byte("beta"), 0o644)
	output := filepath.Join(workspace, "image-000", "leaf", "pack.zip")

	if err := WritePack(workspace, output); err != nil {
		t.Fatalf("WritePack() error = %v", err)
	}
	wantNames := []string{"image-000/leaf/a.txt", "image-001/leaf/b.txt"}
	assertStrings(t, "pack entries", zipEntryNames(t, output), wantNames)
	assertZipContent(t, output, map[string][]byte{
		"image-000/leaf/a.txt": []byte("alpha"),
		"image-001/leaf/b.txt": []byte("beta"),
	})

	// A second run sees the existing output inside the image tree and must not
	// archive it.
	first, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := WritePack(workspace, output); err != nil {
		t.Fatalf("second WritePack() error = %v", err)
	}
	assertStrings(t, "pack entries after rerun", zipEntryNames(t, output), wantNames)
	second, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("WritePack() rerun including its own previous output changed the archive")
	}
}

// --- BuildUploadWorkspace tests ---

// uploadTestContents are the relative files used by the upload fixtures. The
// ASAV-looking payload is intentionally not skipped or validated.
func uploadTestContents() map[string][]byte {
	return map[string][]byte{
		"ASAV_STORY":        []byte("ASAV\x00story-bytes"),
		"memory.dat":        []byte("game-file-bytes"),
		"sce_sys/icon0.png": []byte("PNG-icon"),
		"sub/data.bin":      {0x00, 0xff, 0x10},
	}
}

func uploadPackEntries(t *testing.T, account []byte) []testZipEntry {
	t.Helper()
	contents := uploadTestContents()
	entries := []testZipEntry{
		{name: "workspace.json", content: []byte(`{"id":"raw"}`)},
		{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, account)},
		{name: "image-000/leaf/ASAV_STORY", content: contents["ASAV_STORY"]},
		{name: "image-000/leaf/memory.dat", content: contents["memory.dat"]},
		{name: "image-000/leaf/sce_sys/icon0.png", content: contents["sce_sys/icon0.png"]},
		{name: "image-000/leaf/sub/data.bin", content: contents["sub/data.bin"]},
		{name: "image-001/other/sce_sys/param.sfo", content: buildAccountSFO(t, testAccountBytes(t, testAccountBHex))},
		{name: "image-001/other/save.bin", content: []byte("other image")},
	}
	return entries
}

func uploadExpectedFiles(leaf string, sfoBytes []byte) map[string][]byte {
	expected := map[string][]byte{
		leaf + "/ASAV_STORY":        uploadTestContents()["ASAV_STORY"],
		leaf + "/memory.dat":        uploadTestContents()["memory.dat"],
		leaf + "/sce_sys/icon0.png": uploadTestContents()["sce_sys/icon0.png"],
		leaf + "/sce_sys/param.sfo": sfoBytes,
		leaf + "/sub/data.bin":      uploadTestContents()["sub/data.bin"],
	}
	return expected
}

func TestBuildUploadWorkspaceHappyPath(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "edited.zip")
	accountBytes := testAccountBytes(t, testAccountAHex)
	sfoBytes := buildAccountSFO(t, accountBytes)
	writeTestZip(t, pack, uploadPackEntries(t, accountBytes))

	output := filepath.Join(root, "staging", "workspaces", "image-000.zip")
	workspace, err := BuildUploadWorkspace(pack, "image-000", "leaf", output, "")
	if err != nil {
		t.Fatalf("BuildUploadWorkspace() error = %v", err)
	}
	if workspace.Path != output {
		t.Fatalf("Workspace.Path = %q, want %q", workspace.Path, output)
	}
	if workspace.Account != testAccountAHex {
		t.Fatalf("Workspace.Account = %q, want %q", workspace.Account, testAccountAHex)
	}
	if len(workspace.SHA256) != 64 {
		t.Fatalf("Workspace.SHA256 = %q, want 64 hex characters", workspace.SHA256)
	}
	if want := sha256FileForTest(t, output); workspace.SHA256 != want {
		t.Fatalf("Workspace.SHA256 = %q, want %q", workspace.SHA256, want)
	}

	expected := uploadExpectedFiles("leaf", sfoBytes)
	wantNames := sortedContentKeys(expected)
	assertStrings(t, "Workspace.Files", workspace.Files, wantNames)
	assertStrings(t, "workspace zip entries", zipEntryNames(t, output), wantNames)
	assertZipContent(t, output, expected)
}

func TestBuildUploadWorkspaceAccountMatching(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "edited.zip")
	accountBytes := testAccountBytes(t, testAccountAHex)
	writeTestZip(t, pack, uploadPackEntries(t, accountBytes))

	tests := []struct {
		name     string
		expected string
		wantErr  bool
	}{
		{name: "empty expected", expected: ""},
		{name: "raw match", expected: testAccountAHex},
		{name: "reversed bytes match", expected: testAccountAReversedHex},
		{name: "uppercase expected", expected: strings.ToUpper(testAccountAHex)},
		{name: "different account", expected: testAccountBHex, wantErr: true},
		{name: "all-zero expected", expected: "0000000000000000", wantErr: true},
		{name: "malformed expected", expected: "not-a-hex-account", wantErr: true},
		{name: "short expected", expected: "010203040506070", wantErr: true},
	}
	for i, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "workspace", "image-000.zip")
			workspace, err := BuildUploadWorkspace(pack, "image-000", "leaf", output, test.expected)
			if test.wantErr {
				if err == nil {
					t.Fatal("BuildUploadWorkspace() error = nil, want account mismatch error")
				}
				assertNoFile(t, output)
				return
			}
			if err != nil {
				t.Fatalf("BuildUploadWorkspace() error = %v", err)
			}
			if workspace.Account != testAccountAHex {
				t.Fatalf("Workspace.Account = %q, want %q", workspace.Account, testAccountAHex)
			}
			if _, err := os.Stat(output); err != nil {
				t.Fatalf("output %s missing: %v", output, err)
			}
			_ = i
		})
	}
}

func TestBuildUploadWorkspaceAccountValidation(t *testing.T) {
	accountBytes := testAccountBytes(t, testAccountAHex)
	validSFO := buildAccountSFO(t, accountBytes)
	trailingZeroSFO := buildTestSFO(t, []testSFOField{
		{key: "TITLE", format: 0x0204, value: []byte("Trailing Zero")},
		{key: "ACCOUNT_ID", format: 0x0204, value: []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x00}},
	})
	oversizedSFO := append(buildAccountSFO(t, accountBytes), make([]byte, maxSFOFileBytes)...)

	tests := []struct {
		name        string
		entries     []testZipEntry
		wantErr     bool
		wantAccount string
		wantFiles   []string
	}{
		{
			name:    "missing param.sfo",
			entries: []testZipEntry{{name: "image-000/leaf/memory.dat", content: []byte("x")}},
			wantErr: true,
		},
		{
			name:    "missing account field",
			entries: []testZipEntry{{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, nil)}},
			wantErr: true,
		},
		{
			name:    "all-zero account",
			entries: []testZipEntry{{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, make([]byte, 8))}},
			wantErr: true,
		},
		{
			name:    "short account",
			entries: []testZipEntry{{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, []byte{1, 2, 3, 4, 5, 6, 7})}},
			wantErr: true,
		},
		{
			name:    "malformed sfo",
			entries: []testZipEntry{{name: "image-000/leaf/sce_sys/param.sfo", content: []byte("not a param.sfo")}},
			wantErr: true,
		},
		{
			name:    "param.sfo outside sce_sys",
			entries: []testZipEntry{{name: "image-000/leaf/param.sfo", content: validSFO}},
			wantErr: true,
		},
		{
			name:    "oversized param.sfo",
			entries: []testZipEntry{{name: "image-000/leaf/sce_sys/param.sfo", content: oversizedSFO}},
			wantErr: true,
		},
		{
			name:        "uppercase param.sfo path",
			entries:     []testZipEntry{{name: "image-000/leaf/sce_sys/PARAM.SFO", content: validSFO}},
			wantAccount: testAccountAHex,
			wantFiles:   []string{"leaf/sce_sys/PARAM.SFO"},
		},
		{
			name:        "trailing zero account labelled utf8",
			entries:     []testZipEntry{{name: "image-000/leaf/sce_sys/param.sfo", content: trailingZeroSFO}},
			wantAccount: "0102030405060700",
			wantFiles:   []string{"leaf/sce_sys/param.sfo"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			pack := filepath.Join(root, "edited.zip")
			writeTestZip(t, pack, test.entries)
			output := filepath.Join(root, "out", "image-000.zip")
			workspace, err := BuildUploadWorkspace(pack, "image-000", "leaf", output, "")
			if test.wantErr {
				if err == nil {
					t.Fatal("BuildUploadWorkspace() error = nil, want error")
				}
				assertNoFile(t, output)
				return
			}
			if err != nil {
				t.Fatalf("BuildUploadWorkspace() error = %v", err)
			}
			if workspace.Account != test.wantAccount {
				t.Fatalf("Workspace.Account = %q, want %q", workspace.Account, test.wantAccount)
			}
			assertStrings(t, "Workspace.Files", workspace.Files, test.wantFiles)
			assertStrings(t, "workspace zip entries", zipEntryNames(t, output), test.wantFiles)
		})
	}
}

func TestBuildUploadWorkspaceLeafSelection(t *testing.T) {
	accountA := testAccountBytes(t, testAccountAHex)
	accountB := testAccountBytes(t, testAccountBHex)
	sfoA := buildAccountSFO(t, accountA)
	sfoB := buildAccountSFO(t, accountB)

	tests := []struct {
		name        string
		entries     []testZipEntry
		prefix      string
		leaf        string
		wantErr     bool
		wantAccount string
		wantFiles   []string
		wantContent map[string][]byte
	}{
		{
			name:    "different leaf",
			entries: []testZipEntry{{name: "image-000/other/sce_sys/param.sfo", content: sfoA}},
			prefix:  "image-000",
			leaf:    "leaf",
			wantErr: true,
		},
		{
			name: "desired and different leaf",
			entries: []testZipEntry{
				{name: "image-000/leaf/sce_sys/param.sfo", content: sfoA},
				{name: "image-000/other/file.txt", content: []byte("x")},
			},
			prefix:  "image-000",
			leaf:    "leaf",
			wantErr: true,
		},
		{
			name:    "missing prefix",
			entries: []testZipEntry{{name: "image-001/other/sce_sys/param.sfo", content: sfoB}},
			prefix:  "image-000",
			leaf:    "leaf",
			wantErr: true,
		},
		{
			name:    "leaf file at depth two",
			entries: []testZipEntry{{name: "image-000/leaf", content: []byte("x")}},
			prefix:  "image-000",
			leaf:    "leaf",
			wantErr: true,
		},
		{
			name:    "invalid prefix",
			entries: []testZipEntry{{name: "image-000/leaf/file.txt", content: []byte("x")}},
			prefix:  "image-0",
			leaf:    "leaf",
			wantErr: true,
		},
		{
			name:    "unsafe leaf",
			entries: []testZipEntry{{name: "image-000/leaf/file.txt", content: []byte("x")}},
			prefix:  "image-000",
			leaf:    "../evil",
			wantErr: true,
		},
		{
			name: "second image selected",
			entries: []testZipEntry{
				{name: "image-000/leaf/sce_sys/param.sfo", content: sfoA},
				{name: "image-001/other/sce_sys/param.sfo", content: sfoB},
				{name: "image-001/other/save.bin", content: []byte("save B")},
			},
			prefix:      "image-001",
			leaf:        "other",
			wantAccount: testAccountBHex,
			wantFiles:   []string{"other/save.bin", "other/sce_sys/param.sfo"},
			wantContent: map[string][]byte{
				"other/save.bin":          []byte("save B"),
				"other/sce_sys/param.sfo": sfoB,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			pack := filepath.Join(root, "edited.zip")
			writeTestZip(t, pack, test.entries)
			output := filepath.Join(root, "out", "image.zip")
			workspace, err := BuildUploadWorkspace(pack, test.prefix, test.leaf, output, "")
			if test.wantErr {
				if err == nil {
					t.Fatal("BuildUploadWorkspace() error = nil, want error")
				}
				assertNoFile(t, output)
				return
			}
			if err != nil {
				t.Fatalf("BuildUploadWorkspace() error = %v", err)
			}
			if workspace.Account != test.wantAccount {
				t.Fatalf("Workspace.Account = %q, want %q", workspace.Account, test.wantAccount)
			}
			assertStrings(t, "Workspace.Files", workspace.Files, test.wantFiles)
			assertStrings(t, "workspace zip entries", zipEntryNames(t, output), test.wantFiles)
			assertZipContent(t, output, test.wantContent)
		})
	}
}

func TestBuildUploadWorkspaceRejectsUnsafePacks(t *testing.T) {
	tests := []struct {
		name    string
		entries []testZipEntry
	}{
		{name: "traversal", entries: []testZipEntry{
			{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, testAccountBytes(t, testAccountAHex))},
			{name: "../escape.txt", content: []byte("x")},
		}},
		{name: "unsafe path in selected image", entries: []testZipEntry{
			{name: "image-000/leaf/../../evil.txt", content: []byte("x")},
		}},
		{name: "unsafe path in ignored image", entries: []testZipEntry{
			{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, testAccountBytes(t, testAccountAHex))},
			{name: "image-001/other/../evil.txt", content: []byte("x")},
		}},
		{name: "backslash path", entries: []testZipEntry{
			{name: `image-000\leaf\file.txt`, content: []byte("x")},
		}},
		{name: "symlink in selected image", entries: []testZipEntry{
			{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, testAccountBytes(t, testAccountAHex))},
			{name: "image-000/leaf/link", symlink: true, content: []byte("../target")},
		}},
		{name: "duplicate in ignored image", entries: []testZipEntry{
			{name: "image-000/leaf/sce_sys/param.sfo", content: buildAccountSFO(t, testAccountBytes(t, testAccountAHex))},
			{name: "image-001/other/a.txt", content: []byte("one")},
			{name: "image-001/other/a.txt", content: []byte("two")},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			pack := filepath.Join(root, "edited.zip")
			writeTestZip(t, pack, test.entries)
			output := filepath.Join(root, "out", "image.zip")
			if _, err := BuildUploadWorkspace(pack, "image-000", "leaf", output, ""); err == nil {
				t.Fatal("BuildUploadWorkspace() error = nil, want error")
			}
			assertNoFile(t, output)
		})
	}
}

// --- VerifyUploadRoundTrip tests ---

func verifyWorkspaceFixture(t *testing.T, account []byte) (string, []byte) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "workspace.zip")
	sfoBytes := buildAccountSFO(t, account)
	writeTestZip(t, path, []testZipEntry{
		{name: "leaf/sce_sys/param.sfo", content: sfoBytes},
		{name: "leaf/memory.dat", content: []byte("submitted game bytes")},
		{name: "leaf/ASAV_STORY", content: []byte("ASAV submitted")},
	})
	return path, sfoBytes
}

func TestVerifyUploadRoundTripAccepts(t *testing.T) {
	accountBytes := testAccountBytes(t, testAccountAHex)
	sfoA := buildAccountSFO(t, accountBytes)
	reversed := buildAccountSFO(t, testAccountBytes(t, testAccountAReversedHex))
	workspace, _ := verifyWorkspaceFixture(t, accountBytes)

	tests := []struct {
		name    string
		entries []testZipEntry
	}{
		{
			name: "transformed game files with matching account",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: sfoA},
				{name: "leaf/memory.dat", content: []byte("completely different game bytes")},
				{name: "leaf/ASAV_STORY", content: []byte("ASAV transformed")},
			},
		},
		{
			name: "reversed account bytes",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: reversed},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "no param.sfo in returned archive",
			entries: []testZipEntry{
				{name: "leaf/memory.dat", content: []byte("transformed")},
			},
		},
		{
			name: "param.sfo found by basename",
			entries: []testZipEntry{
				{name: "param.sfo", content: sfoA},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "param.sfo under console root",
			entries: []testZipEntry{
				{name: "console-root/sce_sys/param.sfo", content: sfoA},
				{name: "console-root/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "param.sfo uppercase path",
			entries: []testZipEntry{
				{name: "leaf/SCE_SYS/PARAM.SFO", content: sfoA},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "leaf path preferred over extra param.sfo",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: sfoA},
				{name: "extra/sce_sys/param.sfo", content: buildAccountSFO(t, testAccountBytes(t, testAccountBHex))},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			returned := filepath.Join(t.TempDir(), "returned.zip")
			writeTestZip(t, returned, test.entries)
			if err := VerifyUploadRoundTrip(workspace, returned, "leaf"); err != nil {
				t.Fatalf("VerifyUploadRoundTrip() error = %v", err)
			}
		})
	}
}

func TestVerifyUploadRoundTripLightweightWorkspaceCases(t *testing.T) {
	accountA := testAccountBytes(t, testAccountAHex)
	sfoA := buildAccountSFO(t, accountA)
	sfoB := buildAccountSFO(t, testAccountBytes(t, testAccountBHex))

	writeZip := func(t *testing.T, entries []testZipEntry) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "archive.zip")
		writeTestZip(t, path, entries)
		return path
	}

	t.Run("workspace root differs from leaf", func(t *testing.T) {
		workspace := writeZip(t, []testZipEntry{
			{name: "custom-root/sce_sys/param.sfo", content: sfoA},
			{name: "custom-root/memory.dat", content: []byte("submitted")},
		})
		returned := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: sfoA},
			{name: "leaf/memory.dat", content: []byte("returned")},
		})
		if err := VerifyUploadRoundTrip(workspace, returned, "leaf"); err != nil {
			t.Fatalf("VerifyUploadRoundTrip() error = %v", err)
		}
	})

	t.Run("workspace has no param.sfo", func(t *testing.T) {
		workspace := writeZip(t, []testZipEntry{
			{name: "leaf/memory.dat", content: []byte("submitted")},
		})
		returned := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: sfoB},
			{name: "leaf/memory.dat", content: []byte("returned")},
		})
		if err := VerifyUploadRoundTrip(workspace, returned, "leaf"); err != nil {
			t.Fatalf("VerifyUploadRoundTrip() without submitted account error = %v", err)
		}
	})

	t.Run("workspace sfo has no account", func(t *testing.T) {
		workspace := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: buildAccountSFO(t, nil)},
			{name: "leaf/memory.dat", content: []byte("submitted")},
		})
		returned := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: sfoB},
			{name: "leaf/memory.dat", content: []byte("returned")},
		})
		if err := VerifyUploadRoundTrip(workspace, returned, "leaf"); err != nil {
			t.Fatalf("VerifyUploadRoundTrip() without submitted account error = %v", err)
		}
	})

	t.Run("workspace sfo is malformed", func(t *testing.T) {
		workspace := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: []byte("garbage")},
			{name: "leaf/memory.dat", content: []byte("submitted")},
		})
		returned := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: sfoB},
			{name: "leaf/memory.dat", content: []byte("returned")},
		})
		if err := VerifyUploadRoundTrip(workspace, returned, "leaf"); err != nil {
			t.Fatalf("VerifyUploadRoundTrip() with malformed workspace sfo error = %v", err)
		}
	})

	t.Run("empty leaf still finds sfo by suffix", func(t *testing.T) {
		workspace := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: sfoA},
			{name: "leaf/memory.dat", content: []byte("submitted")},
		})
		returned := writeZip(t, []testZipEntry{
			{name: "leaf/sce_sys/param.sfo", content: sfoA},
			{name: "leaf/memory.dat", content: []byte("returned")},
		})
		if err := VerifyUploadRoundTrip(workspace, returned, ""); err != nil {
			t.Fatalf("VerifyUploadRoundTrip() with empty leaf error = %v", err)
		}
	})
}

func TestVerifyUploadRoundTripRejects(t *testing.T) {
	accountA := testAccountBytes(t, testAccountAHex)
	sfoA := buildAccountSFO(t, accountA)
	sfoB := buildAccountSFO(t, testAccountBytes(t, testAccountBHex))
	workspace, _ := verifyWorkspaceFixture(t, accountA)

	returnedTests := []struct {
		name    string
		entries []testZipEntry
	}{
		{
			name: "different account",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: sfoB},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "malformed returned sfo",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: []byte("garbage")},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "returned sfo missing account",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: buildAccountSFO(t, nil)},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{
			name: "returned sfo all-zero account",
			entries: []testZipEntry{
				{name: "leaf/sce_sys/param.sfo", content: buildAccountSFO(t, make([]byte, 8))},
				{name: "leaf/memory.dat", content: []byte("x")},
			},
		},
		{name: "empty returned archive", entries: nil},
		{
			name:    "returned only directories",
			entries: []testZipEntry{{name: "leaf/", dir: true}},
		},
		{name: "returned traversal", entries: []testZipEntry{{name: "../evil.txt", content: []byte("x")}}},
		{name: "returned absolute path", entries: []testZipEntry{{name: "/abs.txt", content: []byte("x")}}},
		{name: "returned backslash path", entries: []testZipEntry{{name: `leaf\evil.txt`, content: []byte("x")}}},
		{name: "returned colon path", entries: []testZipEntry{{name: "C:/evil.txt", content: []byte("x")}}},
		{
			name:    "returned symlink",
			entries: []testZipEntry{{name: "leaf/link", symlink: true, content: []byte("../target")}},
		},
		{
			name: "returned duplicate case",
			entries: []testZipEntry{
				{name: "leaf/X", content: []byte("1")},
				{name: "leaf/x", content: []byte("2")},
			},
		},
		{
			name: "returned ambiguous sfo roots",
			entries: []testZipEntry{
				{name: "root1/sce_sys/param.sfo", content: sfoA},
				{name: "root2/sce_sys/param.sfo", content: sfoA},
				{name: "root1/x", content: []byte("x")},
			},
		},
		{
			name: "returned ambiguous basename sfo",
			entries: []testZipEntry{
				{name: "param.sfo", content: sfoA},
				{name: "other/param.sfo", content: sfoA},
				{name: "leaf/x", content: []byte("x")},
			},
		},
	}
	for _, test := range returnedTests {
		t.Run("returned/"+test.name, func(t *testing.T) {
			returned := filepath.Join(t.TempDir(), "returned.zip")
			writeTestZip(t, returned, test.entries)
			if err := VerifyUploadRoundTrip(workspace, returned, "leaf"); err == nil {
				t.Fatal("VerifyUploadRoundTrip() error = nil, want error")
			}
		})
	}

	workspaceTests := []struct {
		name    string
		entries []testZipEntry
	}{
		{name: "workspace traversal", entries: []testZipEntry{
			{name: "../evil.txt", content: []byte("x")},
			{name: "leaf/memory.dat", content: []byte("x")},
		}},
		{name: "workspace symlink", entries: []testZipEntry{
			{name: "leaf/link", symlink: true, content: []byte("../target")},
			{name: "leaf/memory.dat", content: []byte("x")},
		}},
		{name: "workspace ambiguous sfo", entries: []testZipEntry{
			{name: "root1/sce_sys/param.sfo", content: sfoA},
			{name: "root2/sce_sys/param.sfo", content: sfoA},
			{name: "root1/x", content: []byte("x")},
		}},
	}
	for _, test := range workspaceTests {
		t.Run("workspace/"+test.name, func(t *testing.T) {
			root := t.TempDir()
			badWorkspace := filepath.Join(root, "workspace.zip")
			writeTestZip(t, badWorkspace, test.entries)
			returned := filepath.Join(root, "returned.zip")
			writeTestZip(t, returned, []testZipEntry{
				{name: "leaf/memory.dat", content: []byte("returned")},
			})
			if err := VerifyUploadRoundTrip(badWorkspace, returned, "leaf"); err == nil {
				t.Fatal("VerifyUploadRoundTrip() error = nil, want error")
			}
		})
	}
}

func TestAccountHelpers(t *testing.T) {
	if got := reverseAccount(testAccountAHex); got != testAccountAReversedHex {
		t.Fatalf("reverseAccount(%s) = %q, want %q", testAccountAHex, got, testAccountAReversedHex)
	}
	if got := reverseAccount("not-hex"); got != "" {
		t.Fatalf("reverseAccount(invalid) = %q, want empty", got)
	}
	if got := reverseAccount("0102"); got != "" {
		t.Fatalf("reverseAccount(short) = %q, want empty", got)
	}
	if !accountsMatch(testAccountAHex, testAccountAHex) {
		t.Fatal("accountsMatch(raw, raw) = false")
	}
	if !accountsMatch(testAccountAHex, testAccountAReversedHex) {
		t.Fatal("accountsMatch(raw, reversed) = false")
	}
	if !accountsMatch(testAccountAReversedHex, testAccountAHex) {
		t.Fatal("accountsMatch(reversed, raw) = false")
	}
	if accountsMatch(testAccountAHex, testAccountBHex) {
		t.Fatal("accountsMatch(different) = true")
	}
	if accountsMatch("", testAccountAHex) || accountsMatch(testAccountAHex, "") {
		t.Fatal("accountsMatch with empty account = true")
	}
}
