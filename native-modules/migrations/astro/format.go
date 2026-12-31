// Package astro preserves the existing textual save grammar and opaque padding.
package astro

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const Size = 2 * 1024 * 1024
const commonOffset = 0x60000

var token = regexp.MustCompile(`<(/?)([A-Za-z0-9_][A-Za-z0-9_.-]{0,95})(/?)>`)
var rootPattern = regexp.MustCompile(`^(?:\r?\n)?<(User[1-3]|Common)>`)
var integer = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)
var largeGap = regexp.MustCompile(`\x00{64,}`)

type node struct {
	Path                       string
	Start, Content, Close, End int
	Compact                    bool
	Children                   int
}
type section struct {
	Offset, End, Limit int
	Residue            []byte
	Root               string
	Nodes              map[string]*node
	Values             map[string]string
	Order              []string
}
type tree struct {
	Raw      []byte
	Sections []*section
	Nodes    map[string]*node
	Values   map[string]string
	Order    []string
}

func blank(b []byte) bool { return len(bytes.Trim(b, " \t\r\n\v\f")) == 0 }
func parseSection(data []byte, offset, boundary int, root string) (*section, error) {
	end := bytes.IndexByte(data[offset:boundary], 0)
	if end < 0 || end > commonOffset {
		return nil, fmt.Errorf("存档区块缺少结束标记，请重新导入完整存档。")
	}
	end += offset
	payload := data[offset:end]
	padding := largeGap.FindIndex(data[end:boundary])
	residueEnd, limit := boundary, boundary
	if padding != nil {
		residueEnd = end + padding[0]
		limit = min(boundary, end+padding[1])
	}
	if residueEnd-end > 8192 {
		return nil, fmt.Errorf("存档区块的填充结构不受支持。")
	}
	residue := bytes.Clone(data[end:residueEnd])
	if len(residue) == 0 {
		residue = []byte{0}
	}
	s := &section{Offset: offset, End: end, Limit: limit, Residue: residue, Root: root, Nodes: map[string]*node{}, Values: map[string]string{}}
	stack := []*node{}
	cursor, roots := 0, 0
	for _, m := range token.FindAllSubmatchIndex(payload, -1) {
		closing := m[3] > m[2]
		tag := string(payload[m[4]:m[5]])
		compact := m[7] > m[6]
		gap := payload[cursor:m[0]]
		if len(stack) == 0 {
			if !blank(gap) || closing || tag != root || roots != 0 {
				return nil, fmt.Errorf("存档区块的根节点无效。")
			}
			roots++
		}
		if closing {
			if compact || len(stack) == 0 || last(stack[len(stack)-1].Path) != tag {
				return nil, fmt.Errorf("进度标签未正确闭合。")
			}
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if n.Children > 0 {
				if !blank(gap) {
					return nil, fmt.Errorf("进度区块含未识别的数据布局。")
				}
			} else {
				// Node offsets are absolute. Slice the original buffer so nonzero-offset profiles retain their text.
				raw := data[n.Content : offset+m[0]]
				if !utf8.Valid(raw) || bytes.ContainsRune(raw, '<') || utf8.RuneCount(raw) > 4096 {
					return nil, fmt.Errorf("进度区块含未识别的字段编码。")
				}
				s.Values[n.Path] = strings.TrimSpace(string(raw))
				s.Order = append(s.Order, n.Path)
			}
			n.Close = offset + m[0]
			n.End = offset + m[1]
		} else {
			if len(stack) >= 12 || len(stack) > 0 && !blank(gap) {
				return nil, fmt.Errorf("存档的字段嵌套结构不受支持。")
			}
			path := tag
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				path = parent.Path + "/" + tag
				parent.Children++
			}
			if s.Nodes[path] != nil {
				return nil, fmt.Errorf("同一路径有重复字段。")
			}
			n := &node{Path: path, Start: offset + m[0], Content: offset + m[1], Close: offset + m[1], End: offset + m[1], Compact: compact}
			s.Nodes[path] = n
			if compact {
				s.Values[path] = ""
				s.Order = append(s.Order, path)
			} else {
				stack = append(stack, n)
			}
		}
		cursor = m[1]
	}
	if len(stack) != 0 || roots == 0 || !blank(payload[cursor:]) {
		return nil, fmt.Errorf("存档区块不完整。")
	}
	return s, nil
}
func last(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }
func parent(path string) string {
	i := strings.LastIndexByte(path, '/')
	if i < 0 {
		return ""
	}
	return path[:i]
}
func parseTree(raw []byte) (*tree, error) {
	if len(raw) != Size {
		return nil, fmt.Errorf("memory.dat 容量应为 2 MiB，请重新导入完整存档。")
	}
	rootAt := func(o int) string {
		m := rootPattern.FindSubmatch(raw[o:])
		if m == nil {
			return ""
		}
		return string(m[1])
	}
	if rootAt(0) != "User1" || rootAt(commonOffset) != "Common" {
		return nil, fmt.Errorf("未识别到宇宙机器人的明文进度文件。")
	}
	type header struct {
		Offset int
		Root   string
	}
	headers := []header{{0, "User1"}, {commonOffset, "Common"}}
	for o := 4096; o < len(raw); o += 4096 {
		r := rootAt(o)
		if (r == "User2" || r == "User3") && raw[o-1] == 0 {
			headers = append(headers, header{o, r})
		}
	}
	sort.Slice(headers, func(i, j int) bool { return headers[i].Offset < headers[j].Offset })
	seen := map[string]bool{}
	d := &tree{Raw: bytes.Clone(raw), Nodes: map[string]*node{}, Values: map[string]string{}}
	for i, h := range headers {
		if seen[h.Root] {
			return nil, fmt.Errorf("检测到重复的游戏槽。")
		}
		seen[h.Root] = true
		boundary := Size
		if i+1 < len(headers) {
			boundary = headers[i+1].Offset
		}
		s, e := parseSection(raw, h.Offset, boundary, h.Root)
		if e != nil {
			return nil, e
		}
		if h.Root != "Common" {
			coin := s.Values[h.Root+"/Common/NumCoin"]
			if !integer.MatchString(coin) || s.Nodes[h.Root+"/Progress"] == nil || s.Nodes[h.Root+"/Level"] == nil {
				return nil, fmt.Errorf("游戏槽缺少金币或关卡结构，请先在游戏中创建进度。")
			}
		} else {
			if _, ok := s.Values["Common/Common/PlayingSaveSlot"]; !ok {
				return nil, fmt.Errorf("共用区缺少槽位信息。")
			}
			if _, ok := s.Values["Common/Common/PlayCount"]; !ok {
				return nil, fmt.Errorf("共用区缺少槽位信息。")
			}
		}
		d.Sections = append(d.Sections, s)
		for p, n := range s.Nodes {
			d.Nodes[p] = n
		}
		for p, v := range s.Values {
			d.Values[p] = v
		}
		d.Order = append(d.Order, s.Order...)
	}
	return d, nil
}

