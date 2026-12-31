package xcengine

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const maxZipFiles = 512

// Slot is one story slot file inside the opened save (memory.dat / SARCxxxx).
type Slot struct {
	Name     string
	Original []byte
	Bytes    []byte
	Source   string
}

func (s *Slot) Size() int      { return len(s.Bytes) }
func (s *Slot) Modified() bool { return !bytes.Equal(s.Bytes, s.Original) }

// SlotInfo is the JSON shape returned to the frontend for each slot.
type SlotInfo struct {
	File      string `json:"file"`
	Inner     string `json:"inner"`
	Name      string `json:"name"`
	Label     string `json:"label"`
	Progress  string `json:"progress"`
	SaveTitle string `json:"saveTitle"`
	Size      int    `json:"size"`
	Modified  bool   `json:"modified"`
}

// Bookmark is a saved player position (session manifest "bookmarks").
type Bookmark struct {
	Name string
	XYZ  []any
}

// zipEntry keeps one original archive member so exporting a zip save can
// reproduce the container: same entry order, compression method, timestamp and
// unmodified bytes (chives.dat, chives.json, param.sfo, keystone, ...).
type zipEntry struct {
	Name     string
	Method   uint16
	Modified time.Time
	Mode     fs.FileMode
	IsDir    bool
	Slot     *Slot
	Data     []byte
}

// Session is an opened save file (zip or single slot) with its member files.
type Session struct {
	Path        string
	Name        string
	IsZip       bool
	Slots       []*Slot
	Members     map[string][]byte
	MemberNames []string
	zipEntries  []zipEntry
	Bookmarks   []Bookmark
}

func (s *Session) bookmark(name string) ([]any, bool) {
	for _, bm := range s.Bookmarks {
		if bm.Name == name {
			return bm.XYZ, true
		}
	}
	return nil, false
}

func (s *Session) setBookmark(name string, xyz []any) {
	copied := append([]any(nil), xyz...)
	for i := range s.Bookmarks {
		if s.Bookmarks[i].Name == name {
			s.Bookmarks[i].XYZ = copied
			return
		}
	}
	s.Bookmarks = append(s.Bookmarks, Bookmark{Name: name, XYZ: copied})
}

func (s *Session) deleteBookmark(name string) {
	for i := range s.Bookmarks {
		if s.Bookmarks[i].Name == name {
			s.Bookmarks = append(s.Bookmarks[:i], s.Bookmarks[i+1:]...)
			return
		}
	}
}

var sarcPattern = regexp.MustCompile(`(?i)SARC[0-9]{4}`)
var unsafeLeaf = regexp.MustCompile(`[\x00-\x1f<>:"/\\|?*]`)

