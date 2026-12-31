package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"

	"xcsavebeta/pcsaves"
	"xcsavebeta/saveformat/gta"
)

// Xbox's descriptive Save Game Header is a separate 296-byte blob. Its
// signed-byte Jenkins checksums follow the existing documented container
// layout; cryptographic validation remains in the existing gta codec.
func vodkaJenkins(data []byte, seed uint32) uint32 {
	h := seed
	for _, b := range data {
		h += uint32(int32(int8(b)))
		h += h << 10
		h ^= h >> 6
	}
	h += h << 3
	h ^= h >> 11
	return h + h<<15
}

func vodkaGameHeader(data []byte) ([]byte, error) {
	slot := pcsaves.ASAVSlot(data)
	if pcsaves.ASAVVersion(data) != 2 || slot == "" || len(data) < 0x190 || int(binary.LittleEndian.Uint32(data[0x168:])) != len(data) {
		return nil, errors.New("VODKA ASAV 版本或长度无效")
	}
	if _, err := gta.DecodePCV2(data, slot); err != nil {
		return nil, err
	}
	h := make([]byte, 0x128)
	binary.LittleEndian.PutUint32(h, 6)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(data)))
	binary.LittleEndian.PutUint32(h[8:], vodkaJenkins(data, 0))
	copy(h[0x10:0x18], data[0x20:0x28])
	copy(h[0x18:0x1c], data[0x154:0x158])
	copy(h[0x1c:0x24], data[0x18:0x20])
	copy(h[0x24:0x124], data[0x28:0x128])
	var sum uint32
	for _, span := range [][2]int{{0x10, 0x18}, {0x24, 0x124}, {0x18, 0x1c}, {0x1c, 0x20}, {0x20, 0x24}, {8, 12}} {
		sum = vodkaJenkins(h[span[0]:span[1]], sum)
	}
	binary.LittleEndian.PutUint32(h[12:], sum)
	return h, nil
}

func vodkaManifest(data []byte) ([]string, error) {
	var fields []string
	for len(data) > 0 {
		if len(data) < 4 || len(fields) >= 4 {
			return nil, errors.New("VODKA manifest 无效")
		}
		n := int(binary.LittleEndian.Uint32(data))
		data = data[4:]
		if n > 4096 || n > len(data) || !utf8.Valid(data[:n]) {
			return nil, errors.New("VODKA manifest 无效")
		}
		fields = append(fields, string(data[:n]))
		data = data[n:]
	}
	if len(fields) != 4 || fields[0] == "" || fields[2] == fields[3] ||
		(fields[2] != "Save Game Data" && fields[3] != "Save Game Data") ||
		(fields[2] != "Save Game Header" && fields[3] != "Save Game Header") {
		return nil, errors.New("模板须包含一个完整剧情版本的数据与配套头部")
	}
	return fields, nil
}

func vodkaVersionParts(files map[string][]byte) ([]byte, string, int, error) {
	if len(files) != 4 || !bytes.Equal(files["blobs"], []byte{2, 0, 0, 0}) {
		return nil, "", 0, errors.New("VODKA 版本配套文件不完整")
	}
	names, err := vodkaManifest(files["manifest"])
	if err != nil {
		return nil, "", 0, err
	}
	index := 0
	if names[2] != "Save Game Data" {
		index = 1
	}
	data, header := files["0"], files["1"]
	if index == 1 {
		data, header = header, data
	}
	expected, err := vodkaGameHeader(data)
	if err != nil {
		return nil, "", 0, err
	}
	if !bytes.Equal(expected, header) || pcsaves.ASAVSlot(data) != names[0] {
		return nil, "", 0, errors.New("VODKA manifest、数据和配套头部不匹配")
	}
	return data, names[0], index, nil
}

func vodkaReplaceVersion(files map[string][]byte, data []byte) (map[string][]byte, error) {
	_, slot, index, err := vodkaVersionParts(files)
	if err != nil {
		return nil, err
	}
	if pcsaves.ASAVSlot(data) != slot {
		return nil, errors.New("转换后的槽位与 VODKA 模板不匹配")
	}
	header, err := vodkaGameHeader(data)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{"manifest": bytes.Clone(files["manifest"]), "blobs": bytes.Clone(files["blobs"])}
	if index == 0 {
		out["0"], out["1"] = data, header
	} else {
		out["0"], out["1"] = header, data
	}
	if check, _, _, e := vodkaVersionParts(out); e != nil || !bytes.Equal(check, data) {
		return nil, errors.New("生成的 VODKA 版本未通过回读校验")
	}
	return out, nil
}

func writeVodkaVersionZIP(out io.Writer, files map[string][]byte) error {
	if _, _, _, err := vodkaVersionParts(files); err != nil {
		return err
	}
	w := zip.NewWriter(out)
	for _, name := range []string{"0", "1", "blobs", "manifest"} {
		f, err := w.Create(name)
		if err != nil {
			w.Close()
			return err
		}
		if _, err = f.Write(files[name]); err != nil {
			w.Close()
			return err
		}
	}
	return w.Close()
}
