package saveshare

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Public PC packages contain only story payloads. Native account/container
// metadata and launcher files are never part of the exchange format.
const PCManifest = "xcsave-pc.json"

var pcStoryName = regexp.MustCompile(`^SARC[0-9]{4}$`)

type pcManifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	Platform      string `json:"platform"`
	TitleID       string `json:"titleId"`
}

func validatePC(s Slot) error {
	if s.Platform != "pc" || s.TitleID != "GTA6" || len(s.Files) == 0 || len(s.Files) > 64 {
		return fmt.Errorf("请选择包含 1 至 64 个 GTA VI 剧情槽位的 PC 存档")
	}
	total := 0
	for name, data := range s.Files {
		total += len(data)
		if !pcStoryName.MatchString(name) || len(data) < 16 || !bytes.HasPrefix(data, []byte("JSAV")) || total > Limit {
			return fmt.Errorf("PC 分享只接受校验后的剧情槽位，合计最多 64 MB")
		}
	}
	return nil
}

func packPC(s Slot) ([]byte, error) {
	if err := validatePC(s); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	meta, _ := json.Marshal(pcManifest{1, "pc", "GTA6"})
	entries := append([]string{PCManifest}, s.Names()...)
	for _, name := range entries {
		data := s.Files[name]
		if name == PCManifest {
			data = meta
		}
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func readPC(names []string, open func(string) (io.ReadCloser, error), manifestName string) (Slot, error) {
	out := Slot{Platform: "pc", Title: "Grand Theft Auto VI", TitleID: "GTA6", Files: map[string][]byte{}}
	if len(names) < 2 || len(names) > 65 {
		return Slot{}, fmt.Errorf("PC 存档数量无效")
	}
	prefix := path.Dir(manifestName)
	remaining := int64(Limit)
	seen := map[string]bool{}
	for _, name := range names {
		if !safe(name) || path.Dir(name) != prefix || seen[strings.ToLower(name)] {
			return Slot{}, fmt.Errorf("PC 存档包含重复或异常路径")
		}
		seen[strings.ToLower(name)] = true
		leaf := path.Base(name)
		if leaf != PCManifest && !pcStoryName.MatchString(leaf) {
			return Slot{}, fmt.Errorf("PC 存档含有无法识别的附加文件")
		}
		r, err := open(name)
		if err != nil {
			return Slot{}, err
		}
		limit := remaining
		if leaf == PCManifest {
			limit = 1024
		}
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		r.Close()
		if err != nil || int64(len(data)) > limit {
			return Slot{}, fmt.Errorf("PC 存档读取或 CRC 校验失败")
		}
		if leaf == PCManifest {
			var meta pcManifest
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&meta) != nil || decoder.Decode(new(any)) != io.EOF || meta != (pcManifest{1, "pc", "GTA6"}) {
				return Slot{}, fmt.Errorf("不支持的 PC 存档清单")
			}
		} else {
			out.Files[leaf] = data
			remaining -= int64(len(data))
			out.Roots = append(out.Roots, leaf)
		}
	}
	slices.Sort(out.Roots)
	if err := validatePC(out); err != nil {
		return Slot{}, err
	}
	return out, nil
}
