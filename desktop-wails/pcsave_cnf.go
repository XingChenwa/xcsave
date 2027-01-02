package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"xcsavebeta/pcsaves"
)

// The CNF Launcher keeps its own copy of the Xbox XGameSave provider under
// GameSave. Its container directories are named by the FNV-1a id of the slot,
// and its manifest embeds the blob count instead of using a separate blobs
// file. Story blobs and headers are the same ASAV/header pair the VODKA runtime
// already understands, so writes go through a temporary standard layout and
// are then committed to GameSave with a backup of the old version.
const (
	cnfSaveDir     = "GameSave"
	cnfScidPrefix  = "scid-"
	pcXGameTitle   = "7952987A"
	pcSaveDataPart = "Save Game Data"
	pcSaveHeadPart = "Save Game Header"
)

var (
	pcStorySlotPattern = regexp.MustCompile(`^SARC00(?:0[0-9]|1[0-5])$`)
	cnfAccountPattern  = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
	cnfConfigPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	cnfContainerPat    = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)
	pcVersionPattern   = regexp.MustCompile(`^v([1-9][0-9]{0,8})$`)
)

func pcSlotFNV(slot string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(slot))
	return fmt.Sprintf("%016x", h.Sum64())
}

// cnfFolderRoot accepts either the CNF user data root (containing GameSave) or
// its GameSave folder. Only the selected folder and its nearest parents are
// considered; drives and unrelated folders are never scanned.
func cnfFolderRoot(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if path == "" || !filepath.IsAbs(path) {
		return "", errors.New("请选择 CNF 启动器的数据目录")
	}
	path = filepath.Clean(path)
	for i := 0; i < 4; i++ {
		root := path
		if strings.EqualFold(filepath.Base(root), cnfSaveDir) {
			root = filepath.Dir(root)
		}
		marker := filepath.Join(root, cnfSaveDir)
		info, err := os.Lstat(marker)
		if err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			resolved, err := filepath.EvalSymlinks(root)
			if err != nil {
				return "", err
			}
			if err = noModuleLinks(filepath.Join(resolved, cnfSaveDir)); err != nil {
				return "", err
			}
			return resolved, nil
		}
		next := filepath.Dir(path)
		if next == path {
			break
		}
		path = next
	}
	return "", errors.New("所选目录不含 CNF 启动器的 GameSave 存档夹；请先用启动器保存一次")
}

func cnfIsRoot(folder string) bool {
	if folder == "" || !filepath.IsAbs(folder) {
		return false
	}
	info, err := os.Lstat(filepath.Join(folder, cnfSaveDir))
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

func pcStandardManifest(slot string) []byte {
	var b bytes.Buffer
	for _, value := range []string{slot, slot, pcSaveDataPart, pcSaveHeadPart} {
		_ = binary.Write(&b, binary.LittleEndian, uint32(len(value)))
		b.WriteString(value)
	}
	return b.Bytes()
}

func cnfManifest(slot string) []byte {
	var b bytes.Buffer
	write := func(value string) {
		_ = binary.Write(&b, binary.LittleEndian, uint32(len(value)))
		b.WriteString(value)
	}
	write(slot)
	write(slot)
	_ = binary.Write(&b, binary.LittleEndian, uint32(2))
	write(pcSaveDataPart)
	write(pcSaveHeadPart)
	return b.Bytes()
}

func pcReadManifestString(data []byte, offset *int) (string, error) {
	if len(data)-*offset < 4 {
		return "", errors.New("存档清单不完整")
	}
	n := int(binary.LittleEndian.Uint32(data[*offset:]))
	*offset += 4
	if n < 0 || n > 4096 || len(data)-*offset < n {
		return "", errors.New("存档清单无效")
	}
	value := string(data[*offset : *offset+n])
	*offset += n
	return value, nil
}

// pcReadManifest parses both the four-string standard manifest and the CNF
// manifest with an embedded count. blobNames are the names in file order.
func pcReadManifest(data []byte, embeddedCount bool) (slot string, blobNames []string, err error) {
	offset := 0
	if slot, err = pcReadManifestString(data, &offset); err != nil {
		return "", nil, err
	}
	if _, err = pcReadManifestString(data, &offset); err != nil {
		return "", nil, err
	}
	count := 2
	if embeddedCount {
		if len(data)-offset < 4 {
			return "", nil, errors.New("存档清单不完整")
		}
		count = int(binary.LittleEndian.Uint32(data[offset:]))
		offset += 4
		if count < 1 || count > 16 {
			return "", nil, errors.New("存档清单数量无效")
		}
	}
	for i := 0; i < count; i++ {
		name, e := pcReadManifestString(data, &offset)
		if e != nil {
			return "", nil, e
		}
		blobNames = append(blobNames, name)
	}
	// Named story manifests carry a data and a header blob; other containers
	// are ignored rather than guessed at.
	if len(blobNames) != 2 {
		return "", nil, errors.New("仅支持包含数据与头部的剧情容器")
	}
	dataIndex, headIndex := -1, -1
	for i, name := range blobNames {
		switch {
		case strings.Contains(name, "Data"):
			dataIndex = i
		case strings.Contains(name, "Header"):
			headIndex = i
		}
	}
	if dataIndex < 0 || headIndex < 0 || dataIndex == headIndex {
		return "", nil, errors.New("存档清单缺少数据或头部")
	}
	blobNames = []string{blobNames[dataIndex], blobNames[headIndex]}
	return slot, blobNames, nil
}

func readPCFileLimited(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("存档文件不是普通文件")
	}
	if info.Size() > limit {
		return nil, errors.New("存档文件过大")
	}
	return os.ReadFile(path)
}

