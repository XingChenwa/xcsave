package xcengine

import (
	"bytes"
	"encoding/binary"
	"math"
	"sort"
	"strconv"
)

const saveDocumentMaxBytes = 64 * 1024 * 1024

// SaveSection is one JSAV block (identifier/flags/reserved/offset/length + raw).
type SaveSection struct {
	Identifier uint32
	Flags      uint32
	Reserved   uint32
	Offset     uint32
	Length     uint32
	Raw        []byte
	tokens     *tokens
	tokensErr  error
	parsed     bool
}

func (s *SaveSection) Tokens() (*tokens, error) {
	if !s.parsed {
		s.parsed = true
		s.tokens, s.tokensErr = parseTokens(s.Raw)
	}
	return s.tokens, s.tokensErr
}

type edit struct {
	path        []any
	value       any
	expected    any
	hasExpected bool
}

// ArrayAppend appends values to an existing JSON array token (used by unlocks
// and inventory insertion); it mirrors the Dart ArrayAppend marker type.
type ArrayAppend struct {
	Values []any
}

// ObjectEntry is one key/value pair appended to an existing JSON object.
type ObjectEntry struct {
	Key   string
	Value any
}

// ObjectAppend appends new keys to an existing JSON object token, preserving
// the original key order of every untouched field (matching Dart's insertion
// order for newly created columns such as vehicle NameOptions1/2).
type ObjectAppend struct {
	Entries []ObjectEntry
}

// Document is the lossless JSAV document model: edits replace only the
// original JSON tokens, every other byte stays where it was.
type Document struct {
	Original    []byte
	Version     uint32
	CodeCount   uint32
	ScriptCount uint32
	Sections    []*SaveSection
	changes     map[uint32][]edit
}

func NewDocument(raw []byte, copyBytes bool) (*Document, error) {
	if len(raw) < 36 || len(raw) > saveDocumentMaxBytes ||
		raw[0] != 'J' || raw[1] != 'S' || raw[2] != 'A' || raw[3] != 'V' {
		return nil, newErr("invalid_save_file")
	}
	original := raw
	if copyBytes {
		original = append([]byte(nil), raw...)
	}
	u32 := func(at int) uint32 { return binary.LittleEndian.Uint32(original[at : at+4]) }
	doc := &Document{
		Original:    original,
		Version:     u32(4),
		CodeCount:   u32(8),
		ScriptCount: u32(12),
		changes:     map[uint32][]edit{},
	}
	count := int(doc.CodeCount + doc.ScriptCount)
	tableEnd := 16 + count*20
	if count <= 0 || count > 4096 || tableEnd > len(original) {
		return nil, newErr("invalid_save_file")
	}
	cursor := tableEnd
	for index := 0; index < count; index++ {
		at := 16 + index*20
		identifier, flags, reserved := u32(at), u32(at+4), u32(at+8)
		offset, length := u32(at+12), u32(at+16)
		if int(offset) < cursor || length == 0 || int(length) > saveDocumentMaxBytes ||
			int(offset)+int(length) > len(original) {
			return nil, newErr("invalid_save_file")
		}
		doc.Sections = append(doc.Sections, &SaveSection{
			Identifier: identifier,
			Flags:      flags,
			Reserved:   reserved,
			Offset:     offset,
			Length:     length,
			Raw:        original[offset : offset+length],
		})
		cursor = int(offset) + int(length)
	}
	return doc, nil
}

func (d *Document) ClearChanges() { d.changes = map[uint32][]edit{} }

func (d *Document) Section(identifier uint32) (*SaveSection, error) {
	var match *SaveSection
	for _, s := range d.Sections {
		if s.Identifier == identifier {
			if match != nil {
				return nil, newErr("layout_changed")
			}
			match = s
		}
	}
	if match == nil {
		return nil, newErr("layout_changed")
	}
	return match, nil
}

func (d *Document) Has(identifier uint32) bool {
	for _, s := range d.Sections {
		if s.Identifier == identifier {
			return true
		}
	}
	return false
}

func (d *Document) Replace(identifier uint32, path []any, value any, expected any, hasExpected bool) error {
	target, err := d.Section(identifier)
	if err != nil {
		return err
	}
	tk, err := target.Tokens()
	if err != nil {
		return err
	}
	if _, ok := tk.spans[pathKey(path)]; !ok {
		return newErr("layout_changed")
	}
	d.changes[identifier] = append(d.changes[identifier], edit{
		path:        append([]any(nil), path...),
		value:       value,
		expected:    expected,
		hasExpected: hasExpected,
	})
	return nil
}

func (t *tokens) get(path []any) (any, error) {
	cur := t.value
	for _, part := range path {
		switch key := part.(type) {
		case int:
			list, ok := cur.([]any)
			if !ok || key < 0 || key >= len(list) {
				return nil, newErr("layout_changed")
			}
			cur = list[key]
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
		default:
			return nil, newErr("layout_changed")
		}
	}
	return cur, nil
}

func isPrefixPath(short, long []any) bool {
	if len(short) > len(long) {
		return false
	}
	for i := range short {
		if !sameTokenValue(short[i], long[i]) {
			return false
		}
	}
	return true
}

func sameTokenValue(a, b any) bool {
	if ia, ok := a.(int); ok {
		ib, ok := b.(int)
		return ok && ia == ib
	}
	return sameToken(a, b)
}

