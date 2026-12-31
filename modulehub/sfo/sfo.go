// Package sfo parses PlayStation 5 param.sfo metadata files.
//
// A param.sfo file is a little-endian PSF container: a 20-byte header, a
// table of 16-byte entry descriptors, a NUL-terminated key table and a data
// table. Parse is deliberately game-agnostic: it validates the container
// structure and exposes every field without interpreting game-specific keys.
//
// Layout (all integers little-endian):
//
//	header (20 bytes):
//	  0x00 magic            uint32  0x46535000 ("\x00PSF")
//	  0x04 version          uint32
//	  0x08 key table offset uint32  offset of the key table in the file
//	  0x0c data table offset uint32 offset of the data table in the file
//	  0x10 entry count      uint32
//	index entry (16 bytes each, directly after the header):
//	  0x00 key offset       uint16  relative to the key table
//	  0x02 format           uint16  PSF format code (0x0204 UTF-8 string,
//	                                0x0404 uint32, 0x0004 binary)
//	  0x04 length           uint32  used byte count of the value
//	  0x08 max length       uint32  allocated byte count of the value
//	  0x0c data offset      uint32  relative to the data table
package sfo

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	sfoMagic      = 0x46535000
	sfoHeaderSize = 20
	sfoEntrySize  = 16

	// maxFileSize is the largest param.sfo file ReadFile will read.
	maxFileSize = 1 << 20

	// formatUTF8 is the PSF format code for a UTF-8 string.
	formatUTF8 = 0x0204

	maxInt32 = 1<<31 - 1
)

// titleIDTokenPattern matches a PlayStation title ID such as PPSA01547 or
// CUSA12345. It is only used to salvage a title ID from SAVEDATA_DIRECTORY
// when TITLE_ID is absent.
var titleIDTokenPattern = regexp.MustCompile(`^[A-Za-z]{4}[0-9]{5}$`)

// Field is one param.sfo entry.
//
// Format is the raw format code from the index entry. Length and MaxLength
// are the byte counts declared in the index entry. Value holds the field
// bytes: for a UTF-8 string field (format 0x0204) trailing NUL padding has
// been removed, so len(Value) can be smaller than Length; for every other
// format Value is an exact copy of the declared Length bytes. ACCOUNT_ID is
// always preserved byte-for-byte because it is a raw 8-byte binary value even
// if a writer labels it as a string.
type Field struct {
	Format    uint16
	Length    int32
	MaxLength int32
	Value     []byte
}

// File is a parsed param.sfo container.
//
// Fields is keyed by the exact key stored in the key table (normally
// upper-case, for example "TITLE", "TITLE_ID" or "ACCOUNT_ID"). Key lookups in
// this package are case-sensitive, matching the PSF key table.
type File struct {
	Fields map[string]Field
}

