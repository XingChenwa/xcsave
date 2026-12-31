package xcengine

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Data holds the generated game tables loaded from <assetsDir>.
type Data struct {
	JSON          map[string]any
	Constants     map[string]any
	Extras        map[string]any
	Zh            map[string]string
	Names         *NameData
	tables        []map[string]any
	cache         map[string]string
	vehicleModels []vehicleModel
}

func readMaybeGzip(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, ".gz") {
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	}
	return raw, nil
}

func readJSONFile(path string) (any, error) {
	if raw, err := os.ReadFile(path + ".xcp"); err == nil {
		return readPortableAsset(raw)
	}
	raw, err := readMaybeGzip(path)
	if err != nil {
		return nil, err
	}
	return parseJSONValue(raw)
}

// LoadData loads game_data.json.gz, the optional catalogues and the engine
// extras (card sets / NPC looks / range rewards / zh labels).
func LoadData(assetsDir string) (*Data, error) {
	data := &Data{Extras: map[string]any{}, Zh: map[string]string{}}
	root, err := readJSONFile(filepath.Join(assetsDir, "game_data.json.gz"))
	if err != nil {
		return nil, newErr("data_missing", "game_data.json.gz: "+err.Error())
	}
	m, ok := root.(map[string]any)
	if !ok {
		return nil, newErr("data_missing", "game_data.json.gz is not an object")
	}
	data.JSON = m
	data.Constants, _ = m["constants"].(map[string]any)
	if data.Constants == nil {
		data.Constants = map[string]any{}
	}
	if list, ok := m["tables"].([]any); ok {
		for _, item := range list {
			if tm, ok := item.(map[string]any); ok {
				data.tables = append(data.tables, tm)
			}
		}
	}
	for _, optional := range []struct {
		file string
		key  string
	}{
		{"garage_catalogue.json.gz", "garageCatalogue"},
		{"combat_catalogue.json.gz", "combatCatalogue"},
	} {
		if value, err := readJSONFile(filepath.Join(assetsDir, optional.file)); err == nil {
			data.JSON[optional.key] = value
		}
	}
	if value, err := readJSONFile(filepath.Join(assetsDir, "editor_art", "catalogue.json")); err == nil {
		data.JSON["editorArt"] = value
	} else {
		data.JSON["editorArt"] = map[string]any{}
	}
	data.Names = loadNameData(nil)
	extrasPath := filepath.Join(assetsDir, "engine_extras.json.gz")
	if value, err := readJSONFile(extrasPath); err == nil {
		if em, ok := value.(map[string]any); ok {
			data.Extras = em
			if zh, ok := em["editorChinese"].(map[string]any); ok {
				for k, v := range zh {
					if s, ok := v.(string); ok {
						data.Zh[strings.ToLower(k)] = s
					}
				}
			}
			if raw, ok := em["nameData"]; ok {
				data.Names = loadNameData(raw)
			}
		}
	}
	return data, nil
}

func (d *Data) Value(module, key string) any {
	mod, ok := d.Constants[module].(map[string]any)
	if !ok {
		return nil
	}
	return mod[key]
}

func (d *Data) Map(module, key string) map[string]any {
	if m, ok := d.Value(module, key).(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func (d *Data) List(module, key string) []any {
	if list, ok := d.Value(module, key).([]any); ok {
		return list
	}
	return []any{}
}

func (d *Data) ExtrasList(key string) []any {
	list, _ := d.Extras[key].([]any)
	return list
}

func (d *Data) ExtrasMap(key string) map[string]any {
	m, _ := d.Extras[key].(map[string]any)
	return m
}

func idKey(hash uint32) string { return strconv.FormatUint(uint64(hash), 10) }

// Name mirrors GameData.name: names.NAMES then stat_names_data.NAMES then hex.
func (d *Data) Name(id uint32) string {
	hash := id & 0xffffffff
	if text, ok := d.Map("names", "NAMES")[idKey(hash)].(string); ok && text != "" {
		return text
	}
	if known, ok := d.Map("stat_names_data", "NAMES")[idKey(hash)].(string); ok {
		return known
	}
	return hashHex(hash)
}

// Key mirrors GameData.key: translate a $0x… save key via hashdb/save_labels.
func (d *Data) Key(key string) string {
	if !strings.HasPrefix(key, "$0x") {
		return key
	}
	hash, err := strconv.ParseUint(strings.TrimPrefix(key, "$0x"), 16, 32)
	if err != nil {
		return key
	}
	key32 := uint32(hash)
	hashdb := d.Map("hashdb_structure_data", "SAVE_KEYS")
	for _, table := range []string{"SAVE_KEYS", "SAVE_SECTIONS", "SAVE_SLOTS"} {
		hashdb = d.Map("hashdb_structure_data", table)
		if label, ok := hashdb[idKey(key32)].(string); ok && label != "" {
			return label
		}
	}
	if extra, ok := d.Map("save_labels_data", "KEYS")[idKey(key32)].([]any); ok && len(extra) > 0 {
		return toString(extra[0])
	}
	return key
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return formatDartDouble(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		return ""
	}
}

// toInt64 converts loose frontend JSON values (float64 / json.Number / string).
func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		if x == float64(int64(x)) {
			return int64(x), true
		}
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n, true
		}
		if f, err := x.Float64(); err == nil && f == float64(int64(f)) {
			return int64(f), true
		}
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func intField(v map[string]any, key string, min, max *int64) (int64, error) {
	value, has := v[key]
	if !has {
		return 0, newErr("bad_value", key)
	}
	parsed, ok := toInt64(value)
	if !ok || (min != nil && parsed < *min) || (max != nil && parsed > *max) {
		return 0, newErr("bad_value", key)
	}
	return parsed, nil
}
