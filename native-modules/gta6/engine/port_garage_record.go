package xcengine

import (
	"encoding/binary"
	"hash/crc32"
	"regexp"
	"strings"
	"unicode/utf16"
)

// Garage vehicle record codec ported from legacy-src/lib/src/garage_record.dart.
// The record is a small little-endian binary blob: a 42-byte header, a parts
// table (u32 words), then a TLV tail (tag 7 / size 8 carries the 8-char plate)
// and a 0xffffffff terminator. Unknown TLVs are retained when parts change.

const (
	garageRecordMinSize   = 54
	garageRecordMaxSize   = 1024 * 1024
	garagePlateTag        = 7
	garagePlateTagSize    = 8
	garagePlateFieldLen   = 8
	garageVehicleFileMax  = 1024 * 1024
	garagePayloadBlockID  = 0x7e56d644
	garagePayloadRowsKey  = "$0x74b31be3"
	garagePayloadIDKey    = "$0x1b60404d"
	garagePayloadKindKey  = "$0x68c27e33"
	garagePayloadCRCKey   = "$0x5405a4f4"
	garagePayloadDataKey  = "$0x08ccb621"
	garagePayloadRefKey   = "$0xd65b1f97"
	garageNamedPresetKey  = "$0xcba9e511"
	garageStockConfigKey  = "$0x851442d9"
	garageUniqueIDKey     = "$0x6a775761"
	garageVehicleTableIdx = 1
)

type garageRecord struct {
	bytes []byte
}

func garageCRC32(raw []byte) uint32 { return crc32.ChecksumIEEE(raw) }

func garageRecordWord(raw []byte, offset int) uint32 {
	return binary.LittleEndian.Uint32(raw[offset : offset+4])
}

func garageRecordInvalid() error {
	return newErr("layout_changed", "车辆配置记录校验失败")
}

// garageRecordRead mirrors GarageRecord.read: validates the header, CRC,
// parts table and TLV tail before exposing the record.
func garageRecordRead(raw []byte, crc *uint32) (*garageRecord, error) {
	copyBytes := append([]byte(nil), raw...)
	if len(copyBytes) < garageRecordMinSize || len(copyBytes) > garageRecordMaxSize {
		return nil, garageRecordInvalid()
	}
	if garageRecordWord(copyBytes, 0) != uint32(len(copyBytes)) ||
		garageRecordWord(copyBytes, 4) != 0 ||
		garageRecordWord(copyBytes, 8) != 10 ||
		garageRecordWord(copyBytes, 12) != 1 ||
		(crc != nil && garageCRC32(copyBytes) != *crc) {
		return nil, garageRecordInvalid()
	}
	count := garageRecordWord(copyBytes, 38)
	if count > 65535 || garageRecordWord(copyBytes, 30) != 4+count*4 {
		return nil, garageRecordInvalid()
	}
	offset := 42 + int(count)*4
	tags := map[uint32]bool{}
	for offset+12 <= len(copyBytes) {
		tag := garageRecordWord(copyBytes, offset)
		if tag == 0xffffffff {
			if offset+12 != len(copyBytes) {
				return nil, garageRecordInvalid()
			}
			return &garageRecord{bytes: copyBytes}, nil
		}
		size := garageRecordWord(copyBytes, offset+4)
		if tags[tag] || int64(size) > int64(len(copyBytes)-offset-12) {
			return nil, garageRecordInvalid()
		}
		tags[tag] = true
		offset += 12 + int(size)
	}
	return nil, garageRecordInvalid()
}

// garageRecordCreate mirrors GarageRecord.create.
func garageRecordCreate(model, spec, key uint32, parts []uint32, plate string, footer uint32) (*garageRecord, error) {
	if len(parts) == 0 || len(parts) > 65535 || len(plate) != garagePlateFieldLen {
		return nil, newErr("bad_value", "车辆配置为空或车牌格式错误")
	}
	raw := make([]byte, 74+4*len(parts))
	word := func(offset int, value uint32) {
		binary.LittleEndian.PutUint32(raw[offset:offset+4], value)
	}
	word(0, uint32(len(raw)))
	word(8, 10)
	word(12, 1)
	word(16, spec)
	word(20, model)
	number := uint16(((key >> 16) ^ key) & 0xffff)
	if number == 0 {
		number = 1
	}
	binary.LittleEndian.PutUint16(raw[24:26], number)
	word(26, 1)
	word(30, 4+4*uint32(len(parts)))
	word(38, uint32(len(parts)))
	for i, part := range parts {
		word(42+4*i, part)
	}
	tail := 42 + 4*len(parts)
	word(tail, garagePlateTag)
	word(tail+4, garagePlateTagSize)
	copy(raw[tail+12:tail+20], []byte(plate))
	word(tail+20, 0xffffffff)
	word(tail+24, footer)
	return garageRecordRead(raw, nil)
}

