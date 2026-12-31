package sfo

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type testSFOField struct {
	key      string
	format   uint16
	value    []byte
	capacity int // allocated data bytes; defaults to len(value) when smaller
}

// buildTestSFO synthesises a valid param.sfo image without external fixtures.
// Keys are laid out in order in the key table and values in order in the data
// table; capacity reserves extra zero bytes for max-length coverage.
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
	maxLengths := make([]int, len(fields))
	data := make([]byte, 0)
	for i, field := range fields {
		dataOffsets[i] = len(data)
		capacity := field.capacity
		if capacity < len(field.value) {
			capacity = len(field.value)
		}
		slot := make([]byte, capacity)
		copy(slot, field.value)
		data = append(data, slot...)
		maxLengths[i] = capacity
	}

	raw := make([]byte, dataTable+len(data))
	binary.LittleEndian.PutUint32(raw[0:4], sfoMagic)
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
		binary.LittleEndian.PutUint32(raw[entry+8:entry+12], uint32(maxLengths[i]))
		binary.LittleEndian.PutUint32(raw[entry+12:entry+16], uint32(dataOffsets[i]))
	}
	copy(raw[dataTable:], data)
	return raw
}

func cloneBytes(raw []byte) []byte {
	return append([]byte(nil), raw...)
}

func sampleTestFields() []testSFOField {
	return []testSFOField{
		{key: "TITLE", format: 0x0204, value: []byte("Raw Test Save")},
		{key: "TITLE_ID", format: 0x0204, value: []byte("ppsa01547")},
		{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("SAVEDATA0000")},
		{key: "ACCOUNT_ID", format: 0x0004, value: []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}},
		{key: "SAVEDATA_BLOCKS", format: 0x0404, value: []byte{0x2a, 0x00, 0x00, 0x00}},
		{key: "DESCRIPTION", format: 0x0204, value: []byte("Padded\x00\x00")},
		{key: "SPACED", format: 0x0204, value: []byte("  Spaced Title  \x00")},
		{key: "EMPTY", format: 0x0204, value: nil},
		{key: "BINARY_PAD", format: 0x0004, value: []byte{0xaa, 0x00}, capacity: 8},
	}
}

func TestParseValidSFO(t *testing.T) {
	raw := buildTestSFO(t, sampleTestFields())
	file, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(file.Fields) != len(sampleTestFields()) {
		t.Fatalf("Fields length = %d, want %d", len(file.Fields), len(sampleTestFields()))
	}

	title := file.Fields["TITLE"]
	if title.Format != 0x0204 || title.Length != 13 || title.MaxLength != 13 {
		t.Fatalf("TITLE field metadata = %+v", title)
	}
	if string(title.Value) != "Raw Test Save" {
		t.Fatalf("TITLE value = %q", title.Value)
	}

	// UTF-8 values lose trailing NUL padding, but Length keeps the declared size.
	description := file.Fields["DESCRIPTION"]
	if description.Length != 8 || description.MaxLength != 8 {
		t.Fatalf("DESCRIPTION length metadata = %+v", description)
	}
	if string(description.Value) != "Padded" {
		t.Fatalf("DESCRIPTION value = %q, want %q", description.Value, "Padded")
	}

	// Binary values keep trailing NULs, even when the allocated capacity is larger.
	binaryPad := file.Fields["BINARY_PAD"]
	if binaryPad.Length != 2 || binaryPad.MaxLength != 8 {
		t.Fatalf("BINARY_PAD length metadata = %+v", binaryPad)
	}
	if !bytes.Equal(binaryPad.Value, []byte{0xaa, 0x00}) {
		t.Fatalf("BINARY_PAD value = %x", binaryPad.Value)
	}

	// Integer-format fields are exposed as raw bytes.
	blocks := file.Fields["SAVEDATA_BLOCKS"]
	if blocks.Format != 0x0404 || !bytes.Equal(blocks.Value, []byte{0x2a, 0x00, 0x00, 0x00}) {
		t.Fatalf("SAVEDATA_BLOCKS = %+v", blocks)
	}

	account := file.Fields["ACCOUNT_ID"]
	if account.Format != 0x0004 || !bytes.Equal(account.Value, []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("ACCOUNT_ID = %+v", account)
	}
}

