package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

const (
	testPCAccount  = "0009000000000001"
	testCNFAccount = "000900002C4E0001"
	testPCConfig   = "00000000-0000-0000-0000-00007952987a"
)

func pcTestNativeBody(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("vodka-runtime", "testdata", "native-template.asav"))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func pcTestNativeHeader(t *testing.T, body []byte) []byte {
	t.Helper()
	head, err := vodkaGameHeader(body)
	if err != nil {
		t.Fatal(err)
	}
	return head
}

func pcTestSlotBody(t *testing.T, slot string, timestamp int64) []byte {
	t.Helper()
	body := append([]byte(nil), pcTestNativeBody(t)...)
	if len(body) < 0x170 {
		t.Fatalf("native template too short: %d", len(body))
	}
	copy(body[0x128:0x130], []byte(slot))
	binary.LittleEndian.PutUint64(body[32:40], uint64(timestamp))
	return body
}

func pcTestSlotHeader(body []byte) []byte {
	head := make([]byte, 296)
	binary.LittleEndian.PutUint32(head, 6)
	binary.LittleEndian.PutUint32(head[4:], uint32(len(body)))
	copy(head[16:24], body[32:40])
	return head
}

func writePCXGameFixture(t *testing.T, root, provider, config, slot string, body, head []byte, version int) string {
	t.Helper()
	dir := filepath.Join(root, pcXGameTitle, "saves", provider, config, slot+"~"+pcSlotFNV(slot), "v"+itoa(version))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"manifest": pcStandardManifest(slot),
		"blobs":    {2, 0, 0, 0},
		"0":        body,
		"1":        head,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func writePCNFFixture(t *testing.T, root, account, config, slot string, body, head []byte, version int) string {
	t.Helper()
	dir := filepath.Join(root, cnfSaveDir, account, cnfScidPrefix+config, pcSlotFNV(slot), "v"+itoa(version))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"manifest": cnfManifest(slot),
		"0":        body,
		"1":        head,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func writeNativePCFixtures(t *testing.T) (d *Desktop, roots map[string]string) {
	t.Helper()
	d, _ = pcFixture(t)
	body := pcTestNativeBody(t)
	head := pcTestNativeHeader(t, body)
	roots = map[string]string{}
	roots[pcLauncherVodka] = filepath.Join(os.Getenv("APPDATA"), "app.skuza.vodka", "data")
	roots[pcLauncherTequila] = filepath.Join(os.Getenv("APPDATA"), "app.tequila.launcher", "data")
	roots[pcLauncherLarpCity] = filepath.Join(os.Getenv("LOCALAPPDATA"), "larp", "data")
	roots[pcLauncherDarner] = filepath.Join(os.Getenv("LOCALAPPDATA"), "darner", "data")
	roots[pcLauncherCNF] = filepath.Join(os.Getenv("LOCALAPPDATA"), "cnf")
	for id, root := range roots {
		if id == pcLauncherCNF {
			writePCNFFixture(t, root, testCNFAccount, testPCConfig, "SARC0001", body, head, 1)
		} else {
			writePCXGameFixture(t, root, testPCAccount, testPCConfig, "SARC0001", body, head, 1)
		}
	}
	return d, roots
}

func TestPCLaunchersDetectSelectAndReadAllFormats(t *testing.T) {
	d, roots := writeNativePCFixtures(t)
	state, err := d.PCSaveLaunchers()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Launchers) != 5 || state.Selected != pcLauncherVodka {
		t.Fatalf("unexpected launchers state: %#v", state)
	}
	byID := map[string]PCSaveLauncherInfo{}
	for _, info := range state.Launchers {
		byID[info.ID] = info
	}
	for id, root := range roots {
		info, ok := byID[id]
		if !ok {
			t.Fatalf("missing launcher %s", id)
		}
		if !info.Detected || !pcFoldersEqual(info.Folder, root) || info.Slots != 1 || info.DefaultFolder == "" {
			t.Fatalf("launcher %s not detected correctly: %#v", id, info)
		}
		if id == pcLauncherVodka {
			if !info.Selected || info.Name != "VODKA / Vodka Continued" {
				t.Fatalf("vodka card: %#v", info)
			}
		} else if info.Selected {
			t.Fatalf("only vodka should be selected initially: %#v", info)
		}
		if info.Writable && info.WriteReason != "" {
			t.Fatalf("writable launcher has reason: %#v", info)
		}
	}
	for _, id := range []string{pcLauncherVodka, pcLauncherTequila, pcLauncherLarpCity, pcLauncherDarner, pcLauncherCNF} {
		if _, err = d.SelectPCSaveLauncher(id); err != nil {
			t.Fatal(id, err)
		}
		library, err := d.VodkaSaveLibrary()
		if err != nil {
			t.Fatalf("%s library: %v", id, err)
		}
		if library.Launcher != id || library.LauncherName == "" || library.Folder == "" {
			t.Fatalf("%s library metadata: %#v", id, library)
		}
		if len(library.Saves) != 1 || library.Saves[0].Slot != "SARC0001" || !library.Saves[0].Supported {
			t.Fatalf("%s saves: %#v", id, library.Saves)
		}
	}

	// Explicit folder selection persists the launcher and accepts both CNF root
	// and its GameSave subfolder. Wrong formats are rejected without replacing
	// a working selection.
	cnfRoot := roots[pcLauncherCNF]
	if _, err = d.SelectPCSaveLauncherFolder(pcLauncherCNF, filepath.Join(cnfRoot, cnfSaveDir)); err != nil {
		t.Fatalf("choose CNF GameSave folder: %v", err)
	}
	state, err = d.PCSaveLaunchers()
	if err != nil || state.Selected != pcLauncherCNF {
		t.Fatalf("CNF selection not persisted: %#v %v", state, err)
	}
	if _, err = d.SelectPCSaveLauncherFolder(pcLauncherCNF, roots[pcLauncherTequila]); err == nil {
		t.Fatal("CNF launcher accepted an XGameSave folder")
	}
	if _, err = d.SelectPCSaveLauncherFolder(pcLauncherTequila, cnfRoot); err == nil {
		t.Fatal("Tequila accepted a CNF folder")
	}
	if _, err = d.SelectPCSaveLauncherFolder(pcLauncherDarner, filepath.Join(roots[pcLauncherDarner], pcXGameTitle, "saves")); err != nil {
		t.Fatalf("choose Darner saves folder: %v", err)
	}
	state, err = d.PCSaveLaunchers()
	if err != nil || state.Selected != pcLauncherDarner {
		t.Fatalf("Darner selection not persisted: %#v %v", state, err)
	}
	if _, err = d.SelectPCSaveLauncher("unknown"); err == nil {
		t.Fatal("unknown launcher accepted")
	}
	d2 := NewDesktop()
	state2, err := d2.PCSaveLaunchers()
	if err != nil || state2.Selected != pcLauncherDarner {
		t.Fatalf("launcher choice not persisted: %#v %v", state2, err)
	}
	for _, info := range state2.Launchers {
		if info.ID == pcLauncherDarner && !info.Selected {
			t.Fatalf("darner not marked selected after reload: %#v", info)
		}
	}
}

func TestPCLauncherEnvCandidates(t *testing.T) {
	pcFixture(t)
	tequilaGame := t.TempDir()
	tequila := filepath.Join(tequilaGame, "data")
	local := os.Getenv("LOCALAPPDATA")
	larp := filepath.Join(local, "larp", "data")
	darner := filepath.Join(local, "darner", "data")
	cnf := filepath.Join(local, "cnf")
	body := pcTestNativeBody(t)
	head := pcTestNativeHeader(t, body)
	writePCXGameFixture(t, tequila, testPCAccount, testPCConfig, "SARC0001", body, head, 1)
	writePCXGameFixture(t, larp, testPCAccount, testPCConfig, "SARC0001", body, head, 1)
	writePCNFFixture(t, cnf, testCNFAccount, testPCConfig, "SARC0001", body, head, 1)
	writePCXGameFixture(t, darner, testPCAccount, testPCConfig, "SARC0001", body, head, 1)
	t.Setenv("LARP_GAME_DIR", tequilaGame)
	t.Setenv("DARNER_HOME", darner)
	t.Setenv("DARNER_DATA_DIR", darner)
	state := pcLaunchersStateLocked()
	byID := map[string]PCSaveLauncherInfo{}
	for _, info := range state.Launchers {
		byID[info.ID] = info
	}
	if !pcFoldersEqual(byID[pcLauncherTequila].Folder, tequila) || byID[pcLauncherTequila].Slots != 1 {
		t.Fatalf("tequila candidate: %#v", byID[pcLauncherTequila])
	}
	if !pcFoldersEqual(byID[pcLauncherLarpCity].Folder, larp) {
		t.Fatalf("larp candidate: %#v", byID[pcLauncherLarpCity])
	}
	if !pcFoldersEqual(byID[pcLauncherDarner].Folder, darner) || byID[pcLauncherDarner].Slots != 1 {
		t.Fatalf("darner candidate: %#v", byID[pcLauncherDarner])
	}
	if !pcFoldersEqual(byID[pcLauncherCNF].Folder, cnf) || byID[pcLauncherCNF].Slots != 1 {
		t.Fatalf("cnf candidate: %#v", byID[pcLauncherCNF])
	}
}

func TestCNFAdapterReadWriteAndBackup(t *testing.T) {
	d, roots := writeNativePCFixtures(t)
	cnfRoot := roots[pcLauncherCNF]
	if _, err := d.SelectPCSaveLauncherFolder(pcLauncherCNF, cnfRoot); err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Saves []VodkaSlot `json:"saves"`
	}
	if err := vodkaCall(cnfRoot, "", map[string]any{"action": "list"}, &listing); err != nil {
		t.Fatal(err)
	}
	if len(listing.Saves) != 1 || listing.Saves[0].Slot != "SARC0001" {
		t.Fatalf("CNF list: %#v", listing.Saves)
	}
	provider := listing.Saves[0].Provider
	var read vodkaRead
	if err := vodkaCall(cnfRoot, "", map[string]any{"action": "read", "provider": provider, "slot": "SARC0001"}, &read); err != nil {
		t.Fatal(err)
	}
	if read.Version != 1 || len(read.Data) == 0 {
		t.Fatalf("CNF read: %#v", read)
	}
	backups := filepath.Join(t.TempDir(), "cnf-backups")
	var written VodkaWriteResult
	request := map[string]any{"action": "write", "provider": provider, "slot": "SARC0001", "digest": read.Digest, "version": read.Version, "data": read.Data}
	if err := vodkaCall(cnfRoot, backups, request, &written); err != nil {
		t.Fatal(err)
	}
	if !written.Verified || written.Version != 2 || written.Backup == "" {
		t.Fatalf("CNF write result: %#v", written)
	}
	if info, err := os.Stat(written.Backup); err != nil || !info.IsDir() {
		t.Fatalf("CNF backup missing: %v %v", written.Backup, err)
	}
	if _, err := os.Stat(filepath.Join(written.Backup, "v1", "manifest")); err != nil {
		t.Fatalf("CNF backup does not contain old version: %v", err)
	}
	entry, ok, err := cnfContainerEntries(cnfRoot, testCNFAccount, testPCConfig, pcSlotFNV("SARC0001"))
	if err != nil || !ok || !entry.Supported || entry.Version != 2 {
		t.Fatalf("CNF GameSave after write: %#v %v %v", entry, ok, err)
	}
	var reread vodkaRead
	if err := vodkaCall(cnfRoot, "", map[string]any{"action": "read", "provider": provider, "slot": "SARC0001"}, &reread); err != nil {
		t.Fatal(err)
	}
	if reread.Version != 2 || reread.Digest != written.Digest {
		t.Fatalf("CNF reread: %#v vs %#v", reread, written)
	}
	// A stale edit copy must not overwrite a newly written CNF version.
	stale := map[string]any{"action": "write", "provider": provider, "slot": "SARC0001", "digest": read.Digest, "version": 1, "data": read.Data}
	if err := vodkaCall(cnfRoot, backups, stale, &VodkaWriteResult{}); err == nil {
		t.Fatal("stale CNF write accepted")
	}
}

