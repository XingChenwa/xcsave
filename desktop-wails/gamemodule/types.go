// Package gamemodule defines the contract between the xcsave desktop host and
// a game module. The first module is GTA VI; this package is intentionally
// independent of storage formats and of the Wails service layer so a game
// module can be reviewed and tested on its own.
package gamemodule

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

type Platform string

const (
	PlatformPS5  Platform = "ps5"
	PlatformXbox Platform = "xbox"
	PlatformPC   Platform = "pc"
)

// Localized accepts either a plain string or {"zh": "...", "en": "..."}.
type Localized struct {
	Zh string `json:"zh"`
	En string `json:"en"`
}

func (l *Localized) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		l.Zh, l.En = text, text
		return nil
	}
	var pair struct {
		Zh string `json:"zh"`
		En string `json:"en"`
	}
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	l.Zh, l.En = pair.Zh, pair.En
	return nil
}

// Display returns the best label for the current (Chinese) host UI. Modules
// may provide only one language; both are kept in the manifest for future
// localization work.
func (l Localized) Display() string {
	if strings.TrimSpace(l.Zh) != "" {
		return strings.TrimSpace(l.Zh)
	}
	return strings.TrimSpace(l.En)
}

type Entry struct {
	Type string `json:"type"`
}

type Assets struct {
	Cover string `json:"cover,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

// Manifest is module.json. See docs/game-modules/README.zh-CN.md.
type Manifest struct {
	SchemaVersion  int        `json:"schemaVersion"`
	ID             string     `json:"id"`
	Name           Localized  `json:"name"`
	ShortName      Localized  `json:"shortName,omitempty"`
	Subtitle       Localized  `json:"subtitle,omitempty"`
	Description    Localized  `json:"description,omitempty"`
	Platforms      []Platform `json:"platforms"`
	Version        string     `json:"version"`
	APIVersion     int        `json:"apiVersion"`
	MinHostVersion string     `json:"minHostVersion,omitempty"`
	Entry          Entry      `json:"entry"`
	Default        bool       `json:"default,omitempty"`
	Capabilities   []string   `json:"capabilities"`
	SaveExtensions []string   `json:"saveExtensions,omitempty"`
	TitleIDs       []string   `json:"titleIds,omitempty"`
	Assets         Assets     `json:"assets,omitempty"`
	CategoryCount  int        `json:"categoryCount,omitempty"`
	Docs           string     `json:"docs,omitempty"`
	ArtMode        string     `json:"artMode,omitempty"`
	// SlotPattern identifies save-slot files inside PS5 images/import packs.
	// Host PS5 helpers use it instead of hardcoding a game's slot names.
	SlotPattern   string               `json:"slotPattern,omitempty"`
	SlotLabels    map[string]Localized `json:"slotLabels,omitempty"`
	AutosaveSlots []string             `json:"autosaveSlots,omitempty"`
	Authors       []string             `json:"authors,omitempty"`
	License       string               `json:"license,omitempty"`
}

// SlotLabel returns the module-declared display label for a save slot file
// (for example memory.dat -> 自动保存 in GTA6), falling back to the file name.
func (m Manifest) SlotLabel(file string) string {
	leaf := slotLeaf(file)
	if leaf == "" {
		return ""
	}
	if label, ok := localizeLookup(m.SlotLabels, leaf); ok && strings.TrimSpace(label.Display()) != "" {
		return label.Display()
	}
	return leaf
}

// IsAutosaveSlot reports whether the module marks this slot file as an
// autosave. The decision belongs to the module manifest, not the host UI.
func (m Manifest) IsAutosaveSlot(file string) bool {
	leaf := strings.ToLower(slotLeaf(file))
	for _, candidate := range m.AutosaveSlots {
		if strings.ToLower(slotLeaf(candidate)) == leaf {
			return true
		}
	}
	return false
}

// MatchesSlotPattern matches a slot file name against the manifest's declared
// slotPattern. An empty pattern never matches.
func (m Manifest) MatchesSlotPattern(file string) bool {
	pattern := strings.TrimSpace(m.SlotPattern)
	if pattern == "" {
		return false
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}
	return re.MatchString(slotLeaf(file))
}

// ResolveAsset resolves a manifest-relative asset path below the module
// directory and rejects absolute paths and directory traversal.
func (m Manifest) ResolveAsset(moduleDir, relative string) (string, bool) {
	relative = strings.TrimSpace(strings.ReplaceAll(relative, "\\", "/"))
	if relative == "" || strings.HasPrefix(relative, "/") || strings.Contains(relative, ":") {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	base, err := filepath.Abs(moduleDir)
	if err != nil {
		return "", false
	}
	target, err := filepath.Abs(filepath.Join(base, clean))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}

func slotLeaf(file string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(file), "\\", "/")
	if index := strings.LastIndex(clean, "/"); index >= 0 {
		clean = clean[index+1:]
	}
	return clean
}

func localizeLookup(labels map[string]Localized, leaf string) (Localized, bool) {
	if len(labels) == 0 {
		return Localized{}, false
	}
	if label, ok := labels[leaf]; ok {
		return label, true
	}
	for key, label := range labels {
		if strings.EqualFold(slotLeaf(key), leaf) {
			return label, true
		}
	}
	return Localized{}, false
}

type SlotInfo struct {
	File      string `json:"file"`
	Inner     string `json:"inner,omitempty"`
	Name      string `json:"name,omitempty"`
	Label     string `json:"label,omitempty"`
	Progress  string `json:"progress,omitempty"`
	SaveTitle string `json:"saveTitle,omitempty"`
	Size      int64  `json:"size,omitempty"`
	Modified  bool   `json:"modified,omitempty"`
}

type SectionInfo struct {
	ID   string `json:"id"`
	Zh   string `json:"zh"`
	En   string `json:"en"`
	Icon string `json:"icon"`
}

type GroupInfo struct {
	ID       string   `json:"id"`
	Zh       string   `json:"zh"`
	En       string   `json:"en"`
	Sections []string `json:"sections"`
}

type OpenResult struct {
	Path            string        `json:"path"`
	Name            string        `json:"name"`
	Format          string        `json:"format,omitempty"`
	Slots           []SlotInfo    `json:"slots"`
	Groups          []GroupInfo   `json:"groups"`
	Sections        []SectionInfo `json:"sections"`
	PendingSections []SectionInfo `json:"pendingSections,omitempty"`
}

type ExportResult struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	Format string `json:"format,omitempty"`
}

// SectionsResult is the static section metadata a module can expose before a
// save is opened (used by the host's legacy Sections endpoint).
type SectionsResult struct {
	Groups          []GroupInfo   `json:"groups"`
	Sections        []SectionInfo `json:"sections"`
	PendingSections []SectionInfo `json:"pendingSections,omitempty"`
}

// GameModule is the boundary implemented by each game module. The host owns
// windows, platform/device services and UI; a module owns save semantics and
// returns the same generic view/operation shapes used by the editor.
type GameModule interface {
	Manifest() Manifest
	OpenPath(path string) (OpenResult, error)
	View(slot, section string, query map[string]string) (map[string]any, error)
	Apply(slot string, operations []map[string]any) (map[string]any, error)
	Undo(slot string) (map[string]any, error)
	Redo(slot string) (map[string]any, error)
	ExportSlot(slot, target string) (ExportResult, error)
	Close() error
}

// Optional capabilities a module can implement. The host checks these
// interfaces instead of importing game-specific code.
type (
	// SaveMatcher lets a module claim a file before the host falls back to the
	// first registered module.
	SaveMatcher interface {
		MatchesSave(path string) bool
	}
	// SectionProvider exposes static section metadata before a save is opened.
	SectionProvider interface {
		Sections() (SectionsResult, error)
	}
	// WholePackExporter exports the currently opened pack (all slots) for PS5
	// return. The host wires this into its PS5 upload pipeline.
	WholePackExporter interface {
		ExportWholeForUpload(packPath, outputPath string) error
	}
	// PackValidator lets the module validate a locally assembled import pack
	// before the host reports the PS5 import as complete.
	PackValidator interface {
		ValidatePack(path string) error
	}
	// PS5SaveAdapter lets a module own everything specific to a game's PS5
	// savedata bytes: building the editable import pack from a decrypted
	// GarlicSaves batch, preparing a console upload workspace from the edited
	// pack, and verifying the re-encrypted/decrypted round trip. The host keeps
	// only generic PS5 transport, crypto jobs, image bookkeeping and file
	// safety checks.
	PS5SaveAdapter interface {
		BuildImportPack(req PS5ImportPackRequest) (PS5ImportPackResult, error)
		BuildUploadWorkspace(req PS5UploadWorkspaceRequest) (PS5UploadWorkspaceResult, error)
		VerifyUploadRoundTrip(req PS5UploadVerifyRequest) error
	}
)

// PS5ImportPackRequest describes a decrypted console batch. SourceNames are the
// names submitted to the decrypt job; OriginalNames are the catalogue image
// leaves. The module maps them into its editable pack layout.
type PS5ImportPackRequest struct {
	BatchPath     string
	OutputPath    string
	SourceNames   []string
	OriginalNames []string
}

type PS5ImportPackResult struct {
	SkippedSaves int
	Notice       string
}

// PS5UploadWorkspaceRequest asks the module to extract one changed console
// savedata image from the edited pack into a workspace suitable for the
// console encryption service. ExpectedAccount is the download record account;
// modules that understand savedata metadata validate against it and return the
// account they extracted so the host can reject mixed images.
type PS5UploadWorkspaceRequest struct {
	EditedPackPath  string
	OutputPath      string
	Prefix          string
	Leaf            string
	ExpectedAccount string
}

type PS5UploadWorkspaceResult struct {
	Path       string
	Account    string
	SHA256     string
	StoryFiles []string
}

// PS5UploadVerifyRequest asks the module to verify the image that GarlicSaves
// decrypted after re-encryption against the workspace that was uploaded.
type PS5UploadVerifyRequest struct {
	WorkspacePath   string
	ReturnedZipPath string
	Leaf            string
}

var manifestIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ValidateManifest checks the fields needed by the host registry. It is kept
// conservative for v0.1: in-repository Go modules compiled into the desktop app.
func ValidateManifest(m Manifest) error {
	if m.SchemaVersion != 1 {
		return fmt.Errorf("module %q: unsupported schemaVersion %d", m.ID, m.SchemaVersion)
	}
	if !manifestIDPattern.MatchString(m.ID) {
		return fmt.Errorf("module manifest: id must match %s", manifestIDPattern.String())
	}
	if m.APIVersion != 1 {
		return fmt.Errorf("module %q: unsupported apiVersion %d", m.ID, m.APIVersion)
	}
	if len(m.Platforms) == 0 {
		return fmt.Errorf("module %q: at least one platform is required", m.ID)
	}
	for _, platform := range m.Platforms {
		switch platform {
		case PlatformPS5, PlatformXbox, PlatformPC:
		default:
			return fmt.Errorf("module %q: unknown platform %q", m.ID, platform)
		}
	}
	if m.Entry.Type != "go" {
		return fmt.Errorf("module %q: entry.type must be \"go\" in v0.1", m.ID)
	}
	if m.CategoryCount < 0 {
		return fmt.Errorf("module %q: categoryCount must not be negative", m.ID)
	}
	if m.SlotPattern != "" {
		if _, err := regexp.Compile(m.SlotPattern); err != nil {
			return fmt.Errorf("module %q: invalid slotPattern: %v", m.ID, err)
		}
	}
	for _, asset := range []string{m.Assets.Cover, m.Assets.Icon} {
		if asset == "" {
			continue
		}
		normalized := strings.ReplaceAll(asset, "\\", "/")
		if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
			return fmt.Errorf("module %q: asset path must be relative: %s", m.ID, asset)
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(normalized)))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("module %q: asset path escapes module directory: %s", m.ID, asset)
		}
	}
	return nil
}
