package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"xcsavebeta/pcsaves"
	"xcsavebeta/saveformat/gta"
	"xcsavebeta/sfo"
)

func vodkaKeysPath() string { return filepath.Join(accountDataDir(), "pc", "vodka-keys.json") }
func vodkaKeys() ([]byte, error) {
	r, err := os.OpenRoot(filepath.Dir(vodkaKeysPath()))
	if err != nil {
		return nil, errors.New("请先导入你自己的 VODKA / Xbox 密钥文件")
	}
	defer r.Close()
	b, err := pcReadFile(r, filepath.Base(vodkaKeysPath()))
	if err != nil || len(b) == 0 || len(b) > 1<<20 {
		return nil, errors.New("请先导入你自己的 VODKA / Xbox 密钥文件")
	}
	return b, nil
}
func vodkaContainer(action string, original, edited []byte) ([]byte, error) {
	slot := pcsaves.ASAVSlot(original)
	if slot == "" || pcsaves.ASAVVersion(original) != 2 {
		return nil, errors.New("请选择受支持的 Xbox ASAV v2 存档")
	}
	switch action {
	case "decode":
		return gta.DecodePCV2(original, slot)
	case "encode":
		return gta.EncodePCV2(edited, original, slot)
	default:
		return nil, errors.New("不支持的本地存档操作")
	}
}
func vodkaEditorMetadata(r PCSaveRecord) ([]byte, error) {
	fields := map[string]sfo.Field{
		"TITLE_ID": sfoUTF8Field(sfo.Field{}, r.EditorTitle),
		"TITLE":    sfoUTF8Field(sfo.Field{}, "GTA VI"),
		"SUBTITLE": sfoUTF8Field(sfo.Field{}, "VODKA · "+r.Slot.Number),
	}
	return rebuildSFO([]byte{0, 'P', 'S', 'F', 1, 1, 0, 0}, &sfo.File{Fields: fields})
}
func writeVodkaEditorCopy(files, root string, r PCSaveRecord, plain []byte) error {
	if len(r.vodkaSource) == 0 || len(plain) < 4 || string(plain[:4]) != "JSAV" {
		return errors.New("VODKA 副本材料不完整")
	}
	image := filepath.Join(files, "editor", "image-000", "pc-save")
	if err := os.MkdirAll(filepath.Join(image, "sce_sys"), 0700); err != nil {
		return err
	}
	meta, err := vodkaEditorMetadata(r)
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{
		filepath.Join(image, "sce_sys", "param.sfo"): meta,
		filepath.Join(files, pcEditorFile(r)):        plain,
		filepath.Join(files, "vodka-original.asav"):  r.vodkaSource,
	} {
		if err = os.WriteFile(name, data, 0600); err != nil {
			return err
		}
	}
	for name, data := range map[string][]byte{"vodka-import.asav": r.vodkaSeed, "vodka-version-template.zip": r.vodkaTemplate} {
		if len(data) > 0 {
			if err = os.WriteFile(filepath.Join(files, name), data, 0600); err != nil {
				return err
			}
		}
	}
	return writeRawWorkspaceManifest(filepath.Join(files, "editor"), pcEditorManifest(root, r))
}
func readVodkaEditorCopy(files string, r PCSaveRecord) ([]byte, error) {
	root, err := os.OpenRoot(files)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	original, err := pcReadFile(root, "vodka-original.asav")
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(original)) != r.Vodka.Digest {
		return nil, errors.New("VODKA 原始容器副本已变化，请重新打开")
	}
	if r.Vodka.ImportDigest != "" {
		seed, e := pcReadFile(root, "vodka-import.asav")
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(seed)) != r.Vodka.ImportDigest {
			return nil, errors.New("PS5 导入副本已变化，请重新导入")
		}
		original = seed
	}
	name := pcEditorFile(r)
	edited, err := pcReadFile(root, name)
	if err != nil {
		return nil, err
	}
	meta, err := pcReadFile(root, filepath.Join(filepath.Dir(name), "sce_sys", "param.sfo"))
	if err != nil {
		return nil, err
	}
	expected, err := vodkaEditorMetadata(r)
	if err != nil {
		return nil, err
	}
	if sha256.Sum256(meta) != sha256.Sum256(expected) {
		return nil, errors.New("编辑工作区的游戏信息已变化，请重新打开")
	}
	manifest, err := pcReadFile(root, filepath.Join("editor", "workspace.json"))
	if err != nil {
		return nil, err
	}
	var m RawWorkspaceManifest
	if json.Unmarshal(manifest, &m) != nil || m.ID != r.ID || m.Host != "pc" || !m.LocalOnly {
		return nil, errors.New("VODKA 编辑工作区清单已变化")
	}
	return vodkaContainer("encode", original, edited)
}
