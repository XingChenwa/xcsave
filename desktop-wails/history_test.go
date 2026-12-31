package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveVersionRestoreIsolationAndTamper(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	root := t.TempDir()
	d.ps5transfer.backupRootOverride = root
	dir, workspace := writeTestRawWorkspace(t, root, "sample")
	if e := os.MkdirAll(filepath.Join(dir, "files"), 0700); e != nil {
		t.Fatal(e)
	}
	write := func(path, s string) {
		t.Helper()
		if e := os.WriteFile(path, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
	}
	read := func(path string) string {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	write(filepath.Join(dir, "files", "backup"), "raw")
	write(filepath.Join(dir, "metadata.db"), "metadata")
	const slot = "image-000/sdimg_fake/slot"
	first, e := d.SaveVersions("sample", false)
	if e != nil || len(first) != 1 || !first[0].Locked {
		t.Fatalf("initial=%#v %v", first, e)
	}
	write(filepath.Join(workspace, slot), "new")
	rows, e := d.SaveVersions("sample", false)
	if e != nil || len(rows) != 2 {
		t.Fatalf("changed=%#v %v", rows, e)
	}
	manual, e := d.SaveVersions("sample", true)
	if e != nil || len(manual) != 3 {
		t.Fatal(e)
	}
	objects := filepath.Join(dir, "local", "versions", "objects")
	if entries, e := os.ReadDir(objects); e != nil || len(entries) != 2 {
		t.Fatal("duplicate content", entries, e)
	}
	if _, e = d.UpdateSaveVersion("sample", first[0].ID, "", "", "", false, true); e == nil {
		t.Fatal("removed original")
	}
	if _, e = d.UpdateSaveVersion("sample", rows[0].ID, "版本 A", "测试", "锁定", true, false); e != nil {
		t.Fatal(e)
	}
	if _, e = d.UpdateSaveVersion("sample", rows[0].ID, "", "", "", false, true); e == nil {
		t.Fatal("removed locked")
	}
	if _, e = d.UpdateSaveVersion("sample", manual[0].ID, "", "", "", false, true); e != nil {
		t.Fatal(e)
	}
	if read(filepath.Join(objects, rows[0].Files[slot])) != "new" {
		t.Fatal("pruned referenced data")
	}
	copyDir, e := d.RestoreSaveVersion("sample", first[0].ID)
	if e != nil {
		t.Fatal(e)
	}
	if copyDir == dir || read(filepath.Join(workspace, slot)) != "new" || read(filepath.Join(copyDir, rawWorkspaceRel, slot)) != "original" || read(filepath.Join(copyDir, "metadata.db")) != "metadata" || read(filepath.Join(copyDir, "files", "backup")) != "raw" {
		t.Fatal("copy is not independent")
	}
	if _, e = d.ps5transfer.rawWorkspaceByID(rawWorkspaceID(copyDir)); e != nil {
		t.Fatal("restored copy not indexed", e)
	}
	write(filepath.Join(objects, first[0].Files[slot]), "broken")
	if _, e = d.RestoreSaveVersion("sample", first[0].ID); e == nil {
		t.Fatal("accepted corrupt content")
	}
	m, _ := d.ps5transfer.rawWorkspaceByID("sample")
	if _, e = restoreCopy(m, SaveVersion{Files: map[string]string{"image-000/../../outside": rows[0].Files[slot]}}); e == nil {
		t.Fatal("accepted traversal")
	}
}
func TestManageModuleLifecycle(t *testing.T) {
	f := newStoreFixture(t)
	target := f.installPrevious(t)
	d := f.desktop
	id := f.manifest.ID
	manage := func(action, value string) {
		t.Helper()
		if e := d.ManageModule(id, action, value); e != nil {
			t.Fatal(action, e)
		}
	}
	manage("disable", "")
	if _, e := d.LaunchExternalModule(id, ""); e == nil {
		t.Fatal("launched disabled package")
	}
	if !d.ModuleCatalog()[0].Disabled || d.ModuleCatalog()[0].Compatible {
		t.Fatal("disabled module advertised")
	}
	manage("enable", "")
	manage("pin", "")
	if _, e := d.StartModuleInstall(id, f.manifest.Version); e == nil {
		t.Fatal("changed a pinned package")
	}
	manage("unpin", "")
	if _, e := d.StartModuleInstall(id, f.manifest.Version); e != nil {
		t.Fatal(e)
	}
	if s := waitTransferFinished(t, d); s.State != "complete" {
		t.Fatal(s.Error)
	}
	info, e := d.ModuleManagement(id)
	if e != nil || len(info.Revisions) != 1 || info.Revisions[0].Version != "1.0.0" {
		t.Fatal(info, e)
	}
	if e = d.ManageModule(id, "rollback", "../"); e == nil {
		t.Fatal("invalid key")
	}
	manage("rollback", info.Revisions[0].Key)
	if _, e := os.Stat(filepath.Join(target, "old-marker")); e != nil {
		t.Fatal(e)
	}
	manage("config", `{"theme":"gold"}`)
	manage("uninstall", "keep")
	if len(d.ModuleCatalog()) != 0 {
		t.Fatal("module still installed")
	}
	info, e = d.ModuleManagement(id)
	if e != nil || info.Preferences.Config == "" || len(info.Revisions) != 0 {
		t.Fatal(info, e)
	}
}

func TestInspectInstallLocalPackage(t *testing.T){
 f:=newStoreFixture(t)
 archive:=filepath.Join(t.TempDir(),"module.zip")
 if e:=os.WriteFile(archive,f.archive,0600);e!=nil{t.Fatal(e)}
 d:=f.desktop
 preview,e:=d.InspectLocalModule(archive)
 if e!=nil||preview.Digest!=f.release.SHA256{t.Fatal(preview,e)}
 if d.InstallLocalModule(archive,"wrong")==nil{t.Fatal("digest mismatch accepted")}
 if len(d.ModuleCatalog())!=0{t.Fatal("installed before confirmation")}
 if e=d.InstallLocalModule(archive,preview.Digest);e!=nil{t.Fatal(e)}
 items:=d.ModuleCatalog()
 if len(items)!=1||items[0].Running||items[0].ID!=f.manifest.ID{t.Fatal(items)}
 if e=d.ManageModule(items[0].ID,"uninstall","clean");e!=nil{t.Fatal(e)}
 if len(d.ModuleCatalog())!=0{t.Fatal("unexpected installed package")}
}

func TestPackagedDemos(t *testing.T){
 path:=os.Getenv("XCSAVE_TEST_GUIDES")
 if path==""{t.Skip("set XCSAVE_TEST_GUIDES to test packaged guides")}
 f:=newStoreFixture(t)
 for _,name:=range []string{"standard-editor-demo","native-form-demo","external-module-demo"}{
  archive:=filepath.Join(path,name+".zip")
  p,e:=f.desktop.InspectLocalModule(archive);if e!=nil{t.Fatal(name,e)}
  if e=f.desktop.InstallLocalModule(archive,p.Digest);e!=nil{t.Fatal(name,e)}
 }
}