func (r *garageRecord) word(offset int) uint32 {
	return garageRecordWord(r.bytes, offset)
}

func (r *garageRecord) model() uint32 { return r.word(20) }
func (r *garageRecord) spec() uint32  { return r.word(16) }
func (r *garageRecord) crc() uint32   { return garageCRC32(r.bytes) }

func (r *garageRecord) garageForm() bool {
	tail := 42 + int(r.word(38))*4
	return tail+32 == len(r.bytes) &&
		r.word(tail) == garagePlateTag &&
		r.word(tail+4) == garagePlateTagSize &&
		r.word(tail+20) == 0xffffffff
}

func (r *garageRecord) withIdentity(key uint32) (*garageRecord, error) {
	out := append([]byte(nil), r.bytes...)
	number := uint16(((key >> 16) ^ key) & 0xffff)
	if number == 0 {
		number = 1
	}
	binary.LittleEndian.PutUint16(out[24:26], number)
	return garageRecordRead(out, nil)
}

func (r *garageRecord) parts() []uint32 {
	count := int(r.word(38))
	out := make([]uint32, count)
	for i := 0; i < count; i++ {
		out[i] = r.word(42 + 4*i)
	}
	return out
}

func (r *garageRecord) plateOffset() (int, bool) {
	offset := 42 + 4*int(r.word(38))
	for offset+12 <= len(r.bytes) && r.word(offset) != 0xffffffff {
		if r.word(offset) == garagePlateTag && r.word(offset+4) == garagePlateTagSize {
			return offset + 12, true
		}
		offset += 12 + int(r.word(offset+4))
	}
	return 0, false
}

func (r *garageRecord) plate() (string, bool) {
	offset, ok := r.plateOffset()
	if !ok {
		return "", false
	}
	return string(r.bytes[offset : offset+garagePlateFieldLen]), true
}

func (r *garageRecord) withParts(parts []uint32) (*garageRecord, error) {
	if len(parts) == 0 || len(parts) > 65535 {
		return nil, newErr("bad_value")
	}
	oldEnd := 42 + 4*int(r.word(38))
	out := make([]byte, 42+4*len(parts)+len(r.bytes)-oldEnd)
	copy(out, r.bytes[:42])
	copy(out[42+4*len(parts):], r.bytes[oldEnd:])
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[30:34], 4+4*uint32(len(parts)))
	binary.LittleEndian.PutUint32(out[38:42], uint32(len(parts)))
	for i, part := range parts {
		binary.LittleEndian.PutUint32(out[42+i*4:46+i*4], part)
	}
	return garageRecordRead(out, nil)
}

func (r *garageRecord) withSpec(spec uint32) (*garageRecord, error) {
	out := append([]byte(nil), r.bytes...)
	binary.LittleEndian.PutUint32(out[16:20], spec)
	return garageRecordRead(out, nil)
}

func (r *garageRecord) withPlate(plate string) (*garageRecord, error) {
	offset, ok := r.plateOffset()
	if !ok || len(plate) != garagePlateFieldLen {
		return nil, newErr("bad_value", "此记录没有可编辑的车牌")
	}
	out := append([]byte(nil), r.bytes...)
	copy(out[offset:offset+garagePlateFieldLen], []byte(plate))
	return garageRecordRead(out, nil)
}

var (
	garagePlateCharsRe = regexp.MustCompile(`^[A-Z0-9 ]+$`)
	garagePlateHalves  = regexp.MustCompile(` +`)
	garageFilePlateRe  = regexp.MustCompile(`^[A-Z0-9 \x00]{8}$`)
	garagePlateTextRe  = regexp.MustCompile(`^[A-Z0-9 ]{1,8}$`)
	garageHex8Re       = regexp.MustCompile(`^[0-9a-fA-F]{8}$`)
)

