// Package pcsaves manages local, opaque PC save directories. It never interprets
// game payloads or writes individual files into a live slot.
package pcsaves

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var namePattern = regexp.MustCompile("(?i)^SARC[0-9]{4}(~[0-9a-f]{16})?$")
var partPattern = regexp.MustCompile("^(manifest|0|[1-9][0-9]?)$")

const MaxSize = 64 << 20

type Slot struct {
	ASAVVersion uint32 `json:"asavVersion,omitempty"`
	Format      string `json:"format,omitempty"`
	Name        string `json:"name"`
	Number      string `json:"number"`
	Size        int64  `json:"size"`
	Modified    int64  `json:"modified"`
	Digest      string `json:"digest"`
}

type Snapshot struct {
	Slot
	parts map[string][]byte
}

func IsSlot(name string) bool { return namePattern.MatchString(name) }

// Search reads only the header. Full validation happens before editing.
func ASAVVersion(data []byte) uint32 {
	if len(data) < 0x130 || string(data[:4]) != "ASAV" {
		return 0
	}
	if v := binary.LittleEndian.Uint32(data[4:]); v == 1 || v == 2 {
		return v
	}
	return 0
}

func ASAVSlot(data []byte) string {
	if ASAVVersion(data) == 0 {
		return ""
	}
	name := string(data[0x128:0x130])
	if !IsSlot(name) {
		return ""
	}
	return strings.ToUpper(name)
}

func (s Snapshot) Story() []byte { return s.parts["0"] }

func plainDir(path string) error {
	f, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !f.IsDir() || f.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("需要普通目录：%s", path)
	}
	return nil
}

// Read requires a complete slot. Refuse unfamiliar layouts instead of dropping
// files from a backup or replacing a partially written save.
func Read(path string) (Snapshot, error) {
	var s Snapshot
	name := filepath.Base(path)
	if !IsSlot(name) {
		return s, errors.New("请选择 SARC 开头的槽位文件夹")
	}
	if err := plainDir(path); err != nil {
		return s, err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return s, err
	}
	if len(entries) != 1 || entries[0].Name() != "v1" || !entries[0].IsDir() {
		return s, errors.New("不支持此槽位结构，需要完整的 v1 目录")
	}
	dir := filepath.Join(path, "v1")
	if err := plainDir(dir); err != nil {
		return s, err
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		return s, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return s, err
	}
	defer root.Close()
	s.Name = name
	s.Number = strings.ToUpper(name[:8])
	s.parts = map[string][]byte{}
	for _, entry := range entries {
		part := entry.Name()
		info, err := root.Lstat(part)
		if err != nil {
			return s, err
		}
		if !partPattern.MatchString(part) || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > MaxSize-s.Size {
			return s, fmt.Errorf("槽位文件无效或过大：%s", part)
		}
		f, err := root.Open(part)
		if err != nil {
			return s, err
		}
		b, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
		f.Close()
		if err != nil {
			return s, err
		}
		if int64(len(b)) != info.Size() {
			return s, errors.New("存档正在变化，请关闭游戏后重试")
		}
		s.parts[part] = b
		s.Size += int64(len(b))
		s.Modified = max(s.Modified, info.ModTime().UnixMilli())
	}
	for _, part := range []string{"0", "1", "manifest"} {
		if s.parts[part] == nil {
			return s, fmt.Errorf("槽位缺少：v1/%s", part)
		}
	}
	if ASAVSlot(s.Story()) == s.Number {
		s.Format = "ASAV"
		s.ASAVVersion = ASAVVersion(s.Story())
	}
	s.updateDigest()
	return s, nil
}

func (s *Snapshot) updateDigest() {
	keys := make([]string, 0, len(s.parts))
	for k := range s.parts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	hash := sha256.New()
	for _, part := range keys {
		b := s.parts[part]
		fmt.Fprintf(hash, "%s:%d:", part, len(b))
		hash.Write(b)
	}
	s.Digest = hex.EncodeToString(hash.Sum(nil))
}

// WithStory pairs a module's ASAV with its original PC metadata in memory.
// Only use the v1 layout where the companion already mirrors these header
// fields. Unknown layouts can still be exported as a standalone ASAV.
func (s Snapshot) WithStory(data []byte) (Snapshot, error) {
	old := s.Story()
	if bytes.Equal(old, data) {
		return s, nil
	}
	header := s.parts["1"]
	manifest := s.parts["manifest"]
	size := s.Size + int64(len(data)-len(old))
	if s.Format != "ASAV" || ASAVSlot(data) != s.Number || ASAVVersion(data) != s.ASAVVersion || size > MaxSize || len(s.parts) != 3 ||
		len(header) != 296 || binary.LittleEndian.Uint32(header) != 6 ||
		int(binary.LittleEndian.Uint32(header[4:])) != len(old) ||
		!bytes.Equal(header[16:24], old[32:40]) || !bytes.Equal(header[28:36], old[24:32]) ||
		!bytes.Equal(header[36:40], old[40:44]) || !matchesManifest(manifest, s.Number) {
		return Snapshot{}, errors.New("无法确认配套文件的格式，请另存 ASAV")
	}
	parts := make(map[string][]byte, len(s.parts))
	for k, v := range s.parts {
		parts[k] = v
	}
	h := bytes.Clone(header)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(data)))
	copy(h[16:24], data[32:40])
	copy(h[28:36], data[24:32])
	copy(h[36:40], data[40:44])
	parts["0"], parts["1"] = data, h
	s.parts = parts
	s.Size = size
	s.updateDigest()
	return s, nil
}