func (t *tokens) edit(edits []edit) ([]byte, error) {
	type replacement struct {
		start, end int
		text       []byte
	}
	var replacements []replacement
	for _, e := range edits {
		for _, ambiguous := range t.ambiguous {
			shorter, longer := ambiguous, e.path
			if len(shorter) > len(longer) {
				shorter, longer = longer, shorter
			}
			if isPrefixPath(shorter, longer) {
				return nil, newErr("ambiguous_save_field")
			}
		}
		previous, err := t.get(e.path)
		if err != nil {
			return nil, err
		}
		if appendValues, ok := e.value.(ArrayAppend); ok {
			list, ok := previous.([]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			if len(appendValues.Values) > 0 {
				key := pathKey(e.path)
				span, has := t.spans[key]
				if !has {
					return nil, newErr("layout_changed")
				}
				end := span.End - 1
				encoded := encodeJSON(appendValues.Values)
				body := encoded[1 : len(encoded)-1]
				prefix := []byte(nil)
				if len(list) > 0 {
					prefix = []byte(",")
				}
				text := append(append([]byte{}, prefix...), body...)
				replacements = append(replacements, replacement{start: end, end: end, text: text})
			}
			continue
		}
		if objectAppend, ok := e.value.(ObjectAppend); ok {
			object, ok := previous.(map[string]any)
			if !ok {
				return nil, newErr("layout_changed")
			}
			key := pathKey(e.path)
			span, has := t.spans[key]
			if !has {
				return nil, newErr("layout_changed")
			}
			if len(objectAppend.Entries) > 0 {
				var body bytes.Buffer
				for i, entry := range objectAppend.Entries {
					if i > 0 || len(object) > 0 {
						body.WriteByte(',')
					}
					appendJSONString(&body, entry.Key)
					body.WriteByte(':')
					appendJSON(&body, entry.Value)
				}
				end := span.End - 1
				replacements = append(replacements, replacement{start: end, end: end, text: body.Bytes()})
			}
			continue
		}
		if e.hasExpected && !pythonEqual(previous, e.expected) {
			return nil, newErr("selection_changed")
		}
		if sameToken(e.value, previous) {
			continue
		}
		span, has := t.spans[pathKey(e.path)]
		if !has {
			return nil, newErr("layout_changed")
		}
		if f, ok := e.value.(float64); ok && (math.IsInf(f, 0) || math.IsNaN(f)) {
			return nil, newErr("bad_value")
		}
		var text []byte
		if _, prevFloat := previous.(float64); prevFloat && isNumber(e.value) {
			f, _ := asNumber(e.value)
			text = []byte(strconv.FormatFloat(f, 'f', 6, 64))
		} else {
			text = encodeJSON(e.value)
		}
		replacements = append(replacements, replacement{start: span.Start, end: span.End, text: text})
	}
	sort.SliceStable(replacements, func(i, j int) bool {
		if replacements[i].start != replacements[j].start {
			return replacements[i].start < replacements[j].start
		}
		return replacements[i].end < replacements[j].end
	})
	var out bytes.Buffer
	boundary := 0
	for _, r := range replacements {
		if r.start < boundary {
			return nil, newErr("overlapping_edits")
		}
		out.Write(t.raw[boundary:r.start])
		out.Write(r.text)
		boundary = r.end
	}
	out.Write(t.raw[boundary:])
	return out.Bytes(), nil
}

func pyMod(value, modulus int) int {
	remainder := value % modulus
	if remainder < 0 {
		remainder += modulus
	}
	return remainder
}

func (d *Document) Encode() ([]byte, error) {
	next := make([][]byte, len(d.Sections))
	unchanged := true
	for i, section := range d.Sections {
		edits, changed := d.changes[section.Identifier]
		if !changed {
			next[i] = section.Raw
			continue
		}
		tk, err := section.Tokens()
		if err != nil {
			return nil, err
		}
		edited, err := tk.edit(edits)
		if err != nil {
			return nil, err
		}
		next[i] = edited
		if !bytes.Equal(edited, section.Raw) {
			unchanged = false
		}
	}
	if unchanged {
		return d.Original, nil
	}
	first := d.Sections[0]
	output := make([]byte, 0, len(d.Original))
	output = append(output, d.Original[:first.Offset]...)
	for index, section := range d.Sections {
		raw := next[index]
		offset := len(output)
		output = append(output, raw...)
		writeDirectory(output, index, section, uint32(offset), uint32(len(raw)))
		if index+1 < len(d.Sections) {
			nextSection := d.Sections[index+1]
			output = append(output, d.Original[int(section.Offset)+int(section.Length):nextSection.Offset]...)
		}
	}
	last := d.Sections[len(d.Sections)-1]
	suffix := d.Original[int(last.Offset)+int(last.Length):]
	trailingNonZero := false
	if len(suffix) > 4 {
		for _, b := range suffix[4:] {
			if b != 0 {
				trailingNonZero = true
				break
			}
		}
	}
	if trailingNonZero {
		output = append(output, suffix...)
	} else {
		take := 4
		if len(suffix) < take {
			take = len(suffix)
		}
		output = append(output, suffix[:take]...)
		pad := 2 + pyMod(-(len(output)+2), 16)
		output = append(output, make([]byte, pad)...)
	}
	if len(output) < len(d.Original) {
		output = append(output, make([]byte, len(d.Original)-len(output))...)
	}
	if len(output) > saveDocumentMaxBytes {
		return nil, newErr("file_too_large")
	}
	return output, nil
}

func writeDirectory(output []byte, index int, section *SaveSection, offset, length uint32) {
	at := 16 + index*20
	binary.LittleEndian.PutUint32(output[at:at+4], section.Identifier)
	binary.LittleEndian.PutUint32(output[at+4:at+8], section.Flags)
	binary.LittleEndian.PutUint32(output[at+8:at+12], section.Reserved)
	binary.LittleEndian.PutUint32(output[at+12:at+16], offset)
	binary.LittleEndian.PutUint32(output[at+16:at+20], length)
}
