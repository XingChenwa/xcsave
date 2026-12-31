package xcengine

// Asset-only binary representation of the existing JSON catalogues. Numeric
// tokens retain their original int64/uint64/float64 types. The save reader and
// writer do not use this codec.
import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

type portableAssetReader struct {
	data       []byte
	pos, items int
	strings    []string
}

func (r *portableAssetReader) number() (int, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("truncated asset")
	}
	n, size := binary.Uvarint(r.data[r.pos:])
	if size <= 0 || n > 20000000 {
		return 0, fmt.Errorf("invalid asset length")
	}
	r.pos += size
	return int(n), nil
}
func (r *portableAssetReader) text() (string, error) {
	index, err := r.number()
	if err != nil {
		return "", err
	}
	if index >= len(r.strings) {
		return "", fmt.Errorf("invalid asset string")
	}
	return r.strings[index], nil
}
func (r *portableAssetReader) value(depth int) (any, error) {
	r.items++
	if r.items > 2000000 || depth > 128 || r.pos >= len(r.data) {
		return nil, fmt.Errorf("invalid asset structure")
	}
	tag := r.data[r.pos]
	r.pos++
	switch tag {
	case 0:
		return nil, nil
	case 1:
		return false, nil
	case 2:
		return true, nil
	case 3:
		return r.text()
	case 4:
		text, err := r.text()
		if err != nil {
			return nil, err
		}
		if strings.ContainsAny(text, ".eE") {
			return strconv.ParseFloat(text, 64)
		}
		signed, err := strconv.ParseInt(text, 10, 64)
		if err == nil {
			return signed, nil
		}
		return strconv.ParseUint(text, 10, 64)
	case 5:
		count, err := r.number()
		if err != nil || count > len(r.data)-r.pos {
			return nil, fmt.Errorf("invalid asset list")
		}
		out := make([]any, count)
		for i := range out {
			out[i], err = r.value(depth + 1)
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	case 6:
		count, err := r.number()
		if err != nil || count > (len(r.data)-r.pos)/2 {
			return nil, fmt.Errorf("invalid asset map")
		}
		out := make(map[string]any, count)
		for range count {
			key, err := r.text()
			if err != nil {
				return nil, err
			}
			value, err := r.value(depth + 1)
			if err != nil {
				return nil, err
			}
			if _, exists := out[key]; exists {
				return nil, fmt.Errorf("duplicate asset key")
			}
			out[key] = value
		}
		return out, nil
	}
	return nil, fmt.Errorf("invalid asset tag")
}
func readPortableAsset(data []byte) (any, error) {
	if len(data) < 4 || len(data) > 32<<20 || string(data[:4]) != "XCP1" {
		return nil, fmt.Errorf("invalid asset header")
	}
	r := portableAssetReader{data: data, pos: 4}
	count, err := r.number()
	if err != nil || count > len(data)-r.pos {
		return nil, fmt.Errorf("invalid string table")
	}
	r.strings = make([]string, count)
	for i := range r.strings {
		size, err := r.number()
		if err != nil || size > len(data)-r.pos {
			return nil, fmt.Errorf("truncated asset string")
		}
		r.strings[i] = string(data[r.pos : r.pos+size])
		r.pos += size
	}
	value, err := r.value(0)
	if err == nil && r.pos != len(data) {
		err = fmt.Errorf("trailing asset data")
	}
	return value, err
}