// garagePlate mirrors garage_record.dart's garagePlate: normalises a short
// plate into the game's 8-character "ABC  DEF" layout.
func garagePlate(input string) (string, error) {
	text := strings.ToUpper(strings.TrimSpace(input))
	if !garagePlateCharsRe.MatchString(text) {
		return "", newErr("bad_value", "车牌仅支持英文字母、数字和空格")
	}
	if !strings.Contains(text, " ") && len(text) >= 7 && len(text) <= 8 {
		return strings.Repeat(" ", 8-len(text)) + text, nil
	}
	halves := garagePlateHalves.Split(text, -1)
	if len(halves) == 1 && len(text) >= 4 && len(text) <= 6 {
		halves = []string{text[:len(text)-3], text[len(text)-3:]}
	}
	if len(halves) != 2 {
		return "", newErr("bad_value", "车牌左右各填写 1–3 位，或连续填写 7–8 位")
	}
	for _, half := range halves {
		if half == "" || len(half) > 3 {
			return "", newErr("bad_value", "车牌左右各填写 1–3 位，或连续填写 7–8 位")
		}
	}
	first := halves[0]
	for len(first) < 3 {
		first += " "
	}
	last := halves[1]
	for len(last) < 3 {
		last = " " + last
	}
	return first + "  " + last, nil
}

// garagePlateText mirrors game_editor.dart's _plateText (used by the legacy
// `plate` fallback action and by vehicle_add). Unlike garagePlate it pads the
// second half on the right and requires the last character to be non-blank.
func garagePlateText(input string) (string, error) {
	trimmed := strings.ToUpper(strings.TrimSpace(input))
	parts := strings.Fields(trimmed)
	text := trimmed
	if len(parts) == 2 && len(parts[0]) <= 3 && len(parts[1]) <= 3 {
		text = padRight3(parts[0]) + "  " + padRight3(parts[1])
	} else if len(parts) == 1 && text == parts[0] && len(text) > 3 && len(text) <= 6 {
		text = padRight3(text[:len(text)-3]) + "  " + text[len(text)-3:]
	}
	if !garagePlateTextRe.MatchString(text) {
		return "", newErr("bad_value", "车牌只能用 A–Z、0–9 和空格，最多 8 位。")
	}
	if len(text) < 8 || text[7] == ' ' {
		return "", newErr("bad_value", "车牌徽标后的三位不能为空（例如 \"AB CDE\" 或 \"ABCDEF\"），否则游戏会继续显示原车牌。")
	}
	return text, nil
}

func padRight3(text string) string {
	for len(text) < 3 {
		text += " "
	}
	return text
}

// garageDropPlateWords mirrors _dropPlateWords: remove fixed-plate parts from
// a record/report blob and keep the length fields in sync.
func garageDropPlateWords(raw []byte) []byte {
	if len(raw) < 42 {
		return raw
	}
	tag := garageRecordWord(raw, 26)
	size := garageRecordWord(raw, 30)
	flag := garageRecordWord(raw, 34)
	count := garageRecordWord(raw, 38)
	if tag != 1 || size != 4+4*count || 42+4*int(count) > len(raw) {
		return raw
	}
	words := make([]uint32, count)
	for i := 0; i < int(count); i++ {
		words[i] = garageRecordWord(raw, 42+i*4)
	}
	keep := make([]uint32, 0, len(words))
	for _, word := range words {
		if _, isPlate := garagePlateWords[word]; !isPlate {
			keep = append(keep, word)
		}
	}
	if len(keep) == len(words) {
		return raw
	}
	end := 42 + 4*int(count)
	out := make([]byte, len(raw)-4*(len(words)-len(keep)))
	copy(out, raw[:26])
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[26:30], 1)
	binary.LittleEndian.PutUint32(out[30:34], 4+4*uint32(len(keep)))
	binary.LittleEndian.PutUint32(out[34:38], flag)
	binary.LittleEndian.PutUint32(out[38:42], uint32(len(keep)))
	for i, word := range keep {
		binary.LittleEndian.PutUint32(out[42+i*4:46+i*4], word)
	}
	copy(out[42+4*len(keep):], raw[end:])
	return out
}