// Parse parses a complete param.sfo image held in raw.
//
// The parser validates the header, index table, key table and data table
// bounds, rejects duplicate or empty keys and values that exceed their
// declared capacity, and tolerates bytes after the structures it uses (as
// well as alignment padding between tables). It does not validate the PSF
// version field because revisions in the wild vary.
//
// UTF-8 string values (format 0x0204) have trailing NUL padding removed in
// Field.Value; all other values are stored verbatim. Length always records
// the declared byte count from the index entry.
func Parse(raw []byte) (*File, error) {
	total := uint64(len(raw))
	if total < sfoHeaderSize {
		return nil, fmt.Errorf("param.sfo 文件过短：%d 字节", len(raw))
	}
	if magic := binary.LittleEndian.Uint32(raw[0:4]); magic != sfoMagic {
		return nil, fmt.Errorf("param.sfo 标识无效：0x%08x", magic)
	}

	keyTable := uint64(binary.LittleEndian.Uint32(raw[8:12]))
	dataTable := uint64(binary.LittleEndian.Uint32(raw[12:16]))
	count := uint64(binary.LittleEndian.Uint32(raw[16:20]))

	indexEnd := uint64(sfoHeaderSize) + count*uint64(sfoEntrySize)
	if indexEnd > total {
		return nil, fmt.Errorf("param.sfo 索引表越界：条目数 %d", count)
	}
	if keyTable < indexEnd || keyTable > total {
		return nil, fmt.Errorf("param.sfo 键表偏移无效：%d", keyTable)
	}
	if dataTable < keyTable || dataTable > total {
		return nil, fmt.Errorf("param.sfo 数据表偏移无效：%d", dataTable)
	}

	// Overlapping offsets must not amplify an untrusted SFO into large allocations.
	remaining := total
	fields := make(map[string]Field, int(count))
	for i := uint64(0); i < count; i++ {
		at := uint64(sfoHeaderSize) + i*uint64(sfoEntrySize)
		keyOffset := uint64(binary.LittleEndian.Uint16(raw[at : at+2]))
		format := binary.LittleEndian.Uint16(raw[at+2 : at+4])
		length := uint64(binary.LittleEndian.Uint32(raw[at+4 : at+8]))
		maxLength := uint64(binary.LittleEndian.Uint32(raw[at+8 : at+12]))
		dataOffset := uint64(binary.LittleEndian.Uint32(raw[at+12 : at+16]))

		nameStart := keyTable + keyOffset
		if nameStart < keyTable || nameStart >= dataTable {
			return nil, fmt.Errorf("param.sfo 字段名偏移越界：条目 %d", i)
		}
		end := bytes.IndexByte(raw[nameStart:dataTable], 0)
		if end < 0 {
			return nil, fmt.Errorf("param.sfo 字段名没有 NUL 终止符：条目 %d", i)
		}
		nameBytes := raw[nameStart : nameStart+uint64(end)]
		if len(nameBytes) == 0 {
			return nil, fmt.Errorf("param.sfo 字段名为空：条目 %d", i)
		}
		cost := uint64(len(nameBytes)) + length
		if cost > remaining {
			return nil, fmt.Errorf("param.sfo 字段总长度超出文件大小")
		}
		remaining -= cost
		name := string(nameBytes)
		if _, duplicate := fields[name]; duplicate {
			return nil, fmt.Errorf("param.sfo 字段重复：%s", name)
		}

		if length > maxLength {
			return nil, fmt.Errorf("param.sfo 字段 %q 的长度 %d 超过最大长度 %d", name, length, maxLength)
		}
		if length > maxInt32 || maxLength > maxInt32 {
			return nil, fmt.Errorf("param.sfo 字段 %q 过大", name)
		}
		if dataOffset > total-dataTable {
			return nil, fmt.Errorf("param.sfo 字段 %q 的数据偏移越界", name)
		}
		start := dataTable + dataOffset
		if maxLength > total-start {
			return nil, fmt.Errorf("param.sfo 字段 %q 的数据越界", name)
		}

		value := make([]byte, int(length))
		copy(value, raw[start:start+length])
		// ACCOUNT_ID is a raw 8-byte binary value; keep it verbatim even when
		// an unusual writer declares the UTF-8 string format for it.
		if format == formatUTF8 && name != "ACCOUNT_ID" {
			value = bytes.TrimRight(value, "\x00")
		}
		fields[name] = Field{
			Format:    format,
			Length:    int32(length),
			MaxLength: int32(maxLength),
			Value:     value,
		}
	}
	return &File{Fields: fields}, nil
}

