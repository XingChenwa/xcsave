// Package modules lists the game modules compiled into this build.
//
// The host no longer ships a built-in game module. A module integration adds
// its package/registration here (or replaces this registry with the external
// module host described in docs/game-modules/MODULE-PLATFORM-V2.zh-CN.md).
//
// Adding a compiled Go module is intentionally two steps:
//  1. create desktop-wails/modules/<your-game>/ with module.json, module.go,
//     assets/ and testdata/;
//  2. register its constructor below.
//
// The host, game library and editor never import a specific module package.
package modules

import "xcsavebeta/gamemodule"

// RegisterAll adds every compiled game module to the host registry in the
// order they should appear in the game library. There are currently no
// built-in game modules.
func RegisterAll(registry *gamemodule.Registry) error {
	_ = registry
	return nil
}