func TestParseToleratesTrailingBytesAndEmptyTable(t *testing.T) {
	base := buildTestSFO(t, sampleTestFields())
	raw := append(cloneBytes(base), []byte("trailing data after the data table")...)
	file, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse() with trailing bytes error = %v", err)
	}
	if file.Title() != "Raw Test Save" {
		t.Fatalf("Title() = %q", file.Title())
	}

	// A header-only SFO with zero entries is structurally valid.
	empty := buildTestSFO(t, nil)
	emptyFile, err := Parse(empty)
	if err != nil {
		t.Fatalf("Parse() empty table error = %v", err)
	}
	if len(emptyFile.Fields) != 0 {
		t.Fatalf("empty Fields = %#v", emptyFile.Fields)
	}
	if emptyFile.Title() != "" || emptyFile.TitleID() != "" || emptyFile.AccountID() != "" {
		t.Fatalf("empty File methods returned values: %q %q %q", emptyFile.Title(), emptyFile.TitleID(), emptyFile.AccountID())
	}

	// The 1 MiB file limit boundary is inclusive for ReadFile.
	large := append(cloneBytes(base), make([]byte, maxFileSize-len(base))...)
	if len(large) != maxFileSize {
		t.Fatalf("test setup: large len = %d, want %d", len(large), maxFileSize)
	}
	path := filepath.Join(t.TempDir(), "param.sfo")
	if err := os.WriteFile(path, large, 0o600); err != nil {
		t.Fatal(err)
	}
	fromDisk, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() at the size limit error = %v", err)
	}
	if fromDisk.Title() != "Raw Test Save" {
		t.Fatalf("ReadFile() Title() = %q", fromDisk.Title())
	}
}

func TestParseRejectsMalformedSFO(t *testing.T) {
	valid := buildTestSFO(t, sampleTestFields())

	firstEntry := func(raw []byte) int { return 20 }
	tests := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{
			name:   "empty input",
			mutate: func([]byte) []byte { return nil },
		},
		{
			name:   "shorter than header",
			mutate: func(raw []byte) []byte { return raw[:19] },
		},
		{
			name:   "bad magic",
			mutate: func(raw []byte) []byte { raw[0] ^= 0xff; return raw },
		},
		{
			name: "index table beyond file",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint32(raw[16:20], uint32(len(sampleTestFields())+1))
				return raw
			},
		},
		{
			name: "huge entry count",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint32(raw[16:20], 0xffffffff)
				return raw
			},
		},
		{
			name: "key table inside index table",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint32(raw[8:12], 20)
				return raw
			},
		},
		{
			name: "key table beyond file",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint32(raw[8:12], uint32(len(raw)+1))
				return raw
			},
		},
		{
			name: "data table before key table",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint32(raw[12:16], 20)
				return raw
			},
		},
		{
			name: "data table beyond file",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint32(raw[12:16], uint32(len(raw)+1))
				return raw
			},
		},
		{
			name: "field key offset out of bounds",
			mutate: func(raw []byte) []byte {
				binary.LittleEndian.PutUint16(raw[firstEntry(raw):firstEntry(raw)+2], 0xffff)
				return raw
			},
		},
		{
			name: "field key has no NUL terminator",
			mutate: func(raw []byte) []byte {
				keyTable := int(binary.LittleEndian.Uint32(raw[8:12]))
				lastEntry := 20 + 16*(len(sampleTestFields())-1)
				keyStart := keyTable + int(binary.LittleEndian.Uint16(raw[lastEntry:lastEntry+2]))
				// Replace the last key's NUL (the final byte before the data
				// table) so that key has no terminator before the data table.
				raw[keyStart+len("BINARY_PAD")] = 'X'
				return raw
			},
		},
		{
			name: "field length exceeds max length",
			mutate: func(raw []byte) []byte {
				at := firstEntry(raw)
				binary.LittleEndian.PutUint32(raw[at+8:at+12], 1)
				return raw
			},
		},
		{
			name: "field data offset out of bounds",
			mutate: func(raw []byte) []byte {
				at := firstEntry(raw)
				binary.LittleEndian.PutUint32(raw[at+12:at+16], uint32(len(raw)))
				return raw
			},
		},
		{
			name: "field max length out of bounds",
			mutate: func(raw []byte) []byte {
				at := firstEntry(raw)
				binary.LittleEndian.PutUint32(raw[at+8:at+12], 0x7fffffff)
				return raw
			},
		},
		{
			name: "field length overflows int32",
			mutate: func(raw []byte) []byte {
				at := firstEntry(raw)
				binary.LittleEndian.PutUint32(raw[at+4:at+8], 0x80000000)
				binary.LittleEndian.PutUint32(raw[at+8:at+12], 0x80000000)
				return raw
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := test.mutate(cloneBytes(valid))
			if _, err := Parse(raw); err == nil {
				t.Fatalf("Parse() error = nil, want error")
			}
		})
	}
}