func matchesManifest(manifest []byte, slot string) bool {
	for _, field := range []string{slot, slot, "Save Game Data", "Save Game Header"} {
		if len(manifest) < 4+len(field) || int(binary.LittleEndian.Uint32(manifest)) != len(field) ||
			string(manifest[4:4+len(field)]) != field {
			return false
		}
		manifest = manifest[4+len(field):]
	}
	return len(manifest) == 0
}

func Names(dir string) ([]string, error) {
	if err := plainDir(dir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if IsSlot(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// ResolveSource also accepts a single-slot export wrapper, never guesses when
// there are multiple saves.
func ResolveSource(path string) (string, error) {
	if IsSlot(filepath.Base(path)) {
		return path, nil
	}
	names, err := Names(path)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		return "", errors.New("请选择一个 SARC 槽位目录，或只含一个槽位的文件夹")
	}
	return filepath.Join(path, names[0]), nil
}

func Target(profile, number string) (Snapshot, error) {
	if err := plainDir(profile); err != nil {
		return Snapshot{}, err
	}
	entries, err := os.ReadDir(profile)
	if err != nil {
		return Snapshot{}, err
	}
	var name string
	for _, entry := range entries {
		n := entry.Name()
		if len(n) >= 8 && strings.EqualFold(n[:8], number) {
			if name != "" || !IsSlot(n) {
				return Snapshot{}, fmt.Errorf("有多个同号槽位，请先核对目录：%s", number)
			}
			name = n
		}
	}
	if name == "" {
		return Snapshot{}, nil
	}
	return Read(filepath.Join(profile, name))
}

// WriteNew never merges with an existing folder. Use only in a new staging
// directory, then publish the verified tree with a same-volume rename.
func (s Snapshot) WriteNew(parent string) error {
	if !IsSlot(s.Name) || len(s.parts) == 0 {
		return errors.New("无效的槽位快照")
	}
	path := filepath.Join(parent, s.Name)
	if err := os.Mkdir(path, 0700); err != nil {
		return err
	}
	v := filepath.Join(path, "v1")
	if err := os.Mkdir(v, 0700); err != nil {
		return err
	}
	for name, b := range s.parts {
		f, err := os.OpenFile(filepath.Join(v, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return s.Verify(path)
}

func (s Snapshot) Verify(path string) error {
	got, err := Read(path)
	if err != nil {
		return err
	}
	if got.Name != s.Name || got.Digest != s.Digest {
		return errors.New("存档校验失败，文件内容已变化")
	}
	return nil
}

// Install is called only after a verified backup of before has been published.
// A failed rollback leaves the previous tree intact with a recovery path.
func Install(profile string, before, after Snapshot) error {
	return install(profile, before, after, os.Rename)
}

func install(profile string, before, after Snapshot, publish func(string, string) error) error {
	if before.Name != "" && before.Number != after.Number {
		return errors.New("槽号不一致")
	}
	stage, err := os.MkdirTemp(profile, ".xcsave-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = after.WriteNew(stage); err != nil {
		return err
	}
	current, err := Target(profile, after.Number)
	if err != nil {
		return err
	}
	if current.Name != before.Name || current.Digest != before.Digest {
		return errors.New("目标进度已变化，请重新确认")
	}
	old := filepath.Join(profile, before.Name)
	dest := filepath.Join(profile, after.Name)
	hold := ""
	rollback := func(cause error) error {
		if hold != "" {
			if e := os.Rename(filepath.Join(hold, before.Name), old); e != nil {
				return fmt.Errorf("%w，原档保留在 %s：%v", cause, hold, e)
			}
			_ = os.Remove(hold)
		}
		return cause
	}
	if before.Name != "" {
		hold, err = os.MkdirTemp(profile, ".xcsave-original-")
		if err != nil {
			return err
		}
		moved := filepath.Join(hold, before.Name)
		if err = os.Rename(old, moved); err != nil {
			_ = os.Remove(hold)
			return err
		}
		if err = before.Verify(moved); err != nil {
			return rollback(err)
		}
	}
	if err = publish(filepath.Join(stage, after.Name), dest); err != nil {
		return rollback(err)
	}
	if err = after.Verify(dest); err != nil {
		// Do not discard unexpected writes by another process.
		unexpected, e := os.MkdirTemp(profile, ".xcsave-unverified-")
		if e == nil {
			e = os.Rename(dest, filepath.Join(unexpected, after.Name))
		}
		if e != nil {
			return fmt.Errorf("%w，无法移开未通过校验的槽位，原档位置 %s：%v", err, hold, e)
		}
		return rollback(fmt.Errorf("%w，未通过校验的文件保留在 %s", err, unexpected))
	}
	if hold != "" && before.Verify(filepath.Join(hold, before.Name)) == nil {
		_ = os.RemoveAll(hold)
	}
	return nil
}

// Export writes into a user-selected folder and refuses to overwrite any slot.
func (s Snapshot) Export(parent string) error {
	names, err := Names(parent)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n[:8], s.Number) }) {
		return errors.New("导出目录中已有同号槽位，请选择其他目录")
	}
	return Install(parent, Snapshot{}, s)
}
