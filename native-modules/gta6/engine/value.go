package xcengine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The engine's JSON value model follows Dart's jsonDecode so that number
// types round-trip like the reference implementation:
//   - integers -> int64
//   - decimals / exponents -> float64
//   - objects -> map[string]any, arrays -> []any
// Numbers keep their int/double distinction, which matters when the document
// model decides whether a token edit is a no-op.

// Span is a half-open byte range inside a section's raw block.
type Span struct {
	Start int
	End   int
}

type tokens struct {
	raw       []byte
	value     any
	spans     map[string]Span
	ambiguous map[string][]any
}

var numberPattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`)

func pathKey(path []any) string {
	var b strings.Builder
	for _, part := range path {
		switch p := part.(type) {
		case string:
			b.WriteString("s")
			b.WriteString(strconv.Itoa(len(p)))
			b.WriteByte(':')
			b.WriteString(p)
		case int:
			b.WriteString("i")
			b.WriteString(strconv.Itoa(p))
		case int64:
			b.WriteString("i")
			b.WriteString(strconv.FormatInt(p, 10))
		default:
			b.WriteString("?")
			b.WriteString(fmt.Sprint(p))
		}
		b.WriteByte(';')
	}
	return b.String()
}

type tokenParser struct {
	raw       []byte
	pos       int
	spans     map[string]Span
	ambiguous map[string][]any
}

func parseTokens(raw []byte) (*tokens, error) {
	p := &tokenParser{raw: raw, spans: map[string]Span{}, ambiguous: map[string][]any{}}
	value, err := p.read(nil, 0)
	if err != nil {
		return nil, newErr("invalid_save_json")
	}
	p.space()
	for p.pos < len(p.raw) && p.raw[p.pos] == 0 {
		p.pos++
		p.space()
	}
	if p.pos != len(p.raw) {
		return nil, newErr("invalid_save_json")
	}
	return &tokens{raw: raw, value: value, spans: p.spans, ambiguous: p.ambiguous}, nil
}

func parseJSONValue(raw []byte) (any, error) {
	p := &tokenParser{raw: raw, spans: map[string]Span{}, ambiguous: map[string][]any{}}
	value, err := p.read(nil, 0)
	if err != nil {
		return nil, err
	}
	p.space()
	for p.pos < len(p.raw) && p.raw[p.pos] == 0 {
		p.pos++
		p.space()
	}
	if p.pos != len(p.raw) {
		return nil, newErr("invalid_json")
	}
	return value, nil
}

func (p *tokenParser) space() {
	for p.pos < len(p.raw) {
		switch p.raw[p.pos] {
		case 0x20, 0x09, 0x0d, 0x0a:
			p.pos++
		default:
			return
		}
	}
}

func (p *tokenParser) readString() (string, error) {
	start := p.pos
	p.pos++
	for p.pos < len(p.raw) {
		b := p.raw[p.pos]
		p.pos++
		if b == '\\' {
			p.pos++
		} else if b == '"' {
			var s string
			if err := json.Unmarshal(p.raw[start:p.pos], &s); err != nil {
				return "", newErr("invalid_save_json")
			}
			return s, nil
		}
	}
	return "", newErr("invalid_save_json")
}

func (p *tokenParser) startsWith(token string) bool {
	if p.pos+len(token) > len(p.raw) {
		return false
	}
	return string(p.raw[p.pos:p.pos+len(token)]) == token
}

func (p *tokenParser) read(path []any, depth int) (any, error) {
	if depth > 96 {
		return nil, newErr("invalid_save_json")
	}
	p.space()
	start := p.pos
	if start >= len(p.raw) {
		return nil, newErr("invalid_save_json")
	}
	b := p.raw[start]
	var parsed any
	switch {
	case b == '{' || b == '[':
		objectValue := b == '{'
		obj := map[string]any{}
		list := []any{}
		end := byte(']')
		if objectValue {
			end = '}'
		}
		p.pos++
		p.space()
		if p.pos >= len(p.raw) {
			return nil, newErr("invalid_save_json")
		}
		if p.raw[p.pos] != end {
			for {
				p.space()
				if objectValue {
					if p.pos >= len(p.raw) || p.raw[p.pos] != '"' {
						return nil, newErr("invalid_save_json")
					}
					part, err := p.readString()
					if err != nil {
						return nil, err
					}
					if _, dup := obj[part]; dup {
						key := pathKey(appendPath(path, part))
						p.ambiguous[key] = appendPath(path, part)
					}
					p.space()
					if p.pos >= len(p.raw) || p.raw[p.pos] != ':' {
						return nil, newErr("invalid_save_json")
					}
					p.pos++
					child, err := p.read(appendPath(path, part), depth+1)
					if err != nil {
						return nil, err
					}
					obj[part] = child
				} else {
					child, err := p.read(appendPath(path, len(list)), depth+1)
					if err != nil {
						return nil, err
					}
					list = append(list, child)
				}
				p.space()
				if p.pos >= len(p.raw) {
					return nil, newErr("invalid_save_json")
				}
				if p.raw[p.pos] == end {
					break
				}
				if p.raw[p.pos] != ',' {
					return nil, newErr("invalid_save_json")
				}
				p.pos++
			}
		}
		p.pos++
		if objectValue {
			parsed = obj
		} else {
			parsed = list
		}
	case b == '"':
		s, err := p.readString()
		if err != nil {
			return nil, err
		}
		parsed = s
	default:
		numberEnd := p.pos
		for numberEnd < len(p.raw) {
			c := p.raw[numberEnd]
			if (c >= '0' && c <= '9') || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E' {
				numberEnd++
				continue
			}
			break
		}
		numberText := string(p.raw[p.pos:numberEnd])
		match := numberPattern.FindString(numberText)
		if match != "" && match == numberText {
			p.pos += len(numberText)
			if strings.ContainsAny(numberText, ".eE") {
				f, err := strconv.ParseFloat(numberText, 64)
				if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
					return nil, newErr("invalid_save_json")
				}
				parsed = f
			} else {
				n, err := strconv.ParseInt(numberText, 10, 64)
				if err != nil {
					// The real save files contain unsigned 64-bit integers that
					// overflow int64 (e.g. 17203923355261788171). Dart's int is
					// arbitrary precision so it round-trips them; mirror that by
					// falling back to uint64.
					u, uerr := strconv.ParseUint(numberText, 10, 64)
					if uerr != nil {
						return nil, newErr("invalid_save_json")
					}
					parsed = u
				} else {
					parsed = n
				}
			}
		} else if p.startsWith("true") {
			p.pos += 4
			parsed = true
		} else if p.startsWith("false") {
			p.pos += 5
			parsed = false
		} else if p.startsWith("null") {
			p.pos += 4
			parsed = nil
		} else {
			return nil, newErr("invalid_save_json")
		}
	}
	p.spans[pathKey(path)] = Span{Start: start, End: p.pos}
	return parsed, nil
}

func appendPath(path []any, part any) []any {
	out := make([]any, len(path)+1)
	copy(out, path)
	out[len(path)] = part
	return out
}

// ---------- value helpers ----------

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func asList(v any) ([]any, bool) {
	l, ok := v.([]any)
	return l, ok
}

func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case uint64:
		// A uint64 that fits in int64 can be used as an int64; larger values
		// are opaque save data and must not be coerced.
		if n <= math.MaxInt64 {
			return int64(n), true
		}
	case int:
		return int64(n), true
	case float64:
		if n == math.Trunc(n) && !math.IsInf(n, 0) && !math.IsNaN(n) {
			return int64(n), true
		}
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, true
		}
	}
	return 0, false
}

func asNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case int:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func isInt(v any) bool {
	switch v.(type) {
	case int64, uint64, int:
		return true
	}
	return false
}

func isNumber(v any) bool {
	switch v.(type) {
	case int64, uint64, int, float64:
		return true
	}
	return false
}

func toUint32(v int64) uint32 { return uint32(v & 0xffffffff) }

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, child := range x {
			out[k] = cloneValue(child)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, child := range x {
			out[i] = cloneValue(child)
		}
		return out
	default:
		return v
	}
}

// sameToken mirrors Dart's `value == previous && value.runtimeType == previous.runtimeType`.
func sameToken(a, b any) bool {
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case uint64:
		y, ok := b.(uint64)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// pythonEqual mirrors Dart's _pythonEqual: bool never equals a number, numbers
// compare by value across int/double.
func pythonEqual(a, b any) bool {
	// Integer types compare exactly (uint64 can't be losslessly compared as
	// float64, which would collapse distinct large values).
	if isInt(a) && isInt(b) {
		return intValueEqual(a, b)
	}
	if isNumber(a) && isNumber(b) {
		fa, _ := asNumber(a)
		fb, _ := asNumber(b)
		return fa == fb
	}
	switch x := a.(type) {
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// intValueEqual compares two integer values across int/int64/uint64 exactly.
func intValueEqual(a, b any) bool {
	av, aok := intValue(a)
	bv, bok := intValue(b)
	return aok && bok && av.Cmp(bv) == 0
}

// intValue converts an integer-typed value to a big.Int for exact comparison.
func intValue(v any) (*big.Int, bool) {
	switch n := v.(type) {
	case int64:
		return big.NewInt(n), true
	case uint64:
		x := new(big.Int).SetUint64(n)
		return x, true
	case int:
		return big.NewInt(int64(n)), true
	}
	return nil, false
}

func valuesEqual(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, xv := range x {
			yv, has := y[k]
			if !has || !valuesEqual(xv, yv) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !valuesEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	default:
		return sameToken(a, b)
	}
}

// appendJSON encodes a JSON value the way Dart's jsonEncode does for the
// subset the save files use (no HTML escaping, UTF-8 kept as-is).
func appendJSON(buf *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case int64:
		buf.WriteString(strconv.FormatInt(x, 10))
	case uint64:
		buf.WriteString(strconv.FormatUint(x, 10))
	case int:
		buf.WriteString(strconv.Itoa(x))
	case float64:
		buf.WriteString(formatDartDouble(x))
	case string:
		appendJSONString(buf, x)
	case map[string]any:
		keys := dartMapKeyOrder(x)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			appendJSONString(buf, k)
			buf.WriteByte(':')
			appendJSON(buf, x[k])
		}
		buf.WriteByte('}')
	case []any:
		buf.WriteByte('[')
		for i, child := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			appendJSON(buf, child)
		}
		buf.WriteByte(']')
	default:
		raw, err := json.Marshal(x)
		if err != nil {
			buf.WriteString("null")
			return
		}
		buf.Write(raw)
	}
}

// dartMapKeyOrder preserves the field insertion order of objects the Dart
// editor builds for save payloads. New objects in the Go tree are otherwise
// encoded with sorted keys, which changes the exact bytes even when the JSON is
// semantically equal. The garage payload rows are the one hot path where the
// byte layout is verified against the legacy sidecar.
func dartMapKeyOrder(x map[string]any) []string {
	if _, hasID := x[garagePayloadIDKey]; hasID {
		if _, hasKind := x[garagePayloadKindKey]; hasKind {
			if _, hasCRC := x[garagePayloadCRCKey]; hasCRC {
				if _, hasData := x[garagePayloadDataKey]; hasData {
					return []string{garagePayloadIDKey, garagePayloadKindKey, garagePayloadCRCKey, garagePayloadDataKey}
				}
			}
		}
	}
	// Outfit pieces are built as {clothing item, clothing type}; Dart keeps that
	// insertion order when the newly appended outfit is encoded.
	if _, hasItem := x[pieceItemColumn]; hasItem {
		if _, hasType := x[pieceTypeColumn]; hasType {
			return []string{pieceItemColumn, pieceTypeColumn}
		}
	}
	keys := make([]string, 0, len(x))
	for k := range x {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func formatDartDouble(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "null"
	}
	abs := math.Abs(f)
	if f == 0 {
		return "0.0"
	}
	if abs >= 1e21 || abs < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		return s
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

func appendJSONString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				buf.WriteString(`\u`)
				buf.WriteString(strings.ToLower(strconv.FormatInt(int64(r)+0x10000, 16)[1:]))
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
}

func encodeJSON(v any) []byte {
	var buf bytes.Buffer
	appendJSON(&buf, v)
	return buf.Bytes()
}

// at walks a JSON value along path; missing steps raise layout_changed like
// the Dart helper.
func at(value any, path ...any) (any, error) {
	cur := value
	for _, part := range path {
		switch key := part.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			child, has := m[key]
			if !has {
				return nil, newErr("layout_changed")
			}
			cur = child
		case int:
			l, ok := cur.([]any)
			if !ok || key < 0 || key >= len(l) {
				return nil, newErr("layout_changed")
			}
			cur = l[key]
		case int64:
			l, ok := cur.([]any)
			idx := int(key)
			if !ok || idx < 0 || idx >= len(l) {
				return nil, newErr("layout_changed")
			}
			cur = l[idx]
		default:
			return nil, newErr("layout_changed")
		}
	}
	return cur, nil
}

// putAt assigns value at path inside root (root must be a mutable container).
func putAt(root any, path []any, value any) error {
	if len(path) == 0 {
		return newErr("bad_request")
	}
	parent, err := at(root, path[:len(path)-1]...)
	if err != nil {
		return err
	}
	last := path[len(path)-1]
	switch key := last.(type) {
	case string:
		m, ok := parent.(map[string]any)
		if !ok {
			return newErr("layout_changed")
		}
		m[key] = value
	case int:
		l, ok := parent.([]any)
		if !ok || key < 0 || key >= len(l) {
			return newErr("layout_changed")
		}
		l[key] = value
	default:
		return newErr("layout_changed")
	}
	return nil
}

// column returns the array stored at key (直接数组，或 {"$data": [...]} 包装)。
func column(container any, key any) ([]any, error) {
	m, ok := container.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	value, has := m[key.(string)]
	if !has {
		return nil, newErr("layout_changed")
	}
	if list, ok := value.([]any); ok {
		return list, nil
	}
	if wrapper, ok := value.(map[string]any); ok {
		if data, ok := wrapper["$data"].([]any); ok {
			return data, nil
		}
		return []any{}, nil
	}
	return nil, newErr("layout_changed")
}

func columnCreate(container any, key any) ([]any, error) {
	m, ok := container.(map[string]any)
	if !ok {
		return nil, newErr("layout_changed")
	}
	value, has := m[key.(string)]
	if !has {
		list := []any{}
		m[key.(string)] = list
		return list, nil
	}
	if list, ok := value.([]any); ok {
		return list, nil
	}
	if wrapper, ok := value.(map[string]any); ok {
		if data, ok := wrapper["$data"].([]any); ok {
			return data, nil
		}
		list := []any{}
		wrapper["$data"] = list
		return list, nil
	}
	return nil, newErr("layout_changed")
}

// refID mirrors _refId: int -> uint32, {"$data": x} -> recurse, hex string -> parse.
func refID(value any) (uint32, error) {
	switch v := value.(type) {
	case int64:
		return toUint32(v), nil
	case int:
		return toUint32(int64(v)), nil
	case map[string]any:
		return refID(v["$data"])
	case string:
		text := strings.TrimPrefix(v, "0x")
		n, err := strconv.ParseUint(text, 16, 64)
		if err != nil {
			return 0, newErr("layout_changed")
		}
		return uint32(n), nil
	default:
		return 0, newErr("layout_changed")
	}
}

func hashRef(id uint32) map[string]any {
	return map[string]any{"$data": hashHex(id)}
}

func hashHex(id uint32) string {
	const digits = "0123456789abcdef"
	out := []byte("0x00000000")
	for i := 0; i < 8; i++ {
		out[9-i] = digits[(id>>(4*uint(i)))&0xf]
	}
	return string(out)
}

func saveKey(id uint32) string {
	const digits = "0123456789abcdef"
	out := []byte("$0x00000000")
	for i := 0; i < 8; i++ {
		out[10-i] = digits[(id>>(4*uint(i)))&0xf]
	}
	return string(out)
}

// hashName ports the game's lowercase FNV-style hash of a name.
func hashName(name string) uint32 {
	var value uint32
	for _, b := range []byte(strings.ToLower(name)) {
		value += uint32(b)
		value += value << 10
		value ^= value >> 6
	}
	value += value << 3
	value ^= value >> 11
	value += value << 15
	return value
}

func jsonMarshalString(v any) string {
	return string(encodeJSON(v))
}
