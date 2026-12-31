package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xcsavebeta/ps5"
	"xcsavebeta/pstitle"
	"xcsavebeta/rawps5"
	"xcsavebeta/saveformat/gta"
)

type directImportMatch struct {
	Imported RawWorkspaceImage
	Console  ps5DownloadFileRecord
}

func slotKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(ps5UploadSafeLeaf(name)))
	return strings.TrimPrefix(name, "sdimg_")
}

func ignoredSlotFile(name string) bool {
	switch strings.ToLower(filepath.Base(name)) {
	case "param.sfo", "icon0.png", "keystone", "chives.dat", "chives.json":
		return true
	default:
		return false
	}
}

func imageInnerNames(workspaceDir string, image RawWorkspaceImage) []string {
	root := filepath.Join(workspaceDir, image.Prefix, image.Leaf)
	var names []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil || ignoredSlotFile(rel) {
			return nil
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	return names
}

func slotKeysMatch(consoleLeaf, importedLeaf string, inner []string) bool {
	console, imported := slotKey(consoleLeaf), slotKey(importedLeaf)
	if console == "" || imported == "" {
		return false
	}
	if console == imported || strings.HasSuffix(console, imported) || strings.HasSuffix(imported, console) {
		return true
	}
	for _, name := range inner {
		token := slotKey(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
		if token == "" || ignoredSlotFile(name) {
			continue
		}
		if console == token || strings.Contains(console, token) {
			return true
		}
	}
	return false
}

func gtaConsoleStoryName(leaf string) string {
	key := slotKey(leaf)
	if key == "sce_sdmemory" {
		return "memory.dat"
	}
	const prefix = "savedatasarc"
	if !strings.HasPrefix(key, prefix) {
		return ""
	}
	suffix := strings.TrimPrefix(key, prefix)
	if len(suffix) != 4 {
		return ""
	}
	for _, ch := range suffix {
		if ch < '0' || ch > '9' {
			return ""
		}
	}
	return "SARC" + suffix
}

func gtaImportedStoryName(manifestTitle, imageTitle string, inner []string) string {
	found := ""
	for _, name := range inner {
		base := filepath.Base(name)
		if !gtaSupportsStory(manifestTitle, imageTitle, base) {
			continue
		}
		if found != "" && !strings.EqualFold(found, base) {
			return ""
		}
		found = base
	}
	return found
}

func gtaSupportsStory(manifestTitle, imageTitle, name string) bool {
	return gta.Supports(imageTitle, name) || gta.Supports(manifestTitle, name)
}

func matchGTAStoryFallback(story string, images []ps5DownloadFileRecord, used []bool) int {
	found := -1
	for i, console := range images {
		if used[i] {
			continue
		}
		if !strings.EqualFold(gtaConsoleStoryName(ps5UploadSafeLeaf(console.RemotePath)), story) {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

func directImportCrossesSaveKind(titleID string, imported RawWorkspaceImage, inner []string, console ps5DownloadFileRecord) bool {
	story := gtaImportedStoryName(titleID, imported.TitleID, inner)
	consoleStory := gtaConsoleStoryName(ps5UploadSafeLeaf(console.RemotePath))
	if story == "" || consoleStory == "" || strings.EqualFold(story, consoleStory) {
		return false
	}
	return strings.EqualFold(story, "memory.dat") != strings.EqualFold(consoleStory, "memory.dat")
}

func directImportSlotMismatchError(manifest RawWorkspaceManifest, images []ps5DownloadFileRecord, inners [][]string) error {
	titleID := manifestTitleID(manifest)
	var stories, slots []string
	for i, imported := range manifest.Images {
		if story := gtaImportedStoryName(titleID, imported.TitleID, inners[i]); story != "" {
			stories = append(stories, story)
		}
	}
	for _, image := range images {
		slots = append(slots, ps5UploadSafeLeaf(image.RemotePath))
	}
	if len(stories) == 1 {
		story := stories[0]
		hasExact, hasAuto, hasManual := false, false, false
		var storySlots []string
		for _, image := range images {
			name := gtaConsoleStoryName(ps5UploadSafeLeaf(image.RemotePath))
			if name == "" {
				continue
			}
			storySlots = append(storySlots, name)
			if strings.EqualFold(name, story) {
				hasExact = true
			}
			if strings.EqualFold(name, "memory.dat") {
				hasAuto = true
			} else {
				hasManual = true
			}
		}
		importedAuto := strings.EqualFold(story, "memory.dat")
		if !hasExact && importedAuto && hasManual && !hasAuto {
			return fmt.Errorf("自动存档和手动存档不能互相替换。这份是自动存档，主机上只有手动存档（%s）。请先在游戏里产生自动存档后再导入", strings.Join(storySlots, "、"))
		}
		if !hasExact && !importedAuto && hasAuto {
			target := story
			if hasManual {
				return fmt.Errorf("自动存档和手动存档不能互相替换。这份是手动存档 %s，不能写入自动存档。请先在游戏里手动保存到 %s 后再导入", story, target)
			}
			return fmt.Errorf("自动存档和手动存档不能互相替换。这份是手动存档 %s，主机上只有自动存档。请先在游戏里手动保存到 %s 后再导入", story, target)
		}
		return fmt.Errorf("这份存档是 %s，主机上没有对应的剧情槽。当前槽位：%s", story, strings.Join(slots, "、"))
	}
	return fmt.Errorf("导入存档的槽位与主机上的槽位对不上（目标游戏 %s，导入 %d 个镜像，主机 %d 个镜像）。请核对 PS5 用户和游戏版本；用目标用户进入游戏生成对应的自动或手动存档，退出游戏后重新读取。不要改名强行导入，也不要提前删除主机存档", titleID, len(manifest.Images), len(images))
}

func matchDirectImportImages(manifest RawWorkspaceManifest, files []ps5DownloadFileRecord) ([]directImportMatch, error) {
	var images []ps5DownloadFileRecord
	for _, file := range files {
		if file.Image {
			images = append(images, file)
		}
	}
	if len(images) == 0 {
		return nil, fmt.Errorf("主机上这个游戏没有可写入的存档槽")
	}
	used := make([]bool, len(images))
	matchedImported := make([]bool, len(manifest.Images))
	inners := make([][]string, len(manifest.Images))
	var matches []directImportMatch
	for i, imported := range manifest.Images {
		inner := imageInnerNames(manifest.WorkspaceDir, imported)
		inners[i] = inner
		found := -1
		for j, console := range images {
			if used[j] {
				continue
			}
			if !slotKeysMatch(ps5UploadSafeLeaf(console.RemotePath), imported.Leaf, inner) {
				continue
			}
			if found >= 0 {
				return nil, fmt.Errorf("导入槽位 %s 对应到多个主机槽位，无法直接写入", imported.Leaf)
			}
			found = j
		}
		if found < 0 {
			continue
		}
		used[found] = true
		matchedImported[i] = true
		matches = append(matches, directImportMatch{Imported: imported, Console: images[found]})
	}
	titleID := manifestTitleID(manifest)
	unmatchedStory := -1
	unmatchedStories := 0
	for i, imported := range manifest.Images {
		if matchedImported[i] {
			continue
		}
		if gtaImportedStoryName(titleID, imported.TitleID, inners[i]) == "" {
			continue
		}
		unmatchedStories++
		unmatchedStory = i
	}
	if unmatchedStories == 1 {
		imported := manifest.Images[unmatchedStory]
		story := gtaImportedStoryName(titleID, imported.TitleID, inners[unmatchedStory])
		if found := matchGTAStoryFallback(story, images, used); found >= 0 {
			used[found] = true
			matchedImported[unmatchedStory] = true
			matches = append(matches, directImportMatch{Imported: imported, Console: images[found]})
		}
	}
	if len(matches) == 0 {
		if len(manifest.Images) == 1 && len(images) == 1 && !directImportCrossesSaveKind(titleID, manifest.Images[0], inners[0], images[0]) {
			return []directImportMatch{{Imported: manifest.Images[0], Console: images[0]}}, nil
		}
		return nil, directImportSlotMismatchError(manifest, images, inners)
	}
	for i, imported := range manifest.Images {
		if matchedImported[i] {
			continue
		}
		if gtaImportedStoryName(titleID, imported.TitleID, inners[i]) != "" {
			return nil, directImportSlotMismatchError(manifest, images, inners)
		}
	}
	return matches, nil
}

func directImportRecordFiles(listed, downloaded []ps5DownloadFileRecord, matches []directImportMatch) ([]ps5DownloadFileRecord, error) {
	keep := map[string]bool{}
	for _, match := range matches {
		keep[match.Console.Local] = true
	}
	byPath := map[string]ps5DownloadFileRecord{}
	for _, file := range downloaded {
		if file.Image && file.RemotePath != "" {
			byPath[file.RemotePath] = file
		}
	}
	var files []ps5DownloadFileRecord
	for _, file := range listed {
		if !file.Image {
			continue
		}
		if keep[file.Local] {
			file.Replace = true
			files = append(files, file)
			continue
		}
		body, ok := byPath[file.RemotePath]
		if !ok || strings.TrimSpace(body.SHA256) == "" || strings.TrimSpace(body.Local) == "" {
			return nil, fmt.Errorf("主机上的其他槽位没有读全，无法在不丢失这些槽位的情况下导入")
		}
		files = append(files, body)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("没有可写入主机的存档槽")
	}
	return files, nil
}

func ps5DirectImportEntries(saves []PS5TransferSave, owner, titleID string) ([]PS5TransferSave, error) {
	owner = strings.ToLower(strings.TrimSpace(owner))
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	var exact, regional []PS5TransferSave
	for _, save := range saves {
		if !strings.EqualFold(save.Owner, owner) {
			continue
		}
		if strings.EqualFold(save.TitleID, titleID) {
			exact = append(exact, save)
			continue
		}
		if titleID != "" && pstitle.SameGame(save.TitleID, titleID) {
			regional = append(regional, save)
		}
	}
	if len(exact) > 0 {
		return exact, nil
	}
	if len(regional) == 1 {
		return regional, nil
	}
	if len(regional) > 1 {
		return nil, fmt.Errorf("这台 PS5 上有多个同一游戏的地区版本，请先确认要写入的游戏 ID")
	}
	return nil, fmt.Errorf("该控制台用户下还没有这个游戏的存档。请先在主机上运行游戏并保存一次，然后再导入")
}

func copyWorkspaceImage(srcRoot, dstRoot string) error {
	return filepath.Walk(srcRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(srcRoot, path)
		if relErr != nil {
			return relErr
		}
		target := filepath.Join(dstRoot, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("工作区包含无效文件")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			_ = in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		inErr := in.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if inErr != nil {
			return inErr
		}
		return closeErr
	})
}

func rewriteWorkspaceIdentity(workspaceDir, titleID, account string) error {
	return filepath.Walk(workspaceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() || filepath.Base(path) != "param.sfo" || filepath.Base(filepath.Dir(path)) != "sce_sys" {
			return err
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		data, identErr := sfoWithIdentity(raw, titleID, account)
		if identErr != nil {
			return identErr
		}
		return os.WriteFile(path, data, 0o600)
	})
}

func (m *ps5TransferManager) readDirectImportEntry(ctx context.Context, session ps5DownloadSession, entry PS5TransferSave, filesDir string) (ps5.EntryDownload, error) {
	if lister, ok := session.(ps5HeaderSession); ok {
		result, err := lister.ListEntryHeaders(ctx, entry.ID, entry.Path)
		if err == nil {
			return result, nil
		}
	}
	result, err := session.DownloadEntry(ctx, entry.ID, entry.Path, filesDir, nil)
	if err != nil {
		return ps5.EntryDownload{}, err
	}
	for i, file := range result.Files {
		if file.LocalPath != "" {
			_ = os.Remove(file.LocalPath)
		}
		result.Files[i].LocalPath = ""
		result.Files[i].LocalName = ""
		result.Files[i].SHA256 = ""
	}
	return result, nil
}

func (m *ps5TransferManager) startDirectImport(workspacePath, owner string) (PS5TransferStatus, error) {
	owner = strings.ToLower(strings.TrimSpace(owner))
	if owner == "" {
		return PS5TransferStatus{}, fmt.Errorf("请选择控制台用户")
	}
	workspaceDir, _, err := resolveRawWorkspacePaths(workspacePath)
	if err != nil {
		return PS5TransferStatus{}, err
	}
	manifest, err := readRawWorkspaceManifest(workspaceDir)
	if err != nil {
		return PS5TransferStatus{}, err
	}
	manifest.WorkspaceDir = workspaceDir
	titleID := ""
	if len(manifest.Titles) > 0 {
		titleID = manifest.Titles[0].TitleID
	} else if len(manifest.Images) > 0 {
		titleID = manifest.Images[0].TitleID
	}
	if titleID == "" {
		return PS5TransferStatus{}, fmt.Errorf("导入存档缺少游戏 ID")
	}

	m.mu.Lock()
	uploading := m.uploadRun != nil
	if m.run != nil || m.libraryBusy || uploading {
		m.mu.Unlock()
		if uploading {
			return PS5TransferStatus{}, fmt.Errorf("已有传回任务正在进行")
		}
		return PS5TransferStatus{}, fmt.Errorf("已有读取任务正在进行")
	}
	status := m.status
	if status.Host == "" || status.HostID == "" || status.Firmware == "" || len(status.Saves) == 0 {
		m.mu.Unlock()
		return PS5TransferStatus{}, fmt.Errorf("请先读取控制台用户与存档目录")
	}
	entries, err := ps5DirectImportEntries(status.Saves, owner, titleID)
	if err != nil {
		m.mu.Unlock()
		return PS5TransferStatus{}, err
	}
	prefix, err := loadPS5PairingPrefix(m.dataDir, status.HostID, status.Firmware)
	if err != nil {
		m.mu.Unlock()
		return PS5TransferStatus{}, err
	}
	ownerName := owner
	for _, user := range status.Users {
		if strings.EqualFold(user.ID, owner) {
			if name := strings.TrimSpace(user.Name); name != "" {
				ownerName = name
			}
			break
		}
	}
	existingSession := m.session
	var ctx context.Context
	var cancel context.CancelFunc
	var staleSession ps5DownloadSession
	var staleCancel context.CancelFunc
	if existingSession != nil && m.sessionCtx != nil && m.sessionCancel != nil &&
		m.sessionHostID == status.HostID && m.sessionFirmware == status.Firmware {
		ctx = m.sessionCtx
		cancel = m.sessionCancel
	} else {
		if existingSession != nil {
			staleSession, staleCancel = m.clearSessionLocked()
			existingSession = nil
		}
		ctx, cancel = context.WithCancel(context.Background())
	}
	run := &ps5TransferRun{cancel: cancel}
	next := status
	next.Operation = "download"
	next.State = transferStateDownloadPreparing
	next.Message = "正在准备写入自己的 PS5"
	next.Error = ""
	next.Owner = owner
	next.OwnerName = ownerName
	next.DecryptScope = decryptGame
	next.DecryptTitleID = strings.ToUpper(entries[0].TitleID)
	next.DecryptChoices = nil
	next.DecryptSlot = ""
	next.TotalImages = 0
	next.DetectedTitles = nil
	next.WorkspacePath = ""
	next.DownloadEntries = len(entries)
	next.DownloadEntriesDone = 0
	next.DownloadBytes = 0
	next.DownloadComplete = false
	next.LocalSavePath = ""
	m.run = run
	m.status = next
	m.mu.Unlock()
	if staleSession != nil {
		staleSession.Close()
	}
	if staleCancel != nil {
		staleCancel()
	}

	record := ps5DownloadRecord{
		DirectImport: true,
		DecryptScope: decryptGame,
		Schema:       1,
		CreatedAt:    time.Now().Unix(),
		Host:         status.Host,
		HostID:       status.HostID,
		Name:         status.Name,
		Firmware:     status.Firmware,
		Version:      status.Version,
		Raw:          true,
		Owner:        owner,
		OwnerName:    ownerName,
		Users:        append([]PS5TransferUser(nil), status.Users...),
		Entries:      entries,
	}
	cfg := ps5.TransferConfig{
		Host:          status.Host,
		HostID:        status.HostID,
		Firmware:      status.Firmware,
		Prefix:        prefix,
		ControlPort:   m.controlPort,
		DataPort:      m.dataPort,
		DiscoveryPort: m.discoveryPort,
	}
	m.logs.info("download", "开始直接导入到 PS5", titleID, owner)
	go m.runDirectImport(ctx, run, cfg, record, manifest, existingSession)
	return m.currentStatus(), nil
}

func (m *ps5TransferManager) runDirectImport(ctx context.Context, run *ps5TransferRun, cfg ps5.TransferConfig, record ps5DownloadRecord, source RawWorkspaceManifest, existingSession ps5DownloadSession) {
	defer m.logs.observePanic("直接导入到 PS5")
	defer run.cancel()
	update := func(state, message string, entriesDone int) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run || run.canceled {
			return
		}
		if state != "" {
			if m.status.State != state {
				m.logs.stage("download", state)
			}
			m.status.State = state
		}
		if message != "" {
			m.status.Message = message
			m.status.Error = ""
		}
		m.status.DownloadEntriesDone = entriesDone
	}
	fail := func(message string, err error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.run != run {
			return
		}
		m.run = nil
		_, _ = m.clearSessionLocked()
		if run.canceled || errors.Is(err, context.Canceled) {
			m.status.State = transferStateCancelled
			m.logs.stage("download", "cancelled")
			m.status.Message = "导入已取消"
			m.status.Error = ""
			return
		}
		m.logs.failure("download", "直接导入到 PS5", err)
		m.status.State = transferStateFailed
		m.status.Message = message
		m.status.Error = err.Error()
	}
	onStage := func(stage, message string) {
		if state := downloadStageState(stage); state != "" {
			update(state, message, 0)
		}
	}
	session := existingSession
	if session == nil {
		opened, openErr := m.openNewSession(ctx, cfg, m.garlic.deriveKeys, onStage)
		if openErr != nil {
			fail("导入没有完成", openErr)
			return
		}
		session = opened
	}
	defer session.Close()
	if len(record.Users) > 0 {
		update(transferStateDownloading, "正在读取 PS5 用户注册表", 0)
		for _, user := range record.Users {
			uid, parseErr := strconv.ParseUint(strings.TrimSpace(user.ID), 16, 32)
			if parseErr != nil {
				continue
			}
			registry, registryErr := session.ReadRegistry(ctx, uint32(uid))
			if registryErr != nil {
				fail("导入没有完成", fmt.Errorf("读取 PS5 用户注册表失败：%w", registryErr))
				return
			}
			if len(registry) == 0 {
				continue
			}
			record.Registries = append(record.Registries, ps5DownloadRegistry{
				UserID: user.ID,
				Hex:    hex.EncodeToString(registry),
			})
		}
	}
	dir, err := m.newDownloadDirectory(record)
	if err != nil {
		fail("导入没有完成", err)
		return
	}
	filesDir := filepath.Join(dir, "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		fail("导入没有完成", err)
		return
	}
	m.mu.Lock()
	metadataPath, metadataHost := m.metadataPath, m.metadataHostID
	m.mu.Unlock()
	if metadataPath != "" && strings.EqualFold(metadataHost, cfg.HostID) {
		if metadata, readErr := os.ReadFile(metadataPath); readErr == nil {
			if writeErr := os.WriteFile(filepath.Join(dir, "metadata.db"), metadata, 0o600); writeErr == nil {
				record.Metadata = "metadata.db"
			}
		}
	}
	update(transferStateDownloading, "正在读取主机存档槽位", 0)
	var listed []ps5DownloadFileRecord
	for index, entry := range record.Entries {
		if err := ctx.Err(); err != nil {
			fail("导入已取消", err)
			return
		}
		update("", fmt.Sprintf("正在读取 %s 的槽位信息（%d/%d）", entry.TitleID, index+1, len(record.Entries)), index)
		result, listErr := m.readDirectImportEntry(ctx, session, entry, filesDir)
		if listErr != nil {
			fail("导入没有完成", fmt.Errorf("读取存档槽位 %s 失败：%w", entry.TitleID, listErr))
			return
		}
		for fileIndex, file := range result.Files {
			listed = append(listed, ps5DownloadFileRecord{
				EntryID:    entry.ID,
				RemotePath: file.Path,
				Local:      fmt.Sprintf("files/%d-%d-%s", entry.ID, fileIndex, ps5UploadSafeLeaf(file.Path)),
				Size:       file.Size,
				Header:     hex.EncodeToString(file.Header),
				Image:      file.Image,
			})
		}
		if len(result.FinalHeader) > 0 {
			record.FinalHeaders = append(record.FinalHeaders, ps5DownloadFinalHeader{
				EntryID: entry.ID,
				Header:  hex.EncodeToString(result.FinalHeader),
			})
		}
		update("", "", index+1)
	}

	matches, err := matchDirectImportImages(source, listed)
	if err != nil {
		session.Close()
		m.mu.Lock()
		if m.run == run {
			_, _ = m.clearSessionLocked()
		}
		m.mu.Unlock()
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}
	needTemplates := workspaceNeedsGTATemplates(source)
	var downloaded []ps5DownloadFileRecord
	templatePack := ""
	keep := make(map[string]directImportMatch, len(matches))
	for _, match := range matches {
		keep[match.Console.Local] = match
	}
	needBodies := false
	for _, file := range listed {
		if _, matched := keep[file.Local]; file.Image && !matched {
			needBodies = true
			break
		}
	}
	if needTemplates || needBodies {
		update(transferStateDownloading, "正在读取主机槽位模板以便自动转换格式", 0)
		matchedEntries := map[int64]bool{}
		for _, match := range matches {
			matchedEntries[match.Console.EntryID] = true
		}
		for _, entry := range record.Entries {
			if !matchedEntries[entry.ID] {
				continue
			}
			result, downloadErr := session.DownloadEntry(ctx, entry.ID, entry.Path, filesDir, nil)
			if downloadErr != nil {
				session.Close()
				_ = os.RemoveAll(dir)
				fail("导入没有完成", fmt.Errorf("读取主机存档模板失败：%w", downloadErr))
				return
			}
			for fileIndex, file := range result.Files {
				if !file.Image {
					continue
				}
				local := fmt.Sprintf("files/%s", file.LocalName)
				if file.LocalName == "" {
					local = fmt.Sprintf("files/%d-%d-%s", entry.ID, fileIndex, ps5UploadSafeLeaf(file.Path))
				}
				downloaded = append(downloaded, ps5DownloadFileRecord{
					EntryID:    entry.ID,
					RemotePath: file.Path,
					Local:      local,
					Size:       file.Size,
					SHA256:     file.SHA256,
					Header:     hex.EncodeToString(file.Header),
					Image:      true,
				})
			}
		}
	}
	session.Close()
	m.mu.Lock()
	if m.run == run {
		_, _ = m.clearSessionLocked()
	}
	m.mu.Unlock()
	files, err := directImportRecordFiles(listed, downloaded, matches)
	if err != nil {
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}
	entrySizes := map[int64]int64{}
	for _, file := range files {
		entrySizes[file.EntryID] += file.Size
	}
	record.Files = files
	for i := range record.Entries {
		if size := entrySizes[record.Entries[i].ID]; size > 0 {
			record.Entries[i].Size = size
		}
		record.Entries[i].Owner = record.Owner
	}
	if err := record.writeManifest(dir); err != nil {
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}

	var templates map[string]map[string][]byte
	if needTemplates {
		if len(downloaded) == 0 {
			_ = os.RemoveAll(dir)
			fail("导入没有完成", fmt.Errorf("没有读到主机存档模板，无法自动转换格式"))
			return
		}
		update(transferStateDecrypting, "正在解密主机槽位模板", len(record.Entries))
		decryptResult, sourceNames, originalNames, decryptErr := m.decryptImages(ctx, dir, downloaded, func(message string) {
			update(transferStateDecrypting, message, len(record.Entries))
		}, nil)
		if decryptErr != nil {
			_ = os.RemoveAll(dir)
			fail("导入没有完成", fmt.Errorf("解密主机存档模板失败：%w", decryptErr))
			return
		}
		templatePack = filepath.Join(dir, "local", "console-templates.zip")
		if err := os.MkdirAll(filepath.Dir(templatePack), 0o700); err != nil {
			_ = os.RemoveAll(dir)
			fail("导入没有完成", err)
			return
		}
		if _, err := rawps5.BuildImportPack(decryptResult, templatePack, sourceNames, originalNames); err != nil {
			_ = os.RemoveAll(dir)
			fail("导入没有完成", fmt.Errorf("无法整理主机存档模板：%w", err))
			return
		}
		templates, err = loadDirectImportTemplates(templatePack)
		if err != nil {
			_ = os.RemoveAll(dir)
			fail("导入没有完成", fmt.Errorf("无法读取主机存档模板：%w", err))
			return
		}
	}

	update(transferStateImporting, "正在写入导入存档", len(record.Entries))
	packPath := filepath.Join(dir, "local", "imported.zip")
	if err := os.MkdirAll(filepath.Dir(packPath), 0o700); err != nil {
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}
	stage, err := os.MkdirTemp(filepath.Join(dir, "local"), ".direct-*")
	if err != nil {
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}
	account, accountErr := directImportAccount(dir, record.Owner, source.TargetAccount)
	if accountErr != nil {
		_ = os.RemoveAll(stage)
		_ = os.RemoveAll(dir)
		fail("导入没有完成", accountErr)
		return
	}
	consoleTitle := strings.ToUpper(strings.TrimSpace(record.Entries[0].TitleID))
	for i, file := range files {
		match := keep[file.Local]
		leaf := ps5UploadSafeLeaf(file.RemotePath)
		src := filepath.Join(source.WorkspaceDir, match.Imported.Prefix, match.Imported.Leaf)
		dst := filepath.Join(stage, fmt.Sprintf("image-%03d", i), leaf)
		if err := copyWorkspaceImage(src, dst); err != nil {
			_ = os.RemoveAll(stage)
			_ = os.RemoveAll(dir)
			fail("导入没有完成", err)
			return
		}
		if needTemplates {
			if err := retargetDirectImportStory(dst, consoleTitle, leaf); err != nil {
				_ = os.RemoveAll(stage)
				_ = os.RemoveAll(dir)
				fail("导入没有完成", err)
				return
			}
			if templatePack != "" {
				if err := restoreDirectImportConsoleFiles(dst, templatePack, leaf, consoleTitle); err != nil {
					_ = os.RemoveAll(stage)
					_ = os.RemoveAll(dir)
					fail("导入没有完成", err)
					return
				}
			}
			leafKey := strings.ToLower(leaf)
			if err := convertDirectImportImage(dst, consoleTitle, templates[leafKey]); err != nil {
				_ = os.RemoveAll(stage)
				_ = os.RemoveAll(dir)
				fail("导入没有完成", err)
				return
			}
		}
	}
	if err := rewriteWorkspaceIdentity(stage, consoleTitle, account); err != nil {
		_ = os.RemoveAll(stage)
		fail("导入没有完成", fmt.Errorf("无法写入目标游戏和账号：%w", err))
		return
	}
	if err := rawps5.WritePack(stage, packPath); err != nil {
		_ = os.RemoveAll(stage)
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}
	_ = os.RemoveAll(stage)
	workspace, err := buildRawWorkspace(dir, packPath, record, rawImageInputs(record), m.moduleRoute)
	if err != nil {
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}
	if account != "" {
		workspace.TargetAccount = account
		if err := writeRawWorkspaceManifest(workspace.WorkspaceDir, workspace); err != nil {
			_ = os.RemoveAll(dir)
			fail("导入没有完成", err)
			return
		}
	}
	record.Workspace = filepath.ToSlash(rawWorkspaceRel)
	record.DetectedTitles = rawTitlesForStatus(workspace)
	if err := record.writeManifest(dir); err != nil {
		_ = os.RemoveAll(dir)
		fail("导入没有完成", err)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run != run {
		return
	}
	m.run = nil
	if run.canceled {
		m.status.State = transferStateCancelled
		m.status.Message = "导入已取消"
		m.status.Error = ""
		return
	}
	m.lastDownloadDir = dir
	m.status.State = transferStateImported
	m.status.Message = fmt.Sprintf("已准备写入 %d 个存档槽，确认后即可传回 PS5", len(workspace.Images))
	m.status.Error = ""
	m.status.DownloadEntriesDone = len(record.Entries)
	m.status.DownloadComplete = true
	m.status.LocalSavePath = workspace.WorkspaceDir
	m.status.WorkspacePath = workspace.WorkspaceDir
	m.status.Raw = true
	m.status.DetectedTitles = record.DetectedTitles
}