func pcASSAVBody(data []byte) bool {
	return len(data) >= 8 && binary.LittleEndian.Uint32(data) == 0x56415341
}

func pcStoryTitle(body []byte, slot string) (float64, string) {
	title := slot
	var saved float64
	if len(body) >= 40 {
		saved = float64(int64(binary.LittleEndian.Uint64(body[32:])))
	}
	if len(body) >= 40+256 {
		units := make([]uint16, 0, 128)
		for i := 40; i+1 < 40+256; i += 2 {
			v := binary.LittleEndian.Uint16(body[i:])
			if v == 0 {
				break
			}
			units = append(units, v)
		}
		if text := strings.TrimSpace(string(utf16.Decode(units))); text != "" {
			title = text
		}
	}
	return saved, title
}

type cnfEntry struct {
	Account     string
	Config      string
	Slot        string
	FNV         string
	Version     int
	VersionDir  string
	Container   string
	Body        []byte
	Head        []byte
	SavedAt     float64
	Title       string
	Supported   bool
	Unsupported string
}

func cnfVersionDirs(container string) ([]int, error) {
	entries, err := os.ReadDir(container)
	if err != nil {
		return nil, err
	}
	var versions []int
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		m := pcVersionPattern.FindStringSubmatch(entry.Name())
		if m == nil {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(m[1], "%d", &n); err != nil || n < 1 {
			continue
		}
		versions = append(versions, n)
	}
	return versions, nil
}

func cnfLatestVersion(container string) (int, error) {
	versions, err := cnfVersionDirs(container)
	if err != nil {
		return 0, err
	}
	if len(versions) == 0 {
		return 0, os.ErrNotExist
	}
	latest := versions[0]
	for _, n := range versions[1:] {
		if n > latest {
			latest = n
		}
	}
	return latest, nil
}

// cnfReadVersion reads one CNF version. It prefers the blob that begins with
// the ASAV magic and falls back to the manifest's data/header order, so both
// known manifest orders remain readable.
func cnfReadVersion(container string, version int, slot, fnv string) (cnfEntry, error) {
	dir := filepath.Join(container, fmt.Sprintf("v%d", version))
	manifest, err := readPCFileLimited(filepath.Join(dir, "manifest"), 4096)
	if err != nil {
		return cnfEntry{}, err
	}
	manifestSlot, names, err := pcReadManifest(manifest, true)
	if err != nil {
		return cnfEntry{}, err
	}
	if slot == "" {
		slot = manifestSlot
	}
	if manifestSlot != slot || pcSlotFNV(slot) != strings.ToLower(fnv) {
		return cnfEntry{}, errors.New("CNF 槽位清单与目录不一致")
	}
	if !pcStorySlotPattern.MatchString(slot) {
		return cnfEntry{}, errors.New("不是支持的剧情槽位")
	}
	files := make([][]byte, len(names))
	for i := range names {
		part, e := readPCFileLimited(filepath.Join(dir, fmt.Sprintf("%d", i)), 48<<20)
		if e != nil {
			return cnfEntry{}, e
		}
		files[i] = part
	}
	dataIndex, headIndex := 0, 1
	if !pcASSAVBody(files[0]) && pcASSAVBody(files[1]) {
		dataIndex, headIndex = 1, 0
	}
	body, head := files[dataIndex], files[headIndex]
	saved, title := pcStoryTitle(body, slot)
	entry := cnfEntry{
		Slot: slot, FNV: strings.ToLower(fnv), Version: version, VersionDir: dir,
		Container: container, Body: body, Head: head, SavedAt: saved, Title: title,
	}
	if !pcASSAVBody(body) {
		entry.Unsupported = "缺少 ASAV 数据"
		return entry, nil
	}
	if pcsaves.ASAVVersion(body) != 2 || pcsaves.ASAVSlot(body) != slot {
		entry.Unsupported = "不是支持的 ASAV 剧情版本"
		return entry, nil
	}
	if len(head) != 296 || binary.LittleEndian.Uint32(head) != 6 || int(binary.LittleEndian.Uint32(head[4:])) != len(body) {
		entry.Unsupported = "Xbox 存档头部不匹配"
		return entry, nil
	}
	if len(body) >= 40 && binary.LittleEndian.Uint64(head[16:]) != binary.LittleEndian.Uint64(body[32:]) {
		entry.Unsupported = "存档时间不一致"
		return entry, nil
	}
	entry.Supported = true
	return entry, nil
}