func TestParseRejectsDuplicateAndEmptyKeys(t *testing.T) {
	duplicate := buildTestSFO(t, []testSFOField{
		{key: "TITLE", format: 0x0204, value: []byte("First")},
		{key: "TITLE", format: 0x0204, value: []byte("Second")},
	})
	if _, err := Parse(duplicate); err == nil {
		t.Fatal("Parse() duplicate keys error = nil, want error")
	}

	emptyKey := buildTestSFO(t, []testSFOField{
		{key: "", format: 0x0204, value: []byte("value")},
	})
	if _, err := Parse(emptyKey); err == nil {
		t.Fatal("Parse() empty key error = nil, want error")
	}
}

func TestFileBytesAndString(t *testing.T) {
	file, err := Parse(buildTestSFO(t, sampleTestFields()))
	if err != nil {
		t.Fatal(err)
	}

	titleBytes := file.Bytes("TITLE")
	if string(titleBytes) != "Raw Test Save" {
		t.Fatalf("Bytes(TITLE) = %q", titleBytes)
	}
	titleBytes[0] = 'X'
	if got := file.String("TITLE"); got != "Raw Test Save" {
		t.Fatalf("Bytes() did not return a copy: String(TITLE) = %q", got)
	}
	if file.Bytes("MISSING") != nil {
		t.Fatalf("Bytes(MISSING) = %v, want nil", file.Bytes("MISSING"))
	}
	if got := file.Bytes("EMPTY"); got == nil || len(got) != 0 {
		t.Fatalf("Bytes(EMPTY) = %#v, want non-nil empty slice", got)
	}
	if got := file.String("MISSING"); got != "" {
		t.Fatalf("String(MISSING) = %q, want empty", got)
	}
	if got := file.String("DESCRIPTION"); got != "Padded" {
		t.Fatalf("String(DESCRIPTION) = %q, want Padded", got)
	}
	if got := file.String("SPACED"); got != "Spaced Title" {
		t.Fatalf("String(SPACED) = %q, want Spaced Title", got)
	}
	if !bytes.Equal(file.Bytes("ACCOUNT_ID"), []byte{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("Bytes(ACCOUNT_ID) = %x", file.Bytes("ACCOUNT_ID"))
	}
}

func TestFileTitleAndTitleID(t *testing.T) {
	file, err := Parse(buildTestSFO(t, sampleTestFields()))
	if err != nil {
		t.Fatal(err)
	}
	if got := file.Title(); got != "Raw Test Save" {
		t.Fatalf("Title() = %q", got)
	}
	if got := file.TitleID(); got != "PPSA01547" {
		t.Fatalf("TitleID() = %q, want PPSA01547", got)
	}

	tests := []struct {
		name    string
		fields  []testSFOField
		want    string
		wantErr bool
	}{
		{
			name: "fallback to title-id token in savedata directory",
			fields: []testSFOField{
				{key: "TITLE", format: 0x0204, value: []byte("Game")},
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("sdimg_CUSA12345")},
			},
			want: "CUSA12345",
		},
		{
			name: "fallback accepts bare title-id directory",
			fields: []testSFOField{
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("cusa12345")},
			},
			want: "CUSA12345",
		},
		{
			name: "opaque savedata directory has no title id",
			fields: []testSFOField{
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("SAVEDATA0000")},
			},
			want: "",
		},
		{
			name: "fallback accepts glued savedata prefix",
			fields: []testSFOField{
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("SAVEDATACUSA12345")},
			},
			want: "CUSA12345",
		},
		{
			name: "fallback accepts glued sdimg prefix",
			fields: []testSFOField{
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("sdimgPPSA00002")},
			},
			want: "PPSA00002",
		},
		{
			name: "glued savedata opaque name has no title id",
			fields: []testSFOField{
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("SAVEDATA12345")},
			},
			want: "",
		},
		{
			name: "title id field wins over directory token",
			fields: []testSFOField{
				{key: "TITLE_ID", format: 0x0204, value: []byte(" ppsa01547 ")},
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("CUSA12345")},
			},
			want: "PPSA01547",
		},
		{
			name: "blank title id falls back",
			fields: []testSFOField{
				{key: "TITLE_ID", format: 0x0204, value: []byte(" \x00\x00")},
				{key: "SAVEDATA_DIRECTORY", format: 0x0204, value: []byte("PPSA00001")},
			},
			want: "PPSA00001",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := Parse(buildTestSFO(t, test.fields))
			if test.wantErr {
				if err == nil {
					t.Fatalf("Parse() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if got := parsed.TitleID(); got != test.want {
				t.Fatalf("TitleID() = %q, want %q", got, test.want)
			}
		})
	}

	// A missing TITLE field yields "", not another field's value.
	noTitle, err := Parse(buildTestSFO(t, []testSFOField{
		{key: "TITLE_ID", format: 0x0204, value: []byte("PPSA01547")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := noTitle.Title(); got != "" {
		t.Fatalf("Title() without TITLE = %q, want empty", got)
	}
}

func TestFileProgress(t *testing.T) {
	parsed, err := Parse(buildTestSFO(t, []testSFOField{
		{key: "SUBTITLE", format: 0x0204, value: []byte("(自动保存) 路的尽头")},
		{key: "DETAIL", format: 0x0204, value: []byte("不应覆盖副标题")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Progress(); got != "(自动保存) 路的尽头" {
		t.Fatalf("Progress() = %q", got)
	}
	fallback, err := Parse(buildTestSFO(t, []testSFOField{
		{key: "DETAIL", format: 0x0204, value: []byte("序幕")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := fallback.Progress(); got != "序幕" {
		t.Fatalf("Progress() fallback = %q", got)
	}
	bad, err := Parse(buildTestSFO(t, []testSFOField{
		{key: "SUBTITLE", format: 0x0204, value: []byte("坏\n进度")},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := bad.Progress(); got != "" {
		t.Fatalf("Progress() accepted control text %q", got)
	}
}

func TestFileAccountID(t *testing.T) {
	tests := []struct {
		name   string
		fields []testSFOField
		want   string
	}{
		{
			name: "raw eight bytes",
			fields: []testSFOField{
				{key: "ACCOUNT_ID", format: 0x0004, value: []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}},
			},
			want: "0102030405060708",
		},
		{
			name: "trailing zero byte is significant",
			fields: []testSFOField{
				{key: "ACCOUNT_ID", format: 0x0004, value: []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x00}},
			},
			want: "0102030405060700",
		},
		{
			name: "raw bytes preserved even when labelled utf8",
			fields: []testSFOField{
				{key: "ACCOUNT_ID", format: 0x0204, value: []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x00}},
			},
			want: "0102030405060700",
		},
		{
			name: "all zero placeholder",
			fields: []testSFOField{
				{key: "ACCOUNT_ID", format: 0x0004, value: make([]byte, 8)},
			},
			want: "",
		},
		{
			name: "wrong length seven",
			fields: []testSFOField{
				{key: "ACCOUNT_ID", format: 0x0004, value: []byte{1, 2, 3, 4, 5, 6, 7}},
			},
			want: "",
		},
		{
			name: "wrong length nine",
			fields: []testSFOField{
				{key: "ACCOUNT_ID", format: 0x0004, value: []byte{1, 2, 3, 4, 5, 6, 7, 8, 9}},
			},
			want: "",
		},
		{
			name:   "missing",
			fields: []testSFOField{{key: "TITLE", format: 0x0204, value: []byte("No Account")}},
			want:   "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := Parse(buildTestSFO(t, test.fields))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if got := parsed.AccountID(); got != test.want {
				t.Fatalf("AccountID() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestNilFileMethods(t *testing.T) {
	var file *File
	if got := file.Bytes("TITLE"); got != nil {
		t.Fatalf("nil Bytes() = %v", got)
	}
	if got := file.String("TITLE"); got != "" {
		t.Fatalf("nil String() = %q", got)
	}
	if got := file.Title(); got != "" {
		t.Fatalf("nil Title() = %q", got)
	}
	if got := file.TitleID(); got != "" {
		t.Fatalf("nil TitleID() = %q", got)
	}
	if got := file.AccountID(); got != "" {
		t.Fatalf("nil AccountID() = %q", got)
	}
}

func TestReadFileErrors(t *testing.T) {
	dir := t.TempDir()

	if _, err := ReadFile(filepath.Join(dir, "missing.sfo")); err == nil {
		t.Fatal("ReadFile() missing file error = nil, want error")
	}
	if _, err := ReadFile(dir); err == nil {
		t.Fatal("ReadFile() directory error = nil, want error")
	}
	if _, err := ReadFile(""); err == nil {
		t.Fatal("ReadFile() empty path error = nil, want error")
	}

	oversized := filepath.Join(dir, "oversized.sfo")
	if err := os.WriteFile(oversized, make([]byte, maxFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(oversized); err == nil {
		t.Fatal("ReadFile() oversized file error = nil, want error")
	}

	validPath := filepath.Join(dir, "valid.sfo")
	if err := os.WriteFile(validPath, buildTestSFO(t, sampleTestFields()), 0o600); err != nil {
		t.Fatal(err)
	}
	parser, err := ReadFile(validPath)
	if err != nil {
		t.Fatalf("ReadFile() valid file error = %v", err)
	}
	if parser.Title() != "Raw Test Save" || parser.AccountID() != "0102030405060708" {
		t.Fatalf("ReadFile() parsed title/account = %q / %q", parser.Title(), parser.AccountID())
	}
}
