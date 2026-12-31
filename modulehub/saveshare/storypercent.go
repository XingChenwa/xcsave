package saveshare

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	jsavStatsSection = 0x0635cbd9
	statFloatGroup   = "$0x0d49085d"
	statBaseTable    = "$0x50983a95"
	statQualTable    = "$0x592f1d24"
	statOwnerTable   = "$0xe93457ea"
	statBaseIndex    = "$0x92f37a48"
	statQualIndex    = "$0x4d20ff5b"
	statOwnerIndex   = "$0x46be9d78"
	statValue        = "$0x450ce2f0"
)

var (
	gtaTitleID    = map[string]bool{"PPSA01547": true, "PPSA38500": true, "PPSA29660": true}
	percentSuffix = regexp.MustCompile(` \(\d{1,3}%\)$`)
	storyFileName = regexp.MustCompile(`(?i)^(sarc[0-9]{4}|memory\.dat)$`)
)

// RequireReadableStory accepts GTA VI story files that start with JSAV or ASAV.
// Community shares still use ReadZip and require JSAV.
func RequireReadableStory(slot Slot) error {
	if !gtaTitleID[strings.ToUpper(strings.TrimSpace(slot.TitleID))] {
		return nil
	}
	for name, data := range slot.Files {
		if !storyFileName.MatchString(path.Base(name)) {
			continue
		}
		if bytes.HasPrefix(data, []byte("JSAV")) || bytes.HasPrefix(data, []byte("ASAV")) {
			continue
		}
		return fmt.Errorf("存档不是可读取的 JSAV 或 ASAV 文件")
	}
	return nil
}

var (
	progressBase  = joaat("totalprogressmade")
	progressStory = joaat("story")
	progressOwner = joaat("story000")
)

// WithStoryPercent appends the load-menu story percentage when the decrypted
// GTA VI save records it. The game shows that figure rounded to a whole number,
// for example "芝麻开门 (57%)". Other games and unreadable files keep progress.
func WithStoryPercent(titleID, progress string, story []byte) string {
	if !gtaTitleID[strings.ToUpper(strings.TrimSpace(titleID))] || percentSuffix.MatchString(progress) {
		return progress
	}
	percent, ok := StoryPercent(story)
	if !ok {
		return progress
	}
	text := fmt.Sprintf("%d%%", percent)
	if progress != "" {
		text = progress + " (" + text + ")"
	}
	if utf8.RuneCountInString(text) > 120 {
		return progress
	}
	return text
}

// StoryPercent reads totalprogressmade.story from a JSAV v3 story save and
// rounds it the way the load menu does. A missing or invalid value returns false.
func StoryPercent(data []byte) (int, bool) {
	block, ok := jsavSection(data, jsavStatsSection)
	if !ok {
		return 0, false
	}
	section, ok := statsSection(block)
	if !ok {
		return 0, false
	}
	value, ok := storyStat(section)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 100.5 {
		return 0, false
	}
	percent := int(math.Round(value))
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	return percent, true
}

func storyPayload(files map[string][]byte) []byte {
	for name, data := range files {
		if storyFileName.MatchString(path.Base(name)) && len(data) >= 4 && string(data[:4]) == "JSAV" {
			return data
		}
	}
	return nil
}

func jsavSection(data []byte, want uint32) ([]byte, bool) {
	if len(data) < 16 || string(data[:4]) != "JSAV" || binary.LittleEndian.Uint32(data[4:]) != 3 {
		return nil, false
	}
	count := int(binary.LittleEndian.Uint32(data[8:])) + int(binary.LittleEndian.Uint32(data[12:]))
	if count < 1 || count > 10000 || 16+20*count > len(data) {
		return nil, false
	}
	for i := 0; i < count; i++ {
		entry := data[16+20*i:]
		hash := binary.LittleEndian.Uint32(entry)
		offset := int(binary.LittleEndian.Uint32(entry[12:]))
		size := int(binary.LittleEndian.Uint32(entry[16:]))
		if hash != want || size <= 0 || offset < 16+20*count || offset > len(data) || size > len(data)-offset {
			continue
		}
		return data[offset : offset+size], true
	}
	return nil, false
}

func statsSection(block []byte) (map[string]any, bool) {
	var doc map[string]any
	if json.Unmarshal(block, &doc) != nil {
		return nil, false
	}
	for _, root := range []string{"$0x7a47cb05", "$0x24d043f2"} {
		inner, _ := doc[root].(map[string]any)
		if section, ok := inner["$0x0635cbd9"].(map[string]any); ok {
			return section, true
		}
	}
	if section, ok := doc["$0x0635cbd9"].(map[string]any); ok {
		return section, true
	}
	return nil, false
}

func storyStat(section map[string]any) (float64, bool) {
	base, okBase := hashIndex(section[statBaseTable], progressBase)
	qual, okQual := hashIndex(section[statQualTable], progressStory)
	owner, okOwner := hashIndex(section[statOwnerTable], progressOwner)
	group, _ := section[statFloatGroup].(map[string]any)
	if !okBase || !okQual || !okOwner || group == nil {
		return 0, false
	}
	bases, quals, owners, values := dataArray(group[statBaseIndex]), dataArray(group[statQualIndex]), dataArray(group[statOwnerIndex]), dataArray(group[statValue])
	if len(bases) == 0 || len(bases) != len(quals) || len(bases) != len(owners) || len(bases) != len(values) {
		return 0, false
	}
	for i := range bases {
		if intIndex(bases[i]) == base && intIndex(quals[i]) == qual && intIndex(owners[i]) == owner {
			value, ok := values[i].(float64)
			return value, ok
		}
	}
	return 0, false
}

func hashIndex(raw any, want uint32) (int, bool) {
	for i, item := range dataArray(raw) {
		if hash, ok := asUint32(item); ok && hash == want {
			return i, true
		}
	}
	return 0, false
}

func dataArray(raw any) []any {
	if list, ok := raw.([]any); ok {
		return list
	}
	if obj, ok := raw.(map[string]any); ok {
		if list, ok := obj["$data"].([]any); ok {
			return list
		}
	}
	return nil
}

func intIndex(raw any) int {
	n, ok := asUint32(raw)
	if !ok {
		return -1
	}
	return int(n)
}

func asUint32(raw any) (uint32, bool) {
	switch v := raw.(type) {
	case float64:
		if v < 0 || v > math.MaxUint32 || v != math.Trunc(v) {
			return 0, false
		}
		return uint32(v), true
	case json.Number:
		n, err := v.Int64()
		if err != nil || n < 0 || n > math.MaxUint32 {
			return 0, false
		}
		return uint32(n), true
	default:
		return 0, false
	}
}

func joaat(name string) uint32 {
	var h uint32
	for i := 0; i < len(name); i++ {
		h += uint32(name[i])
		h += h << 10
		h ^= h >> 6
	}
	h += h << 3
	h ^= h >> 11
	h += h << 15
	return h
}
