package gamemodule

import (
	"testing"
)

type fakeModule struct {
	manifest Manifest
}

func (f *fakeModule) Manifest() Manifest { return f.manifest }
func (f *fakeModule) OpenPath(string) (OpenResult, error) {
	return OpenResult{}, nil
}
func (f *fakeModule) View(string, string, map[string]string) (map[string]any, error) {
	return nil, nil
}
func (f *fakeModule) Apply(string, []map[string]any) (map[string]any, error) {
	return nil, nil
}
func (f *fakeModule) Undo(string) (map[string]any, error) { return nil, nil }
func (f *fakeModule) Redo(string) (map[string]any, error) { return nil, nil }
func (f *fakeModule) ExportSlot(string, string) (ExportResult, error) {
	return ExportResult{}, nil
}
func (f *fakeModule) Close() error { return nil }

func sampleManifest(id string, platforms ...Platform) Manifest {
	return Manifest{
		SchemaVersion: 1,
		ID:            id,
		Name:          Localized{Zh: "测试模块", En: "Test module"},
		Platforms:     platforms,
		Version:       "1.0.0",
		APIVersion:    1,
		Entry:         Entry{Type: "go"},
		Capabilities:  []string{"view"},
	}
}

func TestRegistryRegisterAndFilter(t *testing.T) {
	registry := NewRegistry()
	ps5 := &fakeModule{manifest: sampleManifest("ps5-module", PlatformPS5)}
	cross := &fakeModule{manifest: sampleManifest("cross-module", PlatformXbox, PlatformPC)}
	if err := registry.Register(ps5); err != nil {
		t.Fatalf("register ps5: %v", err)
	}
	if err := registry.Register(cross); err != nil {
		t.Fatalf("register cross: %v", err)
	}
	if err := registry.Register(ps5); err == nil {
		t.Fatal("duplicate module should be rejected")
	}
	if got := len(registry.Manifests()); got != 2 {
		t.Fatalf("manifests = %d, want 2", got)
	}
	if got := len(registry.ByPlatform(PlatformPS5)); got != 1 {
		t.Fatalf("PS5 modules = %d, want 1", got)
	}
	if got := len(registry.ByPlatform(PlatformPC)); got != 1 {
		t.Fatalf("PC modules = %d, want 1", got)
	}
	if got := len(registry.ByPlatform(PlatformXbox)); got != 1 {
		t.Fatalf("Xbox modules = %d, want 1", got)
	}
}

func TestValidateRejectsUnknownPlatformAndSidecar(t *testing.T) {
	manifest := sampleManifest("bad", Platform("switch"))
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("unknown platform should be rejected")
	}
	manifest = sampleManifest("sidecar", PlatformPS5)
	manifest.Entry.Type = "sidecar"
	if err := ValidateManifest(manifest); err == nil {
		t.Fatal("sidecar entry should be rejected by v0.1")
	}
}

func TestManifestValidationAndHelpers(t *testing.T) {
	manifest := sampleManifest("valid-module", PlatformPS5)
	manifest.SlotPattern = `^SAVE\d+$`
	manifest.SlotLabels = map[string]Localized{"AUTO": {Zh: "自动", En: "Auto"}}
	manifest.AutosaveSlots = []string{"AUTO"}
	manifest.Assets = Assets{Cover: "assets/cover.png"}
	if err := ValidateManifest(manifest); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if manifest.SlotLabel("AUTO") != "自动" || !manifest.IsAutosaveSlot("AUTO") || manifest.IsAutosaveSlot("SAVE1") {
		t.Fatal("slot helper mismatch")
	}
	if !manifest.MatchesSlotPattern("SAVE12") || manifest.MatchesSlotPattern("SAVE") {
		t.Fatal("custom slot pattern mismatch")
	}
	if resolved, ok := manifest.ResolveAsset(".", "assets/cover.png"); !ok || resolved == "" {
		t.Fatal("relative asset must resolve")
	}
	if _, ok := manifest.ResolveAsset(".", "../cover.png"); ok {
		t.Fatal("escaping asset path must be rejected")
	}

	bad := manifest
	bad.ID = "Bad ID"
	if err := ValidateManifest(bad); err == nil {
		t.Fatal("invalid id should be rejected")
	}
	bad = manifest
	bad.SlotPattern = "(["
	if err := ValidateManifest(bad); err == nil {
		t.Fatal("invalid slotPattern should be rejected")
	}
	bad = manifest
	bad.Assets.Cover = "../escape.png"
	if err := ValidateManifest(bad); err == nil {
		t.Fatal("escaping asset path should be rejected")
	}
}

func TestRegistryLookupHelpers(t *testing.T) {
	registry := NewRegistry()
	first := sampleManifest("first-module", PlatformPS5)
	first.TitleIDs = []string{"PPSA00001"}
	second := sampleManifest("second-module", PlatformPC)
	second.TitleIDs = []string{"PPSA00002"}
	if err := registry.Register(&fakeModule{manifest: first}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(&fakeModule{manifest: second}); err != nil {
		t.Fatal(err)
	}
	if module, ok := registry.First(); !ok || module.Manifest().ID != "first-module" {
		t.Fatalf("first = %v / %v", module, ok)
	}
	if module, ok := registry.ByTitleID("ppsa00002"); !ok || module.Manifest().ID != "second-module" {
		t.Fatalf("ByTitleID = %v / %v", module, ok)
	}
	if _, ok := registry.ByTitleID("PPSA99999"); ok {
		t.Fatal("unknown title id should not match")
	}
}
