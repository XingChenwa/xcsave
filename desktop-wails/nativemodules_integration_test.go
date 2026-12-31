//go:build native_modules_test

package main

import "testing"

func TestCompiledMobileNativeEditorsOpenReadAndStop(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	desktop := NewDesktop()
	defer desktop.ShutdownExternalModules()
	var opened ModuleUIPresentation
	desktop.externalRuntime().openUI = func(p ModuleUIPresentation) error { opened = p; return nil }
	packages := nativeModulePackages()
	if len(packages) != 2 {
		t.Fatal("unexpected compiled mobile catalog", len(packages))
	}
	for _, pkg := range packages {
		t.Run(pkg.Manifest.ID, func(t *testing.T) {
			info, err := desktop.launchNativeModule(pkg, RawWorkspaceManifest{}, ModulePreferences{})
			if err != nil || !info.Running || !info.Bundled {
				t.Fatal(info, err)
			}
			if opened.ID != pkg.Manifest.ID || opened.SessionID == "" {
				t.Fatal(opened)
			}
			for range 2 {
				doc, err := desktop.ModuleForm(opened.ID, opened.SessionID)
				if err != nil || doc.SchemaVersion == 0 {
					t.Fatal(doc, err)
				}
			}
			if desktop.externalRuntime().running[opened.ID].portable != nil {
				t.Fatal("native session created a portable VM")
			}
			desktop.StopExternalModule(opened.ID)
			if _, err := desktop.ModuleForm(opened.ID, opened.SessionID); err == nil {
				t.Fatal("stopped session accepted request")
			}
		})
	}
}