func TestPCSyncPreviewAndApplyAcrossLaunchers(t *testing.T) {
	d, _ := pcFixture(t)
	tequilaRoot := filepath.Join(t.TempDir(), "tequila", "data")
	larpRoot := filepath.Join(t.TempDir(), "larp", "data")
	darnerRoot := filepath.Join(t.TempDir(), "darner", "data")
	cnfRoot := filepath.Join(t.TempDir(), "cnf")
	body1 := pcTestNativeBody(t)
	head1 := pcTestNativeHeader(t, body1)
	body2 := pcTestSlotBody(t, "SARC0002", 1000)
	head2 := pcTestSlotHeader(body2)
	olderBody := pcTestSlotBody(t, "SARC0001", 10)
	olderHead := pcTestSlotHeader(olderBody)
	newerBody := pcTestSlotBody(t, "SARC0002", 2000)
	newerHead := pcTestSlotHeader(newerBody)
	writePCXGameFixture(t, tequilaRoot, testPCAccount, testPCConfig, "SARC0001", body1, head1, 3)
	writePCXGameFixture(t, tequilaRoot, testPCAccount, testPCConfig, "SARC0002", body2, head2, 2)
	// LarpCity and Darner omit the blobs count file; exercise that layout on the target.
	writePCXGameFixture(t, larpRoot, testPCAccount, testPCConfig, "SARC0001", olderBody, olderHead, 1)
	writePCXGameFixture(t, larpRoot, testPCAccount, testPCConfig, "SARC0002", newerBody, newerHead, 4)
	for _, slot := range []string{"SARC0001", "SARC0002"} {
		if err := os.Remove(filepath.Join(larpRoot, pcXGameTitle, "saves", testPCAccount, testPCConfig, slot+"~"+pcSlotFNV(slot), "v1", "blobs")); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	writePCNFFixture(t, cnfRoot, testCNFAccount, testPCConfig, "SARC0001", body1, head1, 1)
	if err := os.MkdirAll(filepath.Join(tequilaRoot, pcXGameTitle, "storage"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tequilaRoot, pcXGameTitle, "storage", "profile.bin"), []byte("storage-from-source"), 0600); err != nil {
		t.Fatal(err)
	}

	// Darner has no saves yet; give it a valid empty data tree so it is detected.
	if err := os.MkdirAll(filepath.Join(darnerRoot, pcXGameTitle, "saves"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ id, folder string }{
		{pcLauncherTequila, tequilaRoot}, {pcLauncherLarpCity, larpRoot},
		{pcLauncherDarner, darnerRoot}, {pcLauncherCNF, cnfRoot},
	} {
		if _, err := d.SelectPCSaveLauncherFolder(pair.id, pair.folder); err != nil {
			t.Fatalf("select %s: %v", pair.id, err)
		}
	}

	preview, err := d.PreviewPCSaveSync(pcLauncherTequila, pcLauncherLarpCity)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Slots) != 2 || preview.BackupDir == "" {
		t.Fatalf("preview: %#v", preview)
	}
	rows := map[string]PCSaveSyncSlot{}
	for _, row := range preview.Slots {
		rows[row.Slot] = row
	}
	if row := rows["SARC0001"]; row.TargetState != "older" || row.Conflict || !row.Selected {
		t.Fatalf("older slot preview: %#v", row)
	}
	if row := rows["SARC0002"]; row.TargetState != "newer" || !row.Conflict || row.Selected {
		t.Fatalf("newer slot preview: %#v", row)
	}

	// Apply the non-conflicting slot and an explicit conflict override.
	result, err := d.syncPCSavesLocked(pcLauncherTequila, pcLauncherLarpCity, []string{"SARC0001", "SARC0002"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Verified || result.Failed != "" || len(result.Completed) != 2 || len(result.Pending) != 0 || result.BackupDir == "" {
		t.Fatalf("sync result: %#v", result)
	}
	if info, err := os.Stat(result.BackupDir); err != nil || !info.IsDir() {
		t.Fatalf("backup dir missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.BackupDir, "saves", testPCAccount, testPCConfig, "SARC0002~"+pcSlotFNV("SARC0002"), "v4", "0")); err != nil {
		t.Fatalf("backup did not preserve target v4: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.BackupDir, "metadata.json")); err != nil {
		t.Fatalf("backup metadata missing: %v", err)
	}
	targetAfter, err := pcReadLauncherSnapshots(pcLauncherLarpCity, larpRoot)
	if err != nil {
		t.Fatal(err)
	}
	bySlot := pcSnapshotBySlot(targetAfter)
	if len(targetAfter) != 2 || pcSnapshotDigest(bySlot["SARC0001"].Body) != pcSnapshotDigest(body1) || bySlot["SARC0001"].Version != 2 {
		t.Fatalf("target SARC0001 after sync: %#v", targetAfter)
	}
	if pcSnapshotDigest(bySlot["SARC0002"].Body) != pcSnapshotDigest(body2) || bySlot["SARC0002"].Version != 5 {
		t.Fatalf("target SARC0002 after sync: %#v", bySlot["SARC0002"])
	}
	if !result.StorageCopied {
		t.Fatal("expected storage to be copied into the target that lacked it")
	}
	if copied, err := os.ReadFile(filepath.Join(larpRoot, pcXGameTitle, "storage", "profile.bin")); err != nil || string(copied) != "storage-from-source" {
		t.Fatalf("larp target storage: %q %v", copied, err)
	}

	// Sync to CNF target: convert layout and preserve target's existing slot.
	preview, err = d.PreviewPCSaveSync(pcLauncherTequila, pcLauncherCNF)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Slots) != 2 {
		t.Fatalf("CNF preview: %#v", preview)
	}
	result, err = d.syncPCSavesLocked(pcLauncherTequila, pcLauncherCNF, []string{"SARC0001"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Verified || result.Failed != "" || len(result.Completed) != 1 || len(result.Pending) != 0 {
		t.Fatalf("CNF sync: %#v", result)
	}
	cnfEntries, err := cnfScan(cnfRoot)
	if err != nil {
		t.Fatal(err)
	}
	byCNF := map[string]cnfEntry{}
	for _, entry := range cnfEntries {
		byCNF[entry.Slot] = entry
	}
	if len(cnfEntries) != 1 || byCNF["SARC0001"].Version != 2 || pcSnapshotDigest(byCNF["SARC0001"].Body) != pcSnapshotDigest(body1) {
		t.Fatalf("CNF target after sync: %#v", cnfEntries)
	}

	// CNF as source into an empty Darner tree; storage is copied from source
	// when the target lacks it.
	result, err = d.syncPCSavesLocked(pcLauncherCNF, pcLauncherDarner, []string{"SARC0001"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Verified || result.Failed != "" || len(result.Completed) != 1 {
		t.Fatalf("CNF to Darner sync: %#v", result)
	}
	darnerSnaps, err := pcReadLauncherSnapshots(pcLauncherDarner, darnerRoot)
	if err != nil || len(darnerSnaps) != 1 || pcSnapshotDigest(darnerSnaps[0].Body) != pcSnapshotDigest(body1) {
		t.Fatalf("Darner after CNF sync: %#v %v", darnerSnaps, err)
	}

	// Sync from XGameSave with storage into an empty Darner tree copies storage
	// and backs up any existing target data.
	if _, err = d.syncPCSavesLocked(pcLauncherTequila, pcLauncherDarner, []string{"SARC0001"}); err != nil {
		t.Fatal(err)
	}
	storage, err := os.ReadFile(filepath.Join(darnerRoot, pcXGameTitle, "storage", "profile.bin"))
	if err != nil || string(storage) != "storage-from-source" {
		t.Fatalf("target storage not copied: %q %v", storage, err)
	}

	// Validation and safety checks.
	if _, err = d.PreviewPCSaveSync(pcLauncherTequila, pcLauncherTequila); err == nil {
		t.Fatal("same-launcher sync accepted")
	}
	if _, err = d.syncPCSavesLocked(pcLauncherTequila, pcLauncherLarpCity, []string{}); err == nil {
		t.Fatal("empty slot sync accepted")
	}
	if _, err = d.syncPCSavesLocked(pcLauncherTequila, pcLauncherLarpCity, []string{"SARC0015"}); err == nil {
		t.Fatal("unknown slot sync accepted")
	}
	if _, err = d.syncPCSavesLocked(pcLauncherTequila, pcLauncherLarpCity, []string{"SARC0001", "SARC0001"}); err == nil {
		t.Fatal("duplicate slot sync accepted")
	}
}

func TestPCSyncEmptyTargetAndPreviewAfter(t *testing.T) {
	d, _ := pcFixture(t)
	source := filepath.Join(t.TempDir(), "tequila", "data")
	target := filepath.Join(t.TempDir(), "darner", "data")
	body := pcTestSlotBody(t, "SARC0003", 500)
	head := pcTestSlotHeader(body)
	writePCXGameFixture(t, source, testPCAccount, testPCConfig, "SARC0003", body, head, 4)
	if err := os.MkdirAll(filepath.Join(target, pcXGameTitle, "saves"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ id, folder string }{{pcLauncherTequila, source}, {pcLauncherDarner, target}} {
		if _, err := d.SelectPCSaveLauncherFolder(pair.id, pair.folder); err != nil {
			t.Fatal(pair.id, err)
		}
	}
	preview, err := d.PreviewPCSaveSync(pcLauncherTequila, pcLauncherDarner)
	if err != nil || len(preview.Slots) != 1 || preview.Slots[0].TargetState != "absent" || !preview.Slots[0].Selected {
		t.Fatalf("empty target preview: %#v %v", preview, err)
	}
	result, err := d.syncPCSavesLocked(pcLauncherTequila, pcLauncherDarner, []string{"SARC0003"})
	if err != nil || !result.Verified || result.Failed != "" || len(result.Completed) != 1 || result.Completed[0].Version != 1 {
		t.Fatalf("empty target sync: %#v %v", result, err)
	}
	preview, err = d.PreviewPCSaveSync(pcLauncherTequila, pcLauncherDarner)
	if err != nil || len(preview.Slots) != 1 || preview.Slots[0].TargetState != "same" || preview.Slots[0].Selected || preview.Slots[0].Conflict {
		t.Fatalf("post-sync preview: %#v %v", preview, err)
	}
	if _, err = d.syncPCSavesLocked(pcLauncherDarner, pcLauncherTequila, []string{"SARC0003"}); err != nil {
		t.Fatal(err)
	} else {
		preview, _ = d.PreviewPCSaveSync(pcLauncherDarner, pcLauncherTequila)
		if preview.Slots[0].TargetState != "same" {
			t.Fatalf("reverse preview: %#v", preview)
		}
	}
}

func TestPCNFFullEditWriteFlow(t *testing.T) {
	d, folder, mod := vodkaFixture(t)
	body := pcTestNativeBody(t)
	head := pcTestNativeHeader(t, body)
	cnfRoot := filepath.Join(t.TempDir(), "cnf")
	writePCNFFixture(t, cnfRoot, testCNFAccount, testPCConfig, "SARC0001", body, head, 1)
	if _, err := d.SelectPCSaveLauncherFolder(pcLauncherCNF, cnfRoot); err != nil {
		t.Fatal(err)
	}
	library, err := d.VodkaSaveLibrary()
	if err != nil || library.Launcher != pcLauncherCNF || len(library.Saves) != 1 {
		t.Fatalf("CNF library: %#v %v", library, err)
	}
	slot := library.Saves[0]
	id, err := d.PrepareVodkaSave(library.Folder, slot.Provider, slot.Slot, mod)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := d.PreviewVodkaSave(id)
	if err != nil || plan.Changed || plan.Launcher != pcLauncherCNF {
		t.Fatal(plan, err)
	}
	manifest, err := d.moduleWorkspace(id)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := os.ReadFile(filepath.Join(folder, "edited.jsav"))
	if err != nil {
		t.Fatal(err)
	}
	editPath := filepath.Join(manifest.WorkspaceDir, "image-000", "pc-save", slot.Slot)
	if err = os.WriteFile(editPath, edited, 0600); err != nil {
		t.Fatal(err)
	}
	plan, err = d.PreviewVodkaSave(id)
	if err != nil || !plan.Changed {
		t.Fatal(plan, err)
	}
	if err = pcsaveGameClosed(""); err != nil {
		t.Skip("CNF write needs a supported host with the game closed:", err)
	}
	result, err := d.WriteVodkaSave(id)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Verified || result.Version != 2 || result.Backup == "" {
		t.Fatalf("CNF edit write result: %#v", result)
	}
	if _, err = os.Stat(filepath.Join(result.Backup, "v1", "0")); err != nil {
		t.Fatalf("CNF old version backup missing: %v", err)
	}
	after, err := d.VodkaSaveLibrary()
	if err != nil || len(after.Saves) != 1 || after.Saves[0].Version != 2 {
		t.Fatalf("CNF library after edit write: %#v %v", after, err)
	}
	if _, err = d.WriteVodkaSave(id); err == nil {
		t.Fatal("stale CNF edit copy wrote twice")
	}
}

func TestTequilaXGameSaveDirectWriteRoundTrip(t *testing.T) {
	d, roots := writeNativePCFixtures(t)
	folder := roots[pcLauncherTequila]
	if _, err := d.SelectPCSaveLauncherFolder(pcLauncherTequila, folder); err != nil {
		t.Fatal(err)
	}
	library, err := d.VodkaSaveLibrary()
	if err != nil || len(library.Saves) != 1 {
		t.Fatalf("Tequila library: %#v %v", library, err)
	}
	slot := library.Saves[0]
	if slot.Provider == "" || slot.Slot != "SARC0001" {
		t.Fatalf("Tequila slot: %#v", slot)
	}
	var read vodkaRead
	if err := vodkaCall(folder, "", map[string]any{"action": "read", "provider": slot.Provider, "slot": slot.Slot}, &read); err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(t.TempDir(), "tequila-backups")
	var written VodkaWriteResult
	request := map[string]any{"action": "write", "provider": slot.Provider, "slot": slot.Slot, "digest": read.Digest, "version": read.Version, "data": read.Data}
	if err := vodkaCall(folder, backups, request, &written); err != nil {
		t.Fatal(err)
	}
	if !written.Verified || written.Version != 2 || written.Backup == "" {
		t.Fatalf("Tequila write result: %#v", written)
	}
	after, err := d.VodkaSaveLibrary()
	if err != nil || len(after.Saves) != 1 || after.Saves[0].Version != 2 {
		t.Fatalf("Tequila library after write: %#v %v", after, err)
	}
}

func TestLarpCityNoBlobsDirectWriteRoundTrip(t *testing.T) {
	d, roots := writeNativePCFixtures(t)
	folder := roots[pcLauncherLarpCity]
	// LarpCity and Darner commit a manifest with implicit blob names and no
	// blobs count file; direct edit/write must preserve that layout and remain
	// readable by both the runtime and the sync scanner.
	container := filepath.Join(folder, pcXGameTitle, "saves", testPCAccount, testPCConfig, "SARC0001~"+pcSlotFNV("SARC0001"))
	if err := os.Remove(filepath.Join(container, "v1", "blobs")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SelectPCSaveLauncherFolder(pcLauncherLarpCity, folder); err != nil {
		t.Fatal(err)
	}
	library, err := d.VodkaSaveLibrary()
	if err != nil || len(library.Saves) != 1 {
		t.Fatalf("LarpCity library: %#v %v", library, err)
	}
	slot := library.Saves[0]
	var read vodkaRead
	if err := vodkaCall(folder, "", map[string]any{"action": "read", "provider": slot.Provider, "slot": slot.Slot}, &read); err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(t.TempDir(), "larp-backups")
	var written VodkaWriteResult
	request := map[string]any{"action": "write", "provider": slot.Provider, "slot": slot.Slot, "digest": read.Digest, "version": read.Version, "data": read.Data}
	if err := vodkaCall(folder, backups, request, &written); err != nil {
		t.Fatal(err)
	}
	if !written.Verified || written.Version != 2 || written.Backup == "" {
		t.Fatalf("LarpCity write result: %#v", written)
	}
	snaps, err := pcReadLauncherSnapshots(pcLauncherLarpCity, folder)
	if err != nil || len(snaps) != 1 || snaps[0].Version != 2 || pcSnapshotDigest(snaps[0].Body) != pcSnapshotDigest(read.Data) {
		t.Fatalf("LarpCity snapshots after write: %#v %v", snaps, err)
	}
}
