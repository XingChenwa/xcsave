package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"xcsavebeta/pcsaves"
)

const pcOld = "SARC0015~0123456789abcdef"
const pcNew = "SARC0015~abcdabcdabcdabcd"
const pcOther = "SARC0003~0000000000000000"

func pcFixture(t *testing.T) (*Desktop, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", filepath.Join(root, "profile"))
	t.Setenv("XCSAVE_MODULES_DIR", filepath.Join(root, "modules"))
	t.Setenv("APPDATA", filepath.Join(root, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "local"))
	t.Setenv("PROGRAMDATA", filepath.Join(root, "program-data"))
	if runtime.GOOS == "darwin" {
		home, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", home)
		for _, key := range []string{"APPDATA", "LOCALAPPDATA"} {
			t.Setenv(key, filepath.Join(home, "Library", "Application Support"))
		}
	}
	d := NewDesktop()
	d.ps5transfer.backupRootOverride = filepath.Join(root, "backups")
	path := filepath.Join(root, "自定义目录", "个人", "saves")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	return d, path
}

func pcWrite(t *testing.T, root, name, part, value string) string {
	t.Helper()
	dir := filepath.Join(root, name, "v1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, part)
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pcSeed(t *testing.T, dir, name, content string) string {
	t.Helper()
	for _, part := range []string{"0", "1", "manifest"} {
		pcWrite(t, dir, name, part, content+"-"+part)
	}
	return filepath.Join(dir, name)
}

func pcCheck(t *testing.T, dir, name, content string) {
	t.Helper()
	for _, part := range []string{"0", "1", "manifest"} {
		b, err := os.ReadFile(filepath.Join(dir, name, "v1", part))
		if err != nil || string(b) != content+"-"+part {
			t.Fatalf("%s/%s = %q, %v", name, part, b, err)
		}
	}
}

func pcSelect(t *testing.T, d *Desktop, dir string) PCSaveState {
	t.Helper()
	state, err := d.pcLibrary("", dir)
	if err != nil || state.Selected == "" {
		t.Fatalf("select %q: %+v %v", dir, state, err)
	}
	return state
}

func TestPCSaveReplaceRestore(t *testing.T) {
	d, path := pcFixture(t)
	pcSeed(t, path, pcOld, "old")
	pcSeed(t, path, pcOther, "other")
	pcSeed(t, path, "Player~0123456789abcdef", "settings")
	src := pcSeed(t, t.TempDir(), pcNew, "new")
	state := pcSelect(t, d, path)
	if len(state.Slots) != 2 || len(state.Warnings) != 0 {
		t.Fatal(state)
	}
	id := state.Selected
	preview, err := d.pcPreview(id, "", filepath.Dir(src))
	if err != nil || preview.Previous.Name != pcOld || preview.Incoming.Name != pcNew {
		t.Fatalf("%+v: %v", preview, err)
	}
	pcCheck(t, path, pcOld, "old")
	if err = d.ApplyPCSave(preview.Token); err != nil {
		t.Fatal(err)
	}
	if d.ApplyPCSave(preview.Token) == nil {
		t.Fatal("reused preview")
	}
	if _, e := os.Stat(filepath.Join(path, pcOld)); !os.IsNotExist(e) {
		t.Fatal("old slot still live")
	}
	pcCheck(t, path, pcNew, "new")
	pcCheck(t, path, pcOther, "other")
	pcCheck(t, path, "Player~0123456789abcdef", "settings")
	if _, e := d.pcPreview(id, "", src); e == nil {
		t.Fatal("accepted unchanged save")
	}
	state, err = d.PCSaveLibrary("", false)
	if err != nil || len(state.Records) != 1 || state.Records[0].Kind != "auto" {
		t.Fatal(state, err)
	}
	backup := state.Records[0]
	preview, err = d.pcPreview(id, backup.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.ApplyPCSave(preview.Token); err != nil {
		t.Fatal(err)
	}
	pcCheck(t, path, pcOld, "old")
	pcCheck(t, path, pcOther, "other")
	if count, err := d.BackupPCSave(id, ""); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	state, err = d.PCSaveLibrary("", false)
	if err != nil || len(state.Records) != 4 {
		t.Fatal(state, err)
	}
	pcWrite(t, filepath.Join(state.Folder, backup.ID, "files"), pcOld, "0", "corrupt")
	if _, e := d.pcPreview(id, backup.ID, ""); e == nil || !strings.Contains(e.Error(), "校验") {
		t.Fatal("corrupt backup accepted", e)
	}
	if w, e := d.PS5RawWorkspaces(); e != nil || len(w) != 0 {
		t.Fatal("PC records leaked into PS5", w, e)
	}
}

func TestPCProfileDiscoveryAndNewSlot(t *testing.T) {
	d, manual := pcFixture(t)
	path := filepath.Join(os.Getenv("APPDATA"), "app.skuza.vodka", "data", "A", "saves")
	other := filepath.Join(os.Getenv("LOCALAPPDATA"), "VIctoryBogdy", "data", "B", "saves")
	pcSeed(t, path, pcOld, "first")
	pcSeed(t, other, pcOther, "second")
	pcSeed(t, filepath.Join(os.Getenv("LOCALAPPDATA"), "ignored", "data", "C", "saves"), pcOld, "outside")
	state, err := d.PCSaveLibrary("", false)
	if err != nil || len(state.Profiles) != 2 {
		t.Fatal(state, err)
	}
	autoID := state.Selected
	state = pcSelect(t, d, filepath.Dir(manual))
	if len(state.Profiles) != 3 || state.Selected == autoID {
		t.Fatal(state)
	}
	preview, err := d.pcPreview(state.Selected, "", filepath.Join(path, pcOld))
	if err != nil || preview.Previous.Name != "" {
		t.Fatal(preview, err)
	}
	if e := d.ApplyPCSave(preview.Token); e != nil {
		t.Fatal(e)
	}
	pcCheck(t, manual, pcOld, "first")
	pcCheck(t, other, pcOther, "second")
	if count, e := d.BackupPCSave(state.Selected, pcOld); count != 1 || e != nil {
		t.Fatal(count, e)
	}
	state, err = d.PCSaveLibrary("", false)
	if err != nil || len(state.Records) != 1 {
		t.Fatal(state, err)
	}
	if _, e := d.pcPreview(autoID, state.Records[0].ID, ""); e == nil {
		t.Fatal("cross-profile record accepted")
	}
	if _, e := d.BackupPCSave(state.Selected, "../"+pcOld); e == nil {
		t.Fatal("bad slot accepted")
	}
	if _, e := d.pcPreview(state.Selected, "../record", ""); e == nil {
		t.Fatal("bad record accepted")
	}
	s, e := pcsaves.Read(filepath.Join(path, pcOld))
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	if e = s.Export(dir); e != nil {
		t.Fatal(e)
	}
	pcCheck(t, dir, pcOld, "first")
	if s.Export(dir) == nil {
		t.Fatal("export overwrote an existing slot")
	}
}

func TestPCSaveGuards(t *testing.T) {
	for _, scenario := range []string{"source", "target", "duplicate", "backup failure", "expired", "directory change", "partial", "extra file", "same name"} {
		t.Run(scenario, func(t *testing.T) {
			d, path := pcFixture(t)
			pcSeed(t, path, pcOld, "old")
			name := pcNew
			if scenario == "same name" {
				name = pcOld
			}
			source := pcSeed(t, t.TempDir(), name, "new")
			state := pcSelect(t, d, path)
			if scenario == "partial" {
				if e := os.Remove(filepath.Join(source, "v1", "manifest")); e != nil {
					t.Fatal(e)
				}
			}
			if scenario == "extra file" {
				pcWrite(t, path, pcOld, "unexpected", "preserve")
			}
			if scenario == "duplicate" {
				pcSeed(t, path, pcNew, "duplicate")
			}
			preview, err := d.pcPreview(state.Selected, "", source)
			if scenario == "partial" || scenario == "duplicate" || scenario == "extra file" {
				if err == nil {
					t.Fatal("ambiguous or malformed input accepted")
				}
				pcCheck(t, path, pcOld, "old")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			expected := "old"
			switch scenario {
			case "source":
				pcSeed(t, filepath.Dir(source), name, "changed")
			case "target":
				pcSeed(t, path, pcOld, "progress")
				expected = "progress"
			case "backup failure":
				if e := os.WriteFile(d.ps5transfer.backupRootOverride, []byte("not a directory"), 0600); e != nil {
					t.Fatal(e)
				}
			case "expired":
				d.pc.pending.expires = time.Now().Add(-time.Minute)
			case "directory change":
				d.ps5transfer.backupRootOverride = t.TempDir()
			case "same name":
				expected = "new"
			}
			err = d.ApplyPCSave(preview.Token)
			if (err == nil) != (scenario == "same name") {
				t.Fatal("unexpected result", err)
			}
			pcCheck(t, path, pcOld, expected)
		})
	}
}

func TestPCModuleCopyAndWriteBack(t *testing.T) {
	d, path := pcFixture(t)
	defer d.ShutdownExternalModules()
	defer d.StopHostBridge()
	pcSeed(t, path, pcOld, "personal")
	state := pcSelect(t, d, path)
	moduleDir := writeTestExternalModule(t, os.Getenv("XCSAVE_MODULES_DIR"), "pcdemo", `{
        "schemaVersion":1,"apiVersion":2,"id":"pcdemo","version":"1.0.0","name":"PC Demo",
        "platforms":["pc"],"titleIds":["GTA6"],"workspaceMode":"required","ui":"none",
        "entry":{"type":"external","command":"cmd","args":["/c","echo %XCSAVE_WORKSPACE_PLATFORM% %XCSAVE_WORKSPACE_TITLE_ID% %XCSAVE_WORKSPACE_PATH%>location.txt"],"openMode":"none"}
    }`, nil)
	workspace, err := d.PreparePCModule(state.Selected, pcOld, "pcdemo")
	if err != nil {
		t.Fatal(err)
	}
	m, err := d.moduleWorkspace(workspace)
	if err != nil || m.WorkspaceDir == path || !m.LocalOnly || m.PackPath != "" || m.Host != "pc" || len(m.Images) != 0 {
		t.Fatal(m, err)
	}
	pcCheck(t, m.WorkspaceDir, pcOld, "personal")
	for _, manifest := range []externalModuleManifest{
		{ID: "pcdemo", Platforms: []string{"ps5"}, TitleIDs: []string{"GTA6"}},
		{ID: "another", Platforms: []string{"pc"}, TitleIDs: []string{"GTA6"}},
		{ID: "pcdemo", Platforms: []string{"pc"}, TitleIDs: []string{"another"}},
	} {
		if _, err = d.selectExternalWorkspace(manifest, workspace); err == nil {
			t.Fatal("wrong editor accepted")
		}
	}
	if runtime.GOOS == "windows" {
		if _, e := d.LaunchExternalModule("pcdemo", workspace); e != nil {
			t.Fatal(e)
		}
		deadline := time.Now().Add(6 * time.Second)
		for {
			raw, _ := os.ReadFile(filepath.Join(moduleDir, "location.txt"))
			if strings.HasPrefix(string(raw), "pc GTA6 ") && strings.Contains(string(raw), workspace) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("missing copy environment: %q", raw)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	pcSeed(t, m.WorkspaceDir, pcOld, "edited")
	pcCheck(t, path, pcOld, "personal")
	v, err := d.pcPreview(state.Selected, workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.ApplyPCSave(v.Token); err != nil {
		t.Fatal(err)
	}
	pcCheck(t, path, pcOld, "edited")
	next, err := d.PCSaveLibrary("", false)
	if err != nil || len(next.Records) != 2 {
		t.Fatal(next, err)
	}
	for _, r := range next.Records {
		if r.Kind == "auto" {
			pcCheck(t, filepath.Join(next.Folder, r.ID, "files"), pcOld, "personal")
			if _, err := d.pcWorkspace(r.ID, "pcdemo"); err == nil {
				t.Fatal("module opened backup for editing")
			}
		}
	}
}
