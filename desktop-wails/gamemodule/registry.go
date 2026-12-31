package gamemodule

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

// Registry is a small in-memory module registry. Runtime installation of
// modules is intentionally out of scope for v0.1; the host registers compiled
// modules explicitly.
type Registry struct {
	mu      sync.RWMutex
	modules map[string]GameModule
	order   []string
}

func NewRegistry() *Registry {
	return &Registry{modules: map[string]GameModule{}}
}

func (r *Registry) Register(module GameModule) error {
	if module == nil {
		return fmt.Errorf("module is nil")
	}
	manifest := module.Manifest()
	if err := ValidateManifest(manifest); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.modules[manifest.ID]; exists {
		return fmt.Errorf("module %q is already registered", manifest.ID)
	}
	r.modules[manifest.ID] = module
	r.order = append(r.order, manifest.ID)
	return nil
}

func (r *Registry) Get(id string) (GameModule, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	module, ok := r.modules[id]
	return module, ok
}

// First returns the module marked default in its manifest, or the first
// registered module. It is used as the default selection when no save or
// explicit module id is available.
func (r *Registry) First() (GameModule, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.order) == 0 {
		return nil, false
	}
	for _, id := range r.order {
		if module := r.modules[id]; module.Manifest().Default {
			return module, true
		}
	}
	module, ok := r.modules[r.order[0]]
	return module, ok
}

// All returns the registered modules in registration order.
func (r *Registry) All() []GameModule {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]GameModule, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.modules[id])
	}
	return out
}

// ByTitleID finds the module that declares the given PlayStation title id.
func (r *Registry) ByTitleID(titleID string) (GameModule, bool) {
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if titleID == "" {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, id := range r.order {
		module := r.modules[id]
		for _, candidate := range module.Manifest().TitleIDs {
			if strings.EqualFold(strings.TrimSpace(candidate), titleID) {
				return module, true
			}
		}
	}
	return nil, false
}

func (r *Registry) Manifests() []Manifest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Manifest, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.modules[id].Manifest())
	}
	return out
}

func (r *Registry) ByPlatform(platform Platform) []GameModule {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []GameModule
	for _, id := range r.order {
		module := r.modules[id]
		for _, candidate := range module.Manifest().Platforms {
			if candidate == platform {
				out = append(out, module)
				break
			}
		}
	}
	return out
}

// LoadManifest reads and validates a module.json file. It does not execute or
// register anything; the host decides how compiled modules are wired.
func LoadManifest(path string) (Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	return ParseManifest(raw)
}

// ParseManifest decodes and validates an in-memory manifest. Hosts that embed
// module metadata at build time can use this without copying the file to disk.
func ParseManifest(raw []byte) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("module manifest: %w", err)
	}
	if err := ValidateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}
