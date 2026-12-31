package xcengine

import (
	"encoding/binary"
	"unicode/utf8"
)

// sfoFields ports the param.sfo header reader used for slot labels.
func sfoFields(raw []byte) []map[string]string {
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(raw[at : at+4]) }
	if len(raw) < 20 || u32(0) != 0x46535000 {
		return []map[string]string{}
	}
	keys, data, count := int(u32(8)), int(u32(12)), int(u32(16))
	result := []map[string]string{}
	if count > 256 || 20+count*16 > len(raw) {
		return result
	}
	for i := 0; i < count; i++ {
		at := 20 + 16*i
		name := keys + int(binary.LittleEndian.Uint16(raw[at:at+2]))
		kind := binary.LittleEndian.Uint16(raw[at+2 : at+4])
		length := int(u32(at + 4))
		start := data + int(u32(at+12))
		if name >= len(raw) || start+length > len(raw) {
			continue
		}
		keyBytes := raw[name:]
		for idx, b := range keyBytes {
			if b == 0 {
				keyBytes = keyBytes[:idx]
				break
			}
		}
		key := decodeLossyUTF8(keyBytes)
		value := raw[start : start+length]
		var text string
		if key == "ACCOUNT_ID" {
			take := value
			if len(take) > 8 {
				take = take[:8]
			}
			text = hexBytes(take)
		} else if kind == 0x404 && len(value) >= 4 {
			text = itoa(int(binary.LittleEndian.Uint32(value[:4])))
		} else {
			trimmed := value
			for idx, b := range trimmed {
				if b == 0 {
					trimmed = trimmed[:idx]
					break
				}
			}
			text = decodeLossyUTF8(trimmed)
		}
		result = append(result, map[string]string{"key": key, "value": text})
	}
	return result
}

func decodeLossyUTF8(raw []byte) string {
	var out []rune
	for len(raw) > 0 {
		r, size := utf8.DecodeRune(raw)
		if r == utf8.RuneError && size == 1 {
			out = append(out, utf8.RuneError)
		} else {
			out = append(out, r)
		}
		raw = raw[size:]
	}
	return string(out)
}

func hexBytes(raw []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(raw)*2)
	for _, b := range raw {
		out = append(out, digits[b>>4], digits[b&0xf])
	}
	return string(out)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	pos := len(buf)
	for v > 0 {
		pos--
		buf[pos] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}
