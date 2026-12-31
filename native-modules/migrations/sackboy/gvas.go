// Sackboy's specific UE4.25 tagged-property format. Other GVAS revisions are not assumed compatible.
package sackboy

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const MaxFile = 24 << 20
const gameClass = "/Script/GingerBread.GingerbreadSaveUser"
const imageClass = "/Script/GingerBread.GingerbreadSaveImageSet"

type formatError struct{ message string }

func (e *formatError) Error() string { return e.message }

type unsupported struct{ message string }

func (e *unsupported) Error() string { return e.message }
func fail(s string)                  { panic(&formatError{s}) }

type gvasEntry struct {
	Path       []string
	Kind       string
	Value      any
	Start, End int
	Reason     string
}
type save struct {
	Role    string
	Entries map[string]gvasEntry
	Order   []string
}
type reader struct {
	data     []byte
	pos, end int
	entries  map[string]gvasEntry
	order    []string
}

func pathKey(p []string) string           { return strings.Join(p, "\x00") }
func child(p []string, s string) []string { return append(append([]string{}, p...), s) }
func (r *reader) take(n int) []byte {
	if n < 0 || n > r.end-r.pos {
		fail(fmt.Sprintf("存档属性超出容器边界（位置 %d）。", r.pos))
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b
}
func width(kind string) int {
	switch kind {
	case "b", "B", "bool":
		return 1
	case "h", "H":
		return 2
	case "i", "I", "f":
		return 4
	case "q", "Q", "d":
		return 8
	}
	fail("未知数值类型。")
	return 0
}
func (r *reader) number(kind string) any {
	b := r.take(width(kind))
	le := binary.LittleEndian
	switch kind {
	case "b":
		return int64(int8(b[0]))
	case "B":
		return uint64(b[0])
	case "h":
		return int64(int16(le.Uint16(b)))
	case "H":
		return uint64(le.Uint16(b))
	case "i":
		return int64(int32(le.Uint32(b)))
	case "I":
		return uint64(le.Uint32(b))
	case "q":
		return int64(le.Uint64(b))
	case "Q":
		return le.Uint64(b)
	case "f":
		return float64(math.Float32frombits(le.Uint32(b)))
	case "d":
		return math.Float64frombits(le.Uint64(b))
	}
	fail("未知数值类型。")
	return nil
}
func (r *reader) i32() int { return int(r.number("i").(int64)) }
func (r *reader) count(maximum int) int {
	n := r.i32()
	if n < 0 || n > maximum {
		fail("存档记录数量异常。")
	}
	return n
}
func (r *reader) text() string {
	n := r.i32()
	if n == 0 {
		return ""
	}
	if n > 65536 || n < -65536 {
		fail("存档字符串长度异常。")
	}
	var s string
	if n > 0 {
		b := r.take(n)
		if !utf8.Valid(b) {
			fail("存档字符串编码未知。")
		}
		s = string(b)
	} else {
		b := r.take(-2 * n)
		units := make([]uint16, -n)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
		for i := 0; i < len(units); i++ {
			u := units[i]
			if u >= 0xd800 && u <= 0xdbff {
				if i+1 == len(units) || units[i+1] < 0xdc00 || units[i+1] > 0xdfff {
					fail("存档 UTF-16 字符串含无效代理项。")
				}
				i++
			} else if u >= 0xdc00 && u <= 0xdfff {
				fail("存档 UTF-16 字符串含无效代理项。")
			}
		}
		s = string(utf16.Decode(units))
	}
	if !strings.HasSuffix(s, "\x00") || strings.Contains(s[:len(s)-1], "\x00") {
		fail("存档字符串缺少结束标记。")
	}
	return s[:len(s)-1]
}
func (r *reader) flag() bool {
	n := r.take(1)[0]
	if n > 1 {
		fail("存档布尔标记异常。")
	}
	return n == 1
}
func (r *reader) guid() {
	if r.flag() {
		r.take(16)
	}
}
func (r *reader) add(path []string, kind string, v any, start, end int, reason string) {
	key := pathKey(path)
	if _, ok := r.entries[key]; ok || len(r.entries) >= 350000 {
		fail("存档属性路径重复或超过容量。")
	}
	r.entries[key] = gvasEntry{append([]string{}, path...), kind, v, start, end, reason}
	r.order = append(r.order, key)
}

type tag struct {
	Path           []string
	Kind           string
	Size           int
	Subtype, Other string
	Boolean        bool
	BoolOffset     int
}

func (r *reader) tag(parent []string) *tag {
	name := r.text()
	if name == "None" {
		return nil
	}
	kind := r.text()
	size, index := r.i32(), r.i32()
	if name == "" || kind == "" || size < 0 || size > r.end-r.pos || index < 0 {
		fail("存档属性头异常。")
	}
	t := &tag{Kind: kind, Size: size}
	switch kind {
	case "StructProperty":
		t.Subtype = r.text()
		r.take(16)
	case "ByteProperty", "EnumProperty", "ArrayProperty", "SetProperty":
		t.Subtype = r.text()
	case "MapProperty":
		t.Subtype = r.text()
		t.Other = r.text()
	case "BoolProperty":
		t.BoolOffset = r.pos
		t.Boolean = r.flag()
	}
	r.guid()
	if index != 0 {
		name += "#" + strconv.Itoa(index)
	}
	t.Path = child(parent, name)
	return t
}
func (r *reader) properties(parent []string) {
	if len(parent) > 28 {
		fail("存档属性嵌套过深。")
	}
	seen := map[string]bool{}
	for {
		t := r.tag(parent)
		if t == nil {
			return
		}
		key := pathKey(t.Path)
		if seen[key] {
			fail("存档结构包含重复属性。")
		}
		seen[key] = true
		start, outerEnd, before := r.pos, r.end, len(r.order)
		if t.Size > outerEnd-start {
			fail("存档属性超出所在结构。")
		}
		r.end = start + t.Size
		func() {
			defer func() {
				if p := recover(); p != nil {
					var e *unsupported
					if err, ok := p.(error); ok && errors.As(err, &e) {
						for _, key := range r.order[before:] {
							delete(r.entries, key)
						}
						r.order = r.order[:before]
						r.pos = r.end
						r.add(t.Path, "opaque", fmt.Sprintf("%d 字节", t.Size), start, r.end, e.message)
					} else {
						panic(p)
					}
				}
			}()
			switch {
			case pathKey(t.Path) == "Data\x00Checksum":
				r.pos = r.end
			case t.Kind == "BoolProperty":
				r.add(t.Path, "bool", t.Boolean, t.BoolOffset, t.BoolOffset+1, "")
			case t.Kind == "ArrayProperty":
				r.array(t.Path, t.Subtype)
			case t.Kind == "MapProperty":
				r.mapping(t.Path, t.Subtype, t.Other)
			case t.Kind == "SetProperty":
				r.mapping(t.Path, t.Subtype, "")
			case t.Kind == "StructProperty":
				r.structure(t.Path, t.Subtype)
			default:
				r.scalar(t.Path, t.Kind, t.Subtype)
			}
			if r.pos != r.end {
				fail("属性内容长度与声明不一致。")
			}
		}()
		r.end = outerEnd
	}
}
func (r *reader) array(path []string, subtype string) {
	n := r.count(200000)
	if subtype == "StructProperty" {
		t := r.tag(nil)
		if t == nil || t.Kind != "StructProperty" {
			fail("结构数组元素类型不符。")
		}
		if t.Size != r.end-r.pos {
			fail("结构数组数据长度不符。")
		}
		for i := 0; i < n; i++ {
			r.structure(child(path, fmt.Sprintf("[%d]", i)), t.Subtype)
		}
	} else {
		for i := 0; i < n; i++ {
			r.scalar(child(path, fmt.Sprintf("[%d]", i)), subtype, "")
		}
	}
}
func (r *reader) mapping(path []string, subtype, other string) {
	if r.count(200000) != 0 {
		panic(&unsupported{"引擎差量删除记录"})
	}
	for i, n := 0, r.count(200000); i < n; i++ {
		item := child(path, fmt.Sprintf("[%d]", i))
		if subtype == "StructProperty" && other == "" {
			r.properties(item)
			continue
		}
		key := child(item, "Key")
		r.scalar(key, subtype, "")
		e := r.entries[pathKey(key)]
		e.Reason = "结构字典键"
		r.entries[pathKey(key)] = e
		if other == "StructProperty" {
			r.properties(child(item, "Value"))
		} else if other != "" {
			r.scalar(child(item, "Value"), other, "")
		}
	}
}

var numberKinds = map[string]string{"IntProperty": "i", "Int8Property": "b", "Int16Property": "h", "Int64Property": "q", "UInt16Property": "H", "UInt32Property": "I", "UInt64Property": "Q", "FloatProperty": "f", "DoubleProperty": "d"}

func (r *reader) scalar(path []string, kind, subtype string) {
	start := r.pos
	num, ok := numberKinds[kind]
	if ok || kind == "ByteProperty" && (subtype == "" || subtype == "None") {
		if !ok {
			num = "B"
		}
		v := r.number(num)
		reason := ""
		if f, ok := v.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
			reason = "引擎特殊浮点值"
			r.add(path, "opaque", fmt.Sprint(f), start, r.pos, reason)
		} else {
			r.add(path, num, v, start, r.pos, reason)
		}
		return
	}
	switch kind {
	case "BoolProperty":
		v := r.flag()
		r.add(path, "bool", v, start, r.pos, "")
	case "NameProperty", "EnumProperty", "ByteProperty", "ObjectProperty", "StrProperty", "SoftObjectProperty":
		v := r.text()
		r.add(path, "name", v, start, r.pos, "引擎标识、枚举或字符串")
	default:
		panic(&unsupported{"未识别的引擎属性类型 " + kind})
	}
}
func (r *reader) structure(path []string, name string) {
	type native struct {
		Kind   string
		Fields []string
	}
	known := map[string]native{"DateTime": {"q", []string{"Ticks"}}, "Timespan": {"q", []string{"Ticks"}}, "Vector": {"f", []string{"X", "Y", "Z"}}, "Rotator": {"f", []string{"Pitch", "Yaw", "Roll"}}, "Vector2D": {"f", []string{"X", "Y"}}, "Quat": {"f", []string{"X", "Y", "Z", "W"}}, "LinearColor": {"f", []string{"R", "G", "B", "A"}}, "Color": {"B", []string{"B", "G", "R", "A"}}}
	if n, ok := known[name]; ok {
		for _, field := range n.Fields {
			start := r.pos
			v := r.number(n.Kind)
			r.add(child(path, field), n.Kind, v, start, r.pos, "")
		}
	} else if strings.EqualFold(name, "guid") {
		start := r.pos
		r.take(16)
		r.add(path, "opaque", "16 字节", start, r.pos, "引擎 GUID")
	} else {
		r.properties(path)
	}
}
func parseGVAS(raw []byte) (out *save, err error) {
	defer func() {
		if p := recover(); p != nil {
			switch e := p.(type) {
			case *formatError:
				err = e
			case *unsupported:
				err = e
			default:
				panic(p)
			}
		}
	}()
	if len(raw) < 32 || len(raw) > MaxFile {
		fail("游戏文件大小超出支持范围。")
	}
	r := &reader{data: raw, end: len(raw), entries: map[string]gvasEntry{}}
	if !bytes.Equal(r.take(4), []byte("GVAS")) || r.i32() != 2 {
		fail("游戏文件不是支持的 GVAS 2 格式。")
	}
	packageVersion := r.i32()
	major := r.number("H").(uint64)
	minor := r.number("H").(uint64)
	patch := r.number("H").(uint64)
	r.take(4)
	if packageVersion != 518 || major != 4 || minor != 25 || patch != 1 || r.text() != "++UE4+Release-4.25" {
		fail("游戏存档版本未适配，请导入本游戏 PS5 存档。")
	}
	if r.i32() != 3 {
		fail("存档自定义版本格式未知。")
	}
	r.take(r.count(4096) * 20)
	kind := r.text()
	role := "game"
	if kind == imageClass {
		role = "images"
	} else if kind != gameClass {
		fail("此 GVAS 属于其他游戏或未支持的槽位。")
	}
	header := r.tag(nil)
	if role == "images" && header == nil {
		if !bytes.Equal(r.take(4), make([]byte, 4)) || r.pos != r.end {
			fail("空图片集合结束标记异常。")
		}
		return &save{role, r.entries, r.order}, nil
	}
	structure := "LoadSaveData"
	if role == "images" {
		structure = "ImageSet"
	}
	if header == nil || pathKey(header.Path) != "Data" || header.Kind != "StructProperty" || header.Subtype != structure {
		fail("游戏存档 Data 根结构不匹配。")
	}
	fileEnd := r.end
	if header.Size > r.end-r.pos {
		fail("Data 根结构越界。")
	}
	r.end = r.pos + header.Size
	if role == "game" {
		r.properties([]string{"Data"})
	} else {
		start := r.pos
		r.take(header.Size)
		r.add([]string{"Data"}, "opaque", header.Size, start, r.pos, "关卡截图或服装缩略图数据")
	}
	if r.pos != r.end {
		fail("Data 根结构长度与声明不一致。")
	}
	r.end = fileEnd
	if r.text() != "None" || !bytes.Equal(r.take(4), make([]byte, 4)) || r.pos != r.end {
		fail("存档结束标记异常。")
	}
	return &save{role, r.entries, r.order}, nil
}