// garageSection is one TLV payload slice inside a vehicle configuration record.
type garageSection struct {
	offset int
	data   []byte
}

// garageRawBytes extracts a byte list from a JSON value list (Dart's
// Uint8List.fromList truncates ints to 8 bits).
func garageRawBytes(values []any) ([]byte, error) {
	out := make([]byte, len(values))
	for i, v := range values {
		n, ok := asInt(v)
		if !ok {
			return nil, newErr("layout_changed")
		}
		out[i] = byte(n)
	}
	return out, nil
}

// garageBinarySections mirrors game_editor.dart's _binarySections: validate the
// record header + CRC and split the TLV tail into tag -> {offset, bytes}.
func garageBinarySections(row map[string]any) (map[uint32]garageSection, error) {
	values, err := column(row, garagePayloadDataKey)
	if err != nil {
		return nil, err
	}
	raw, err := garageRawBytes(values)
	if err != nil {
		return nil, err
	}
	crcRaw, ok := asInt(row[garagePayloadCRCKey])
	if !ok {
		return nil, newErr("layout_changed", "Vehicle payload CRC mismatch")
	}
	if len(raw) < garageRecordMinSize ||
		garageRecordWord(raw, 0) != uint32(len(raw)) ||
		garageRecordWord(raw, 4) != 0 ||
		garageRecordWord(raw, 8) != 10 ||
		garageRecordWord(raw, 12) != 1 ||
		garageCRC32(raw) != toUint32(crcRaw) {
		return nil, newErr("layout_changed", "Vehicle payload CRC mismatch")
	}
	size := garageRecordWord(raw, 30)
	count := garageRecordWord(raw, 38)
	if size != 4+4*count || 38+int(size) > len(raw)-12 {
		return nil, newErr("layout_changed")
	}
	p := 38 + int(size)
	result := map[uint32]garageSection{}
	for p+12 <= len(raw) {
		tag := garageRecordWord(raw, p)
		n := garageRecordWord(raw, p+4)
		if tag == 0xffffffff {
			if p+12 != len(raw) {
				return nil, newErr("layout_changed")
			}
			return result, nil
		}
		if _, dup := result[tag]; dup || int64(n) > int64(len(raw)-p-12) {
			return nil, newErr("layout_changed")
		}
		result[tag] = garageSection{offset: p + 12, data: raw[p+12 : p+12+int(n)]}
		p += 12 + int(n)
	}
	return nil, newErr("layout_changed")
}

// garageVehicleFileDecode mirrors GarageVehicleFile.decode: accepts the shared
// vehicle file envelope (or a single bare vehicle object).
func garageVehicleFileDecode(input string) ([]map[string]any, error) {
	if len(input) > garageVehicleFileMax {
		return nil, newErr("bad_value", "车辆文件不能超过 1 MB")
	}
	bad := func() error {
		return newErr("bad_value", "车辆文件无效，请选择完整的车辆 JSON 文件")
	}
	value, err := parseJSONValue([]byte(input))
	if err != nil {
		return nil, bad()
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, bad()
	}
	var cars []any
	if vehicles, isList := object["vehicles"].([]any); isList {
		version, _ := asNumber(object["version"])
		format, _ := object["format"].(string)
		if version == 1 && (format == "xcsaveps5-vehicles" || format == "save-garage-vehicles") {
			cars = vehicles
		} else {
			return nil, bad()
		}
	} else if _, hasModel := object["model"]; hasModel {
		if _, hasVehicles := object["vehicles"]; hasVehicles {
			return nil, bad()
		}
		cars = []any{object}
	} else {
		return nil, bad()
	}
	if len(cars) == 0 || len(cars) > 40 {
		return nil, bad()
	}
	out := make([]map[string]any, 0, len(cars))
	for _, raw := range cars {
		car, ok := raw.(map[string]any)
		if !ok {
			return nil, bad()
		}
		copied := make(map[string]any, len(car))
		for k, v := range car {
			copied[k] = v
		}
		out = append(out, copied)
	}
	return out, nil
}

// garageUTF16Len mirrors Dart's String.length for the Latin-1/ASCII plates the
// garage code deals with.
func garageUTF16Len(text string) int {
	n := 0
	for _, r := range text {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}
