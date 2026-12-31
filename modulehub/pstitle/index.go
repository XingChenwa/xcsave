// Package pstitle provides an offline Title ID -> game-name index derived from
// andshrew/PlayStation-Titles (MIT). The embedded snapshot covers PS4 and PS5.
package pstitle

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"sort"
	"strings"
	"sync"
)

//go:embed data/ps_titles.tsv.gz
var titleData []byte

// License is the upstream MIT license text, embedded so binaries carry it too.
//
//go:embed LICENSE
var License string

type Title struct {
	ID        string
	Name      string
	Region    string
	Platform  string
	ConceptID string
}

var (
	once    sync.Once
	index   map[string]Title
	loadErr error
)

// Lookup resolves PPSA01547, PPSA01547_00, CUSA00001 and similar identifiers.
func Lookup(titleID string) (Title, bool) {
	once.Do(load)
	if loadErr != nil {
		return Title{}, false
	}
	title, ok := index[normalizeID(titleID)]
	return title, ok
}

func Count() int {
	once.Do(load)
	return len(index)
}

func conceptKey(id string) string {
	id = strings.TrimSpace(id)
	if id == "" || id == "-" || strings.Trim(id, "0") == "" {
		return ""
	}
	return id
}

// SameGame reports whether two Title IDs belong to the same PlayStation
// concept, including regional editions such as PPSA38500 and PPSA01547.
func SameGame(a, b string) bool {
	left, right := normalizeID(a), normalizeID(b)
	if left == "" || right == "" {
		return left == right
	}
	if left == right {
		return true
	}
	first, ok1 := Lookup(left)
	second, ok2 := Lookup(right)
	if !ok1 || !ok2 {
		return false
	}
	key := conceptKey(first.ConceptID)
	return key != "" && key == conceptKey(second.ConceptID) && first.Platform == second.Platform
}

// Regional returns every indexed Title ID that shares the same concept and
// platform as titleID. Unknown IDs yield an empty list.
func Regional(titleID string) []Title {
	base, ok := Lookup(titleID)
	if !ok {
		return nil
	}
	key := conceptKey(base.ConceptID)
	if key == "" {
		return []Title{base}
	}
	once.Do(load)
	out := make([]Title, 0)
	for _, title := range index {
		if conceptKey(title.ConceptID) == key && title.Platform == base.Platform {
			out = append(out, title)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// LoadError reports a malformed embedded snapshot; it is nil in normal builds.
func LoadError() error {
	once.Do(load)
	return loadErr
}

func normalizeID(raw string) string {
	id := strings.TrimSpace(raw)
	if cut := strings.IndexByte(id, '_'); cut > 0 {
		id = id[:cut]
	}
	return strings.ToUpper(id)
}

func load() {
	index = make(map[string]Title)
	reader, err := gzip.NewReader(bytes.NewReader(titleData))
	if err != nil {
		loadErr = fmt.Errorf("open embedded PS title index: %w", err)
		return
	}
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	first := true
	for scanner.Scan() {
		line := scanner.Text()
		if first {
			first = false
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 5 || parts[0] == "" {
			loadErr = fmt.Errorf("malformed embedded PS title row")
			return
		}
		index[strings.ToUpper(parts[0])] = Title{
			ID:        parts[0],
			Name:      parts[1],
			Region:    parts[2],
			Platform:  parts[3],
			ConceptID: parts[4],
		}
	}
	if err := scanner.Err(); err != nil {
		loadErr = fmt.Errorf("read embedded PS title index: %w", err)
	}
}
