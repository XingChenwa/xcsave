// Package pstitle re-exports the shared PlayStation Title ID index.
package pstitle

import hub "xcsave/modulehub/pstitle"

// License is the upstream MIT license text, embedded so binaries carry it too.
var License = hub.License

type Title = hub.Title

// Lookup resolves PPSA01547, PPSA01547_00, CUSA00001 and similar identifiers.
func Lookup(titleID string) (Title, bool) {
	return hub.Lookup(titleID)
}

func Count() int {
	return hub.Count()
}

func SameGame(a, b string) bool {
	return hub.SameGame(a, b)
}

func Regional(titleID string) []Title {
	return hub.Regional(titleID)
}

// LoadError reports a malformed embedded snapshot; it is nil in normal builds.
func LoadError() error {
	return hub.LoadError()
}