// ReadFile reads and parses a param.sfo file from disk. Files larger than
// 1 MiB are rejected before parsing.
func ReadFile(path string) (*File, error) {
	if path == "" {
		return nil, fmt.Errorf("param.sfo 路径为空")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("无法读取 param.sfo：%w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("无法读取 param.sfo：%w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("param.sfo 不是普通文件：%s", path)
	}
	if info.Size() > maxFileSize {
		return nil, fmt.Errorf("param.sfo 文件过大：%d 字节（上限 %d 字节）", info.Size(), maxFileSize)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("无法读取 param.sfo：%w", err)
	}
	if len(raw) > maxFileSize {
		return nil, fmt.Errorf("param.sfo 文件过大（上限 %d 字节）", maxFileSize)
	}
	return Parse(raw)
}

// Bytes returns a copy of the field's value bytes, or nil when key is absent.
// A present field with an empty value yields a non-nil empty slice. The copy
// is owned by the caller and may be modified freely.
func (f *File) Bytes(key string) []byte {
	if f == nil {
		return nil
	}
	field, ok := f.Fields[key]
	if !ok {
		return nil
	}
	value := make([]byte, len(field.Value))
	copy(value, field.Value)
	return value
}

// String returns the field's value decoded as text with leading/trailing NULs
// and surrounding whitespace removed. It returns "" when key is absent. The
// method does not interpret numeric formats or hex-encode binary fields; use
// Bytes or AccountID for those.
func (f *File) String(key string) string {
	if f == nil {
		return ""
	}
	field, ok := f.Fields[key]
	if !ok {
		return ""
	}
	return strings.TrimFunc(string(field.Value), func(r rune) bool {
		return r == 0 || unicode.IsSpace(r)
	})
}

// TitleID returns the upper-cased TITLE_ID value (for example "PPSA01547").
//
// If TITLE_ID is missing or empty, TitleID scans SAVEDATA_DIRECTORY for a
// PlayStation title-ID-shaped token (four ASCII letters followed by five
// digits, for example "CUSA12345" inside "sdimg_CUSA12345" or "SAVEDATACUSA12345")
// and returns it in upper case. Opaque directory names such as "SAVEDATA0000"
// do not yield a title ID, in which case TitleID returns "".
func (f *File) TitleID() string {
	if f == nil {
		return ""
	}
	if titleID := strings.ToUpper(strings.TrimSpace(f.String("TITLE_ID"))); titleID != "" {
		return titleID
	}
	return titleIDFromDirectory(f.String("SAVEDATA_DIRECTORY"))
}

// Title returns the TITLE field as text, with NUL padding and surrounding
// whitespace removed. It returns "" when TITLE is absent and does not fall
// back to other fields.
func (f *File) Title() string {
	if f == nil {
		return ""
	}
	return f.String("TITLE")
}

// Progress returns the save's in-game progress text. SUBTITLE is the usual
// field, for example "(自动保存) 路的尽头". DETAIL is used only when SUBTITLE
// is empty. Control characters, invalid UTF-8 and values longer than 120
// runes are rejected so a damaged param.sfo cannot inject display text.
func (f *File) Progress() string {
	if f == nil {
		return ""
	}
	if text := progressText(f.String("SUBTITLE")); text != "" {
		return text
	}
	return progressText(f.String("DETAIL"))
}

func progressText(value string) string {
	if value == "" || !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	if utf8.RuneCountInString(value) > 120 {
		return ""
	}
	return value
}

// AccountID returns the raw 8-byte ACCOUNT_ID rendered as 16 lower-case hex
// characters. It returns "" when ACCOUNT_ID is missing, is not exactly 8
// bytes long, or is the all-zero placeholder.
//
// The bytes are hex-encoded in file order. Console metadata may store the same
// 8 bytes in the opposite order, so callers comparing against metadata.db
// should also consider the byte-reversed value.
func (f *File) AccountID() string {
	if f == nil {
		return ""
	}
	raw := f.Bytes("ACCOUNT_ID")
	if len(raw) != 8 {
		return ""
	}
	allZero := true
	for _, b := range raw {
		if b != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		return ""
	}
	return hex.EncodeToString(raw)
}

// titleIDFromDirectory extracts a PlayStation title-ID-shaped token from a
// SAVEDATA_DIRECTORY value. Tokens are split on non-alphanumeric runes, so
// wrappers such as "sdimg_" or "SAVEDATA_" are ignored.
func titleIDFromDirectory(directory string) string {
	if directory == "" {
		return ""
	}
	tokens := strings.FieldsFunc(directory, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, token := range tokens {
		if titleID := titleIDTokenValue(token); titleID != "" {
			return titleID
		}
	}
	return ""
}

// titleIDTokenValue returns the upper-cased title ID represented by one
// alphanumeric token, accepting the common "SAVEDATA"/"sdimg" prefixes that
// can be glued directly to the ID (for example "SAVEDATACUSA12345").
func titleIDTokenValue(token string) string {
	upper := strings.ToUpper(token)
	if titleIDTokenPattern.MatchString(upper) {
		return upper
	}
	for _, prefix := range []string{"SAVEDATA", "SDIMG"} {
		if strings.HasPrefix(upper, prefix) {
			if rest := upper[len(prefix):]; titleIDTokenPattern.MatchString(rest) {
				return rest
			}
		}
	}
	return ""
}
