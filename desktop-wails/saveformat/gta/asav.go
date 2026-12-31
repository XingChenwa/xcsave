// Package gta implements local GTA VI story-container conversion, adapted from
// the owner's xcsaveps5 ASAV codec. See README.md for attribution and limits.
package gta

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

const headerSize = 0x170
const maxSize = 64 * 1024 * 1024
const autoCapacity = 2 * 1024 * 1024

var storyName = regexp.MustCompile(`(?i)^(SARC[0-9]{4}|memory\.dat)$`)

func Supports(titleID, name string) bool {
	switch strings.ToUpper(strings.TrimSpace(titleID)) {
	case "PPSA01547", "PPSA38500", "PPSA29660":
		return storyName.MatchString(path.Base(name))
	}
	return false
}

type container struct {
	compressed []byte
	plain      []byte
	slot       string
	end        int
}

func crypt(data []byte) []byte {
	key, _ := hex.DecodeString("76a15074d1daeea87a1d19efac61e8bab3cce5a19658c5f5cb998d2261919eb2")
	iv, _ := hex.DecodeString("6370edc3c58aa56eaac4550b68556e06")
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(data))
	cipher.NewCTR(block, iv).XORKeyStream(out, data)
	return out
}

func decodeContainer(data []byte, name string, version int) (container, error) {
	var c container
	fail := func() (container, error) { return c, errors.New("ASAV 模板或来源的封装校验失败") }
	if len(data) < headerSize+48 || len(data) > maxSize || string(data[:4]) != "ASAV" {
		return fail()
	}
	u32 := func(at int) int { return int(binary.LittleEndian.Uint32(data[at:])) }
	if u32(4) != version || u32(8) != 1 || u32(12) != 3 || u32(16) != 0x180 || u32(20) != headerSize {
		return fail()
	}
	compressed, plain, end := u32(0x18)-headerSize, u32(0x1c)-headerSize, u32(0x168)
	if compressed < 1 || plain < 16 || plain > maxSize || end < headerSize+48 || end > len(data) || (end-headerSize-32)%16 != 0 {
		return fail()
	}
	if headerChecksum(data) != binary.LittleEndian.Uint32(data[0x160:]) || subtle.ConstantTimeCompare(integrityTag(data[:end-32]), data[end-32:end]) != 1 {
		return fail()
	}
	name = path.Base(name)
	auto := strings.EqualFold(name, "memory.dat")
	c.slot = string(bytes.SplitN(data[0x128:0x148], []byte{0}, 2)[0])
	c.end = end
	if auto {
		if len(data) != autoCapacity || c.slot != "SARC0015" {
			return c, errors.New("自动存档模板的槽位标识或 2 MiB 容量不匹配")
		}
	} else {
		if !storyName.MatchString(name) || !strings.EqualFold(c.slot, name) || len(bytes.Trim(data[end:], "\x00")) != 0 {
			return c, errors.New("手动存档名称、内部槽位标识或容量不匹配")
		}
	}
	body := crypt(data[headerSize : end-32])
	pad := int(body[len(body)-1])
	if pad < 1 || pad > 16 || !bytes.Equal(body[len(body)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return fail()
	}
	body = body[:len(body)-pad]
	if len(body) != compressed {
		return fail()
	}
	decoded, err := decompress(body, plain)
	if err != nil {
		return c, err
	}
	if err = ValidateJSAV(decoded); err != nil {
		return c, err
	}
	c.compressed, c.plain = body, decoded
	return c, nil
}

// Decode validates the actual source name, wrapper checksum, integrity tag and
// indexed JSAV blocks before returning a copy of the plain game payload.
func Decode(data []byte, name string) ([]byte, error) {
	if len(data) >= 4 && string(data[:4]) == "JSAV" {
		if err := ValidateJSAV(data); err != nil {
			return nil, err
		}
		return bytes.Clone(data), nil
	}
	c, err := decodeContainer(data, name, 1)
	if err != nil {
		return nil, err
	}
	return c.plain, nil
}

// Convert uses the destination's untouched template. Headers, slot identity and
// autosave tail belong to that destination; only the validated JSAV is imported.
func Convert(source, template []byte, sourceName, targetName string) ([]byte, error) {
	if !storyName.MatchString(path.Base(sourceName)) || !storyName.MatchString(path.Base(targetName)) {
		return nil, errors.New("此文件不是受支持的 GTA VI 剧情槽")
	}
	plain, err := Decode(source, sourceName)
	if err != nil {
		return nil, fmt.Errorf("来源存档：%w", err)
	}
	if len(template) >= 4 && string(template[:4]) == "JSAV" {
		if err = ValidateJSAV(template); err != nil {
			return nil, fmt.Errorf("目标模板：%w", err)
		}
		return plain, nil
	}
	return encodeContainer(plain, template, targetName, 1)
}

// PC v2 uses the same validated JSAV representation as v1. Dispatch the
// version explicitly so the console import/export paths remain v1 only.
func DecodePCV2(data []byte, name string) ([]byte, error) {
	c, err := decodeContainer(data, name, 2)
	return c.plain, err
}

func EncodePCV2(plain, template []byte, name string) ([]byte, error) {
	if err := ValidateJSAV(plain); err != nil {
		return nil, err
	}
	return encodeContainer(plain, template, name, 2)
}

// ImportPCV2 authenticates both containers through the existing codec. Only
// story data and its display metadata move; destination slot identity stays.
func ImportPCV2(source, template []byte, sourceName, targetName string, now int64) ([]byte, error) {
	plain, err := Decode(source, sourceName)
	if err != nil {
		return nil, fmt.Errorf("来源存档：%w", err)
	}
	if _, err = decodeContainer(template, targetName, 2); err != nil {
		return nil, fmt.Errorf("目标模板：%w", err)
	}
	var compressed []byte
	when := uint64(max(now, int64(0)))
	targetTime := binary.LittleEndian.Uint64(template[0x20:0x28])
	if targetTime == ^uint64(0) {
		return nil, errors.New("目标存档时间无效")
	}
	when = max(when, targetTime+1)
	wrapped := len(source) >= headerSize && string(source[:4]) == "ASAV"
	if wrapped {
		c, e := decodeContainer(source, sourceName, 1)
		if e != nil {
			return nil, e
		}
		compressed = c.compressed
		stamp := binary.LittleEndian.Uint64(source[0x20:0x28])
		if stamp == ^uint64(0) {
			return nil, errors.New("来源存档时间无效")
		}
		when = max(when, stamp+1)
	}
	return encodeContainerDetails(plain, template, targetName, 2, compressed, func(head []byte) {
		if wrapped {
			copy(head[0x28:0x128], source[0x28:0x128])
			copy(head[0x154:0x158], source[0x154:0x158])
		}
		binary.LittleEndian.PutUint64(head[0x20:0x28], when)
	})
}

func encodeContainer(plain, template []byte, targetName string, version int) ([]byte, error) {
	return encodeContainerDetails(plain, template, targetName, version, nil, nil)
}

func encodeContainerDetails(plain, template []byte, targetName string, version int, sourceCompressed []byte, display func([]byte)) ([]byte, error) {
	c, err := decodeContainer(template, targetName, version)
	if err != nil {
		return nil, fmt.Errorf("目标模板：%w", err)
	}
	compressed := c.compressed
	if sourceCompressed != nil {
		compressed = sourceCompressed
	} else if !bytes.Equal(c.plain, plain) {
		compressed = compress(plain)
	}
	check, err := decompress(compressed, len(plain))
	if err != nil || !bytes.Equal(check, plain) {
		return nil, errors.New("转换后的压缩数据未通过校验")
	}
	pad := 16 - len(compressed)%16
	padded := make([]byte, len(compressed)+pad)
	copy(padded, compressed)
	copy(padded[len(compressed):], bytes.Repeat([]byte{byte(pad)}, pad))
	encoded := crypt(padded)
	head := bytes.Clone(template[:headerSize])
	if display != nil {
		display(head)
	}
	binary.LittleEndian.PutUint32(head[0x18:], uint32(headerSize+len(compressed)))
	binary.LittleEndian.PutUint32(head[0x1c:], uint32(headerSize+len(plain)))
	binary.LittleEndian.PutUint32(head[0x168:], uint32(headerSize+len(encoded)+32))
	binary.LittleEndian.PutUint32(head[0x160:], headerChecksum(head))
	out := append(head, encoded...)
	out = append(out, integrityTag(out)...)
	if strings.EqualFold(path.Base(targetName), "memory.dat") {
		if len(out) > autoCapacity {
			return nil, errors.New("转换后的存档超过自动槽 2 MiB 容量，未写入")
		}
		out = append(out, template[len(out):autoCapacity]...)
	} else if c.end < len(template) {
		if len(out) > len(template) {
			return nil, errors.New("转换后的存档超过原手动槽容量，未写入")
		}
		out = append(out, make([]byte, len(template)-len(out))...)
	}
	roundTrip, err := decodeContainer(out, targetName, version)
	if err != nil || !bytes.Equal(roundTrip.plain, plain) {
		return nil, errors.New("转换结果的封装或还原校验失败，未写入")
	}
	return out, nil
}
