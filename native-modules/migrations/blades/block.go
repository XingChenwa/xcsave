// Ordinary bounded LZ4 decoding, preserving each byte's literal origin.
package blades

import (
	"encoding/binary"
	"fmt"
)

func decode(block []byte, limit int, track bool) ([]byte, []uint32, error) {
	cursor := 0
	data := make([]byte, 0, limit)
	var sources []uint32
	if track {
		sources = make([]uint32, 0, limit)
	}
	size := func(n int) (int, error) {
		if n == 15 {
			for {
				if cursor == len(block) {
					return 0, fmt.Errorf("LZ4 长度字段截断。")
				}
				extension := int(block[cursor])
				cursor++
				if n > limit-extension {
					return 0, fmt.Errorf("LZ4 长度超出限制。")
				}
				n += extension
				if extension != 255 {
					break
				}
			}
		}
		return n, nil
	}
	for cursor < len(block) {
		token := block[cursor]
		cursor++
		literals, e := size(int(token >> 4))
		if e != nil {
			return nil, nil, e
		}
		if literals > len(block)-cursor || literals > limit-len(data) {
			return nil, nil, fmt.Errorf("LZ4 字面量超出区块。")
		}
		end := cursor + literals
		data = append(data, block[cursor:end]...)
		if track {
			for i := cursor; i < end; i++ {
				sources = append(sources, uint32(i))
			}
		}
		cursor = end
		if cursor == len(block) {
			if literals < 5 || len(data) != limit {
				return nil, nil, fmt.Errorf("LZ4 区块结尾或解压长度异常。")
			}
			return data, sources, nil
		}
		if cursor > len(block)-2 {
			return nil, nil, fmt.Errorf("LZ4 匹配距离字段截断。")
		}
		distance := int(binary.LittleEndian.Uint16(block[cursor:]))
		cursor += 2
		n, e := size(int(token & 15))
		if e != nil {
			return nil, nil, e
		}
		n += 4
		if distance < 1 || distance > len(data) || n > limit-len(data) {
			return nil, nil, fmt.Errorf("LZ4 匹配范围超出区块。")
		}
		for i := 0; i < n; i++ {
			start := len(data) - distance
			data = append(data, data[start])
			if track {
				sources = append(sources, sources[start])
			}
		}
	}
	return nil, nil, fmt.Errorf("LZ4 区块缺少结束序列。")
}
