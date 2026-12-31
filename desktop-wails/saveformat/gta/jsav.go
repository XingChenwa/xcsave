package gta

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
)

// ValidateJSAV checks the v3 block index against the actual JSON byte spans.
// Conversion retains these bytes verbatim and does not rewrite game fields.
func ValidateJSAV(data []byte) error {
	invalid := func() error { return errors.New("JSAV 索引或数据块校验失败") }
	if len(data) < 16 || len(data) > maxSize || string(data[:4]) != "JSAV" || binary.LittleEndian.Uint32(data[4:]) != 3 {
		return errors.New("只支持有效的 JSAV v3 剧情存档")
	}
	code, script := int(binary.LittleEndian.Uint32(data[8:])), int(binary.LittleEndian.Uint32(data[12:]))
	count := code + script
	if count < 1 || count > 10000 || 16+20*count > len(data) {
		return invalid()
	}
	indexEnd := 16 + 20*count
	type entry struct {
		hash         uint32
		offset, size int
	}
	entries := make([]entry, count)
	seen := map[uint32]bool{}
	previous := indexEnd
	for i := range entries {
		b := data[16+20*i:]
		hash := binary.LittleEndian.Uint32(b)
		offset, size := int(binary.LittleEndian.Uint32(b[12:])), int(binary.LittleEndian.Uint32(b[16:]))
		if seen[hash] || offset < previous || size == 0 || offset > len(data) || size > len(data)-offset {
			return invalid()
		}
		seen[hash] = true
		entries[i] = entry{hash, offset, size}
		previous = offset + size
	}
	pos := indexEnd
	skip := func() {
		for pos < len(data) && bytes.ContainsRune([]byte(" \t\r\n\x00"), rune(data[pos])) {
			pos++
		}
	}
	expect := func(c byte) bool {
		skip()
		if pos >= len(data) || data[pos] != c {
			return false
		}
		pos++
		return true
	}
	parse := func() (json.RawMessage, error) {
		skip()
		var raw json.RawMessage
		d := json.NewDecoder(bytes.NewReader(data[pos:]))
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		pos += int(d.InputOffset())
		return raw, nil
	}
	if !expect('{') {
		return invalid()
	}
	index := 0
	for group, key := range []string{"CodeSaveBlocks", "ScriptSaveBlocks"} {
		if group > 0 && !expect(',') {
			return invalid()
		}
		raw, err := parse()
		var name string
		if err != nil || json.Unmarshal(raw, &name) != nil || name != key || !expect(':') || !expect('[') {
			return invalid()
		}
		n, root := code, "$0x7a47cb05"
		if group == 1 {
			n, root = script, "$0x24d043f2"
		}
		for j := 0; j < n; j++ {
			if j > 0 && !expect(',') {
				return invalid()
			}
			skip()
			start := pos
			raw, err := parse()
			e := entries[index]
			index++
			if err != nil || start != e.offset || pos-start != e.size {
				return invalid()
			}
			var obj map[string]json.RawMessage
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &obj) != nil || json.Unmarshal(obj[root], &fields) != nil {
				return invalid()
			}
			if _, exists := fields[fmt.Sprintf("$0x%08x", e.hash)]; !exists {
				return invalid()
			}
		}
		if !expect(']') {
			return invalid()
		}
	}
	if !expect('}') {
		return invalid()
	}
	skip()
	if pos != len(data) {
		return invalid()
	}
	return nil
}
