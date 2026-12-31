package gta

import (
	"encoding/binary"
	"errors"
)

// Raw LZ4 blocks, without a length prefix. Bounds always come from the
// authenticated container and are checked before growing the output.
func decompress(src []byte, expected int) ([]byte, error) {
	if expected < 16 || expected > maxSize {
		return nil, errors.New("LZ4 解压大小无效")
	}
	out := make([]byte, 0, expected)
	i := 0
	length := func(base int) (int, error) {
		if base != 15 {
			return base, nil
		}
		for {
			if i >= len(src) {
				return 0, errors.New("LZ4 长度不完整")
			}
			x := int(src[i])
			i++
			base += x
			if base > expected {
				return 0, errors.New("LZ4 数据超过声明长度")
			}
			if x != 255 {
				return base, nil
			}
		}
	}
	for i < len(src) {
		token := src[i]
		i++
		n, err := length(int(token >> 4))
		if err != nil {
			return nil, err
		}
		if n > len(src)-i || n > expected-len(out) {
			return nil, errors.New("LZ4 字面量范围无效")
		}
		out = append(out, src[i:i+n]...)
		i += n
		if i == len(src) {
			break
		}
		if i+2 > len(src) {
			return nil, errors.New("LZ4 偏移不完整")
		}
		distance := int(binary.LittleEndian.Uint16(src[i:]))
		i += 2
		if distance == 0 || distance > len(out) {
			return nil, errors.New("LZ4 偏移无效")
		}
		n, err = length(int(token & 15))
		if err != nil {
			return nil, err
		}
		n += 4
		if n > expected-len(out) {
			return nil, errors.New("LZ4 数据超过声明长度")
		}
		start := len(out) - distance
		for k := 0; k < n; k++ {
			out = append(out, out[start+k])
		}
	}
	if len(out) != expected {
		return nil, errors.New("LZ4 实际大小与声明不一致")
	}
	return out, nil
}

func compress(src []byte) []byte {
	out := make([]byte, 0, len(src)/2)
	var table [1 << 16]int // bounded memory even for incompressible 64 MiB inputs
	index := func(key uint32) uint32 { return (key * 2654435761) >> 16 }
	appendLength := func(n int) {
		for n >= 255 {
			out = append(out, 255)
			n -= 255
		}
		out = append(out, byte(n))
	}
	anchor, i, end, limit := 0, 0, len(src)-5, len(src)-12
	for i < limit {
		key := binary.LittleEndian.Uint32(src[i:])
		bucket := index(key)
		ref := table[bucket] - 1
		table[bucket] = i + 1
		if ref < 0 || i-ref > 65535 || binary.LittleEndian.Uint32(src[ref:]) != key {
			i++
			continue
		}
		for i > anchor && ref > 0 && src[i-1] == src[ref-1] {
			i--
			ref--
		}
		j, r := i+4, ref+4
		for j < end && src[j] == src[r] {
			j++
			r++
		}
		literals, match := i-anchor, j-i-4
		a, b := min(literals, 15), min(match, 15)
		out = append(out, byte(a<<4|b))
		if literals >= 15 {
			appendLength(literals - 15)
		}
		out = append(out, src[anchor:i]...)
		out = binary.LittleEndian.AppendUint16(out, uint16(i-ref))
		if match >= 15 {
			appendLength(match - 15)
		}
		if j-2 > i {
			table[index(binary.LittleEndian.Uint32(src[j-2:]))] = j - 1
		}
		i, anchor = j, j
	}
	literals := len(src) - anchor
	out = append(out, byte(min(literals, 15)<<4))
	if literals >= 15 {
		appendLength(literals - 15)
	}
	return append(out, src[anchor:]...)
}