type edit struct{ Path, Value string }
type child struct {
	Name, Value string
	Children    []*child
}

func addChild(root *child, parts []string, value string) {
	if len(parts) == 0 {
		return
	}
	var next *child
	for _, c := range root.Children {
		if c.Name == parts[0] {
			next = c
			break
		}
	}
	if next == nil {
		next = &child{Name: parts[0]}
		root.Children = append(root.Children, next)
	}
	if len(parts) == 1 {
		next.Value = value
	} else {
		addChild(next, parts[1:], value)
	}
}
func render(n *child, depth int) []byte {
	indent := strings.Repeat("\t", depth)
	open, close := "<"+n.Name+">", "</"+n.Name+">\r\n"
	if len(n.Children) == 0 {
		return []byte(indent + open + n.Value + close)
	}
	b := []byte(indent + open + "\r\n")
	for _, c := range n.Children {
		b = append(b, render(c, depth+1)...)
	}
	return append(b, []byte(indent+close)...)
}
func (d *tree) encode(changes []edit) ([]byte, error) {
	if len(changes) == 0 {
		return bytes.Clone(d.Raw), nil
	}
	out := bytes.Clone(d.Raw)
	type patch struct {
		Start, End  int
		Replacement []byte
	}
	for _, s := range d.Sections {
		patches := []patch{}
		additions := map[string]*child{}
		additionOrder := []string{}
		for _, c := range changes {
			if strings.SplitN(c.Path, "/", 2)[0] != s.Root {
				continue
			}
			if _, exists := s.Values[c.Path]; exists {
				n := s.Nodes[c.Path]
				if n.Compact {
					return nil, fmt.Errorf("空记录只能通过已知目录补齐。")
				}
				old := d.Raw[n.Content:n.Close]
				left := len(old) - len(bytes.TrimLeft(old, " \t\r\n\v\f"))
				right := len(bytes.TrimRight(old, " \t\r\n\v\f"))
				patches = append(patches, patch{n.Content + left, n.Content + max(left, right), []byte(c.Value)})
				continue
			}
			p := parent(c.Path)
			for p != "" && s.Nodes[p] == nil {
				p = parent(p)
			}
			if p == "" {
				return nil, fmt.Errorf("新增字段不属于已有游戏槽。")
			}
			if additions[p] == nil {
				additions[p] = &child{}
				additionOrder = append(additionOrder, p)
			}
			parts := strings.Split(strings.TrimPrefix(c.Path, p+"/"), "/")
			addChild(additions[p], parts, c.Value)
		}
		for _, p := range additionOrder {
			n := s.Nodes[p]
			depth := strings.Count(p, "/")
			indent := strings.Repeat("\t", depth)
			fragment := []byte{}
			for _, c := range additions[p].Children {
				fragment = append(fragment, render(c, depth+1)...)
			}
			if n.Compact {
				replacement := concat([]byte("<"+last(p)+">\r\n"), fragment, []byte(indent+"</"+last(p)+">"))
				patches = append(patches, patch{n.Start, n.End, replacement})
			} else {
				insert := n.Close
				for insert > n.Content && (d.Raw[insert-1] == ' ' || d.Raw[insert-1] == '\t') {
					insert--
				}
				prefix := []byte{}
				if insert == 0 || d.Raw[insert-1] != '\n' {
					prefix = []byte("\r\n")
				}
				suffix := []byte{}
				if insert == n.Close && depth > 0 {
					suffix = []byte(indent)
				}
				patches = append(patches, patch{insert, insert, concat(prefix, fragment, suffix)})
			}
		}
		if len(patches) == 0 {
			continue
		}
		sort.SliceStable(patches, func(i, j int) bool {
			if patches[i].Start != patches[j].Start {
				return patches[i].Start < patches[j].Start
			}
			if patches[i].End != patches[j].End {
				return patches[i].End < patches[j].End
			}
			return bytes.Compare(patches[i].Replacement, patches[j].Replacement) < 0
		})
		payload := []byte{}
		cursor := s.Offset
		for _, p := range patches {
			if cursor > p.Start {
				return nil, fmt.Errorf("字段编辑互相冲突，请撤销后重试。")
			}
			payload = append(payload, d.Raw[cursor:p.Start]...)
			payload = append(payload, p.Replacement...)
			cursor = p.End
		}
		payload = append(payload, d.Raw[cursor:s.End]...)
		newEnd := s.Offset + len(payload)
		if newEnd+len(s.Residue) > s.Limit {
			return nil, fmt.Errorf("当前区块没有足够的填充空间，请减少待写入记录。")
		}
		copy(out[s.Offset:newEnd], payload)
		clear(out[newEnd:s.Limit])
		copy(out[newEnd:s.Limit], s.Residue)
	}
	observed, e := parseTree(out)
	if e != nil {
		return nil, e
	}
	expected := map[string]string{}
	for p, v := range d.Values {
		expected[p] = v
	}
	for _, c := range changes {
		expected[c.Path] = c.Value
	}
	for _, c := range changes {
		for p := parent(c.Path); p != ""; p = parent(p) {
			if v, ok := expected[p]; ok && v == "" {
				delete(expected, p)
			}
		}
	}
	if len(expected) != len(observed.Values) {
		return nil, fmt.Errorf("进度核对失败，没有写入文件。")
	}
	for p, v := range expected {
		if got, ok := observed.Values[p]; !ok || got != v {
			return nil, fmt.Errorf("进度核对失败，没有写入文件。")
		}
	}
	return out, nil
}
func concat(parts ...[]byte) []byte {
	out := []byte{}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