func cnfContainerEntries(root, account, config, fnv string) (cnfEntry, bool, error) {
	container := filepath.Join(root, cnfSaveDir, account, cnfScidPrefix+config, fnv)
	info, err := os.Lstat(container)
	if err != nil {
		if os.IsNotExist(err) {
			return cnfEntry{}, false, nil
		}
		return cnfEntry{}, false, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return cnfEntry{}, false, errors.New("CNF 存档容器不是普通目录")
	}
	version, err := cnfLatestVersion(container)
	if err != nil {
		return cnfEntry{}, false, err
	}
	entry, err := cnfReadVersion(container, version, "", fnv)
	if err != nil {
		return cnfEntry{}, false, err
	}
	entry.Account, entry.Config = account, config
	return entry, true, nil
}

// cnfScan enumerates story containers in GameSave. Malformed or unsupported
// containers are included with Supported=false so callers can report them
// without guessing at unknown files.
func cnfScan(root string) ([]cnfEntry, error) {
	saveRoot := filepath.Join(root, cnfSaveDir)
	accounts, err := os.ReadDir(saveRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []cnfEntry
	for _, account := range accounts {
		if !account.IsDir() || !cnfAccountPattern.MatchString(account.Name()) {
			continue
		}
		accountDir := filepath.Join(saveRoot, account.Name())
		configs, err := os.ReadDir(accountDir)
		if err != nil {
			return nil, err
		}
		for _, configEntry := range configs {
			name := configEntry.Name()
			if !configEntry.IsDir() || len(name) <= len(cnfScidPrefix) || !strings.EqualFold(name[:len(cnfScidPrefix)], cnfScidPrefix) {
				continue
			}
			config := name[len(cnfScidPrefix):]
			if !cnfConfigPattern.MatchString(config) {
				continue
			}
			containers, err := os.ReadDir(filepath.Join(accountDir, name))
			if err != nil {
				return nil, err
			}
			for _, container := range containers {
				if !container.IsDir() || !cnfContainerPat.MatchString(container.Name()) {
					continue
				}
				containerPath := filepath.Join(accountDir, name, container.Name())
				version, err := cnfLatestVersion(containerPath)
				if err != nil {
					continue
				}
				entry, err := cnfReadVersion(containerPath, version, "", container.Name())
				if err != nil {
					continue
				}
				entry.Account, entry.Config = account.Name(), config
				out = append(out, entry)
			}
		}
	}
	return out, nil
}

func cnfCount(root string) int {
	entries, err := cnfScan(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if entry.Supported {
			count++
		}
	}
	return count
}

func writeFileMode(path string, data []byte) error {
	return os.WriteFile(path, data, 0600)
}

// cnfMaterialize copies the latest story versions into a temporary standard
// XGameSave layout. Only the current version is mirrored; historical versions
// remain untouched in GameSave.
func cnfMaterialize(root, data string) error {
	entries, err := cnfScan(root)
	if err != nil {
		return err
	}
	saveRoot := filepath.Join(data, pcXGameTitle, "saves")
	if err := os.MkdirAll(saveRoot, 0700); err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Body == nil || entry.Head == nil || entry.Unsupported != "" {
			continue
		}
		dir := filepath.Join(saveRoot, entry.Account, entry.Config, entry.Slot+"~"+entry.FNV, fmt.Sprintf("v%d", entry.Version))
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		files := map[string][]byte{
			"manifest": pcStandardManifest(entry.Slot),
			"blobs":    {2, 0, 0, 0},
			"0":        entry.Body,
			"1":        entry.Head,
		}
		for name, content := range files {
			if err := writeFileMode(filepath.Join(dir, name), content); err != nil {
				return err
			}
		}
	}
	return nil
}

