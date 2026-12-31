//go:build !windows && !darwin && !android && !ios

package main

// Other development builds do not have a platform vault. The session file
// is still written with owner-only permissions; desktop packaging should add
// the platform secure-store implementation before release.
func protectAccountSecret(raw []byte) ([]byte, error) {
	return raw, nil
}

func unprotectAccountSecret(raw []byte) ([]byte, error) {
	return raw, nil
}
