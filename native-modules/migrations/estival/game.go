// Package estival ports the provided Estival Versus growth record parser to Go.
// It is not registered as a released editor until workspace/UI acceptance passes.
package estival

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

const (
	Size         = 0x80000
	recordStart  = 0x18
	recordStride = 0x10d8
	recordCount  = 35
	recordMarker = 0x2c
)

type Record struct{ XP, Level uint32 }
type GameData struct {
	raw     []byte
	records [recordCount]Record
}

func Parse(raw []byte) (*GameData, error) {
	if len(raw) != Size || !bytes.Equal(raw[:4], []byte{0x15, 0, 1, 0}) {
		return nil, fmt.Errorf("进度槽的文件长度或版本头与已知格式不符。")
	}
	if !bytes.Equal(raw[0x10:0x18], bytes.Repeat([]byte{0xff}, 8)) || !zero(raw[len(raw)-4096:]) {
		return nil, fmt.Errorf("进度槽缺少已知的角色表结构。")
	}
	end := recordStart + recordCount*recordStride
	if !zero(raw[end : end+recordMarker+4]) {
		return nil, fmt.Errorf("角色记录表与已知布局不符。")
	}
	g := &GameData{raw: bytes.Clone(raw)}
	for i := range g.records {
		offset := recordStart + i*recordStride
		xp := binary.LittleEndian.Uint32(raw[offset:])
		level := binary.LittleEndian.Uint32(raw[offset+4:])
		marker := binary.LittleEndian.Uint32(raw[offset+recordMarker:])
		if marker != 0xffffffff || xp > 99999999 || level > 49 {
			return nil, fmt.Errorf("角色记录的标记、经验或等级超出已知格式。")
		}
		g.records[i] = Record{xp, level}
	}
	return g, nil
}
func zero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}
func (g *GameData) Records() map[string]Record {
	out := make(map[string]Record, recordCount)
	for i, r := range g.records {
		out[fmt.Sprintf("rank%02d", i+1)] = r
	}
	return out
}
func (g *GameData) Bytes() []byte { return bytes.Clone(g.raw) }
func (g *GameData) Updated(actions map[string]string) (*GameData, error) {
	raw := bytes.Clone(g.raw)
	keys := g.Records()
	for key, action := range actions {
		if _, ok := keys[key]; !ok {
			return nil, fmt.Errorf("角色或成长操作无效。")
		}
		var xp, level uint32
		switch action {
		case "max":
			xp, level = 99999999, 49
		case "reset":
		default:
			return nil, fmt.Errorf("角色或成长操作无效。")
		}
		var index int
		_, e := fmt.Sscanf(key, "rank%02d", &index)
		if e != nil {
			return nil, e
		}
		offset := recordStart + (index-1)*recordStride
		binary.LittleEndian.PutUint32(raw[offset:], xp)
		binary.LittleEndian.PutUint32(raw[offset+4:], level)
	}
	checked, e := Parse(raw)
	if e != nil {
		return nil, e
	}
	return checked, nil
}