// mirrorStory finds the latest written story version in a materialized mirror.
// The upstream runtime addresses a provider as "<account>/<configuration>";
// accepting the account alone too keeps direct callers and tests simple.
func mirrorStory(root, provider, slot string) (account, config string, version int, body, head []byte, err error) {
	read := func(container, configName string) (int, []byte, []byte, error) {
		latest, e := cnfLatestVersion(container)
		if e != nil {
			return 0, nil, nil, e
		}
		dir := filepath.Join(container, fmt.Sprintf("v%d", latest))
		manifest, e := readPCFileLimited(filepath.Join(dir, "manifest"), 4096)
		if e != nil {
			return 0, nil, nil, e
		}
		mSlot, _, e := pcReadManifest(manifest, false)
		if e != nil || mSlot != slot {
			return 0, nil, nil, errors.New("镜像清单与槽位不一致")
		}
		files := make([][]byte, 2)
		for i := 0; i < 2; i++ {
			files[i], e = readPCFileLimited(filepath.Join(dir, fmt.Sprintf("%d", i)), 48<<20)
			if e != nil {
				return 0, nil, nil, e
			}
		}
		if !pcASSAVBody(files[0]) && pcASSAVBody(files[1]) {
			files[0], files[1] = files[1], files[0]
		}
		return latest, files[0], files[1], nil
	}
	if a, c, ok := strings.Cut(provider, "/"); ok {
		account, config = a, c
		container := filepath.Join(root, pcXGameTitle, "saves", account, config, slot+"~"+pcSlotFNV(slot))
		version, body, head, err = read(container, config)
		return
	}
	account = provider
	saves := filepath.Join(root, pcXGameTitle, "saves", provider)
	configs, e := os.ReadDir(saves)
	if e != nil {
		return "", "", 0, nil, nil, e
	}
	for _, configEntry := range configs {
		if !configEntry.IsDir() {
			continue
		}
		container := filepath.Join(saves, configEntry.Name(), slot+"~"+pcSlotFNV(slot))
		version, body, head, err = read(container, configEntry.Name())
		if err == nil {
			config = configEntry.Name()
			return
		}
	}
	err = errors.New("镜像中没有可写回的剧情版本")
	return "", "", 0, nil, nil, err
}

func pcCopyTree(source, target string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("备份源包含链接，已停止")
	}
	if !info.IsDir() {
		return errors.New("备份源不是目录")
	}
	return filepath.WalkDir(source, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(target, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("备份源包含链接，已停止")
		}
		if d.IsDir() {
			return os.MkdirAll(dest, 0700)
		}
		if !info.Mode().IsRegular() {
			return errors.New("备份源包含不支持的文件")
		}
		data, err := readPCFileLimited(path, 512<<20)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		return writeFileMode(dest, data)
	})
}

func pcUniqueBackupPath(base, name string) (string, error) {
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	candidate := filepath.Join(base, name)
	for i := 1; i < 1000; i++ {
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
		candidate = filepath.Join(base, fmt.Sprintf("%s-%d", name, i))
	}
	return "", errors.New("无法创建唯一的备份目录")
}