// SafeLeaf mirrors save_library.dart's safeLeaf.
func SafeLeaf(name string) string {
	clean := strings.ReplaceAll(name, `\`, "/")
	if idx := strings.LastIndex(clean, "/"); idx >= 0 {
		clean = clean[idx+1:]
	}
	clean = unsafeLeaf.ReplaceAllString(clean, "_")
	clean = strings.TrimSpace(clean)
	if clean == "" || clean == "." || clean == ".." {
		return "save.dat"
	}
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return clean
}

// decodeStory recognises the JSAV story container. ASAV / SLAYER wrappers are
// not part of the Go engine yet (the desktop flow edits decrypted JSAVs).
func decodeStory(name string, raw []byte) (*Slot, error) {
	if len(raw) < 4 {
		return nil, nil
	}
	magic := string(raw[:4])
	switch magic {
	case "JSAV":
		if _, err := NewDocument(raw, true); err != nil {
			return nil, err
		}
		return &Slot{Name: name, Original: raw, Bytes: raw, Source: "jsav"}, nil
	case "ASAV":
		return nil, newErr("asav_unsupported", "ASAV 加密存档需要先解密（Go 引擎暂未移植 ASAV）")
	}
	return nil, nil
}

// OpenSession reads a zip (decrypted save pack) or a single JSAV file.
func OpenSession(path string) (*Session, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, newErr("io_error", err.Error())
	}
	session := &Session{
		Path:    path,
		Name:    filepath.Base(path),
		Members: map[string][]byte{},
	}
	isZip := len(raw) > 1 && raw[0] == 'P' && raw[1] == 'K'
	session.IsZip = isZip
	if isZip {
		reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, newErr("invalid_zip", err.Error())
		}
		if len(reader.File) > maxZipFiles {
			return nil, newErr("file_too_large")
		}
		for _, f := range reader.File {
			entry := zipEntry{
				Name:     f.Name,
				Method:   f.Method,
				Modified: f.Modified,
				Mode:     f.Mode(),
				IsDir:    f.FileInfo().IsDir(),
			}
			if entry.IsDir {
				session.zipEntries = append(session.zipEntries, entry)
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, newErr("invalid_zip", err.Error())
			}
			content, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				return nil, newErr("invalid_zip", err.Error())
			}
			// chives.dat is the SLAYER template, not a story slot: keep it as a
			// member so exporting the zip writes it back untouched.
			if strings.EqualFold(SafeLeaf(f.Name), "chives.dat") {
				session.Members[f.Name] = content
				session.MemberNames = append(session.MemberNames, f.Name)
				entry.Data = content
				session.zipEntries = append(session.zipEntries, entry)
				continue
			}
			slot, err := decodeStory(f.Name, content)
			if err != nil {
				return nil, err
			}
			if slot != nil {
				session.Slots = append(session.Slots, slot)
				entry.Slot = slot
			} else {
				session.Members[f.Name] = content
				session.MemberNames = append(session.MemberNames, f.Name)
				entry.Data = content
			}
			session.zipEntries = append(session.zipEntries, entry)
		}
	} else {
		slot, err := decodeStory(SafeLeaf(path), raw)
		if err != nil {
			return nil, err
		}
		if slot != nil {
			session.Slots = append(session.Slots, slot)
		}
	}
	if len(session.Slots) == 0 {
		return nil, newErr("no_decrypted_saves")
	}
	return session, nil
}

func (s *Session) FindSlot(name string) (*Slot, error) {
	for _, slot := range s.Slots {
		if slot.Name == name || SafeLeaf(slot.Name) == name {
			return slot, nil
		}
	}
	return nil, newErr("no_slot", name)
}

func (s *Session) slotLabel(slot *Slot) (label, progress, saveTitle string) {
	parts := strings.Split(slot.Name, "/")
	var sfoName string
	for depth := len(parts) - 1; depth >= 0; depth-- {
		prefix := ""
		if depth > 0 {
			prefix = strings.Join(parts[:depth], "/") + "/"
		}
		for _, candidate := range []string{prefix + "sce_sys/param.sfo", prefix + "param.sfo"} {
			if _, ok := s.Members[candidate]; ok {
				sfoName = candidate
				break
			}
		}
		if sfoName != "" {
			break
		}
	}
	var fields []map[string]string
	if sfoName != "" {
		fields = sfoFields(s.Members[sfoName])
	}
	leaf := SafeLeaf(slot.Name)
	label = leaf
	if m := sarcPattern.FindString(leaf); m != "" {
		label = strings.ToUpper(m)
	}
	for _, f := range fields {
		if f["key"] == "SUBTITLE" && progress == "" {
			progress = f["value"]
			break
		}
	}
	for _, f := range fields {
		if f["key"] == "TITLE" && saveTitle == "" {
			saveTitle = f["value"]
			break
		}
	}
	return label, progress, saveTitle
}

func (s *Session) SlotInfos() []SlotInfo {
	infos := make([]SlotInfo, 0, len(s.Slots))
	for _, slot := range s.Slots {
		label, progress, saveTitle := s.slotLabel(slot)
		leaf := SafeLeaf(slot.Name)
		infos = append(infos, SlotInfo{
			File:      slot.Name,
			Inner:     leaf,
			Name:      leaf,
			Label:     label,
			Progress:  progress,
			SaveTitle: saveTitle,
			Size:      slot.Size(),
			Modified:  slot.Modified(),
		})
	}
	return infos
}

// SFOForSlot returns the param.sfo fields that belong to a slot's folder.
func (s *Session) SFOForSlot(slotName string) []map[string]string {
	parent := ""
	if idx := strings.LastIndex(slotName, "/"); idx >= 0 {
		parent = slotName[:idx+1]
	}
	for name, content := range s.Members {
		if strings.HasSuffix(strings.ToLower(name), "param.sfo") && strings.HasPrefix(name, parent) {
			return sfoFields(content)
		}
	}
	return nil
}