func cnfCommitFromMirror(root, mirror, provider, slot string, expectedOld int, backups string) (version int, backup string, digest string, err error) {
	if provider == "" || slot == "" || !pcStorySlotPattern.MatchString(slot) {
		return 0, "", "", errors.New("CNF 写回目标无效")
	}
	account, config, mirrorVersion, body, head, err := mirrorStory(mirror, provider, slot)
	if err != nil {
		return 0, "", "", err
	}
	if pcsaves.ASAVVersion(body) != 2 || pcsaves.ASAVSlot(body) != slot {
		return 0, "", "", errors.New("写回内容不是匹配的 ASAV 剧情存档")
	}
	if len(head) != 296 || binary.LittleEndian.Uint32(head) != 6 || int(binary.LittleEndian.Uint32(head[4:])) != len(body) {
		return 0, "", "", errors.New("写回头部与数据长度不匹配")
	}
	fnv := pcSlotFNV(slot)
	container := filepath.Join(root, cnfSaveDir, account, cnfScidPrefix+config, fnv)
	existingVersion := 0
	if existing, ok, e := cnfContainerEntries(root, account, config, fnv); e != nil {
		return 0, "", "", e
	} else if ok {
		existingVersion = existing.Version
	}
	if expectedOld > 0 && existingVersion != expectedOld {
		return 0, "", "", errors.New("CNF 目标版本已变化，请重新打开编辑副本")
	}
	if expectedOld == 0 && existingVersion > 0 {
		return 0, "", "", errors.New("CNF 目标槽位已存在，请重新打开编辑副本")
	}
	newVersion := mirrorVersion
	if existingVersion > 0 {
		newVersion = existingVersion + 1
	}
	if newVersion == existingVersion {
		return 0, "", "", errors.New("CNF 写回版本号无效")
	}
	if existingVersion > 0 {
		if backups == "" {
			backups = filepath.Join(root, "xcsave-backups", "cnf")
		}
		backup, err = pcUniqueBackupPath(backups, fmt.Sprintf("%s-v%d", slot, existingVersion))
		if err != nil {
			return 0, "", "", err
		}
		if err = pcCopyTree(container, backup); err != nil {
			return 0, "", "", fmt.Errorf("备份 CNF 原存档失败：%w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(container), 0700); err != nil {
		return 0, "", "", err
	}
	if err := os.MkdirAll(container, 0700); err != nil {
		return 0, "", "", err
	}
	temp, err := os.MkdirTemp(container, fmt.Sprintf(".v%d-", newVersion))
	if err != nil {
		return 0, "", "", err
	}
	defer os.RemoveAll(temp)
	if err := writeFileMode(filepath.Join(temp, "manifest"), cnfManifest(slot)); err != nil {
		return 0, "", "", err
	}
	if err := writeFileMode(filepath.Join(temp, "0"), body); err != nil {
		return 0, "", "", err
	}
	if err := writeFileMode(filepath.Join(temp, "1"), head); err != nil {
		return 0, "", "", err
	}
	finalDir := filepath.Join(container, fmt.Sprintf("v%d", newVersion))
	if _, err := os.Lstat(finalDir); err == nil {
		return 0, "", "", errors.New("CNF 新版本目录已存在，未覆盖")
	}
	if err := os.Rename(temp, finalDir); err != nil {
		return 0, "", "", err
	}
	check, err := cnfReadVersion(container, newVersion, slot, fnv)
	if err != nil || !check.Supported || !bytes.Equal(check.Body, body) || !bytes.Equal(check.Head, head) {
		_ = os.RemoveAll(finalDir)
		return 0, "", "", errors.New("CNF 写回回读校验失败，已保留备份")
	}
	sum := sha256.Sum256(body)
	return newVersion, backup, hex.EncodeToString(sum[:]), nil
}

func cnfRequestInfo(request any) (action, provider, slot string, version int) {
	raw, err := json.Marshal(request)
	if err != nil {
		return "", "", "", 0
	}
	var req struct {
		Action   string `json:"action"`
		Provider string `json:"provider"`
		Slot     string `json:"slot"`
		Version  int    `json:"version"`
	}
	_ = json.Unmarshal(raw, &req)
	return req.Action, req.Provider, req.Slot, req.Version
}

// cnfVodkaCall adapts the upstream runtime to CNF's GameSave layout. Reads
// operate on a fresh mirror; a write is first verified in the mirror and then
// committed as a new GameSave version after backing up the old container.
func cnfVodkaCall(root, backups string, request any, result any) error {
	action, provider, slot, expectedOld := cnfRequestInfo(request)
	temp, err := os.MkdirTemp("", "xcsave-cnf-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	mirror := filepath.Join(temp, "data")
	if err := cnfMaterialize(root, mirror); err != nil {
		return err
	}
	if action != "write" {
		return vodkaRuntimeCall(mirror, backups, request, result)
	}
	var written VodkaWriteResult
	runtimeBackups := filepath.Join(temp, "runtime-backup")
	if err := vodkaRuntimeCall(mirror, runtimeBackups, request, &written); err != nil {
		return err
	}
	if !written.Verified {
		return errors.New("CNF 写回校验未通过，未改动 GameSave")
	}
	version, backup, digest, err := cnfCommitFromMirror(root, mirror, provider, slot, expectedOld, backups)
	if err != nil {
		return err
	}
	written.Version, written.Backup, written.Digest, written.Verified = version, backup, digest, true
	switch out := result.(type) {
	case *VodkaWriteResult:
		*out = written
	default:
		raw, err := json.Marshal(written)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, result); err != nil {
			return err
		}
	}
	return nil
}

func cnfVersionTimestamp() string {
	return time.Now().UTC().Format("20060102T150405Z")
}

func randomSuffix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
