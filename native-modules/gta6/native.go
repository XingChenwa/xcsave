package gta6

import "net/http"

// NewHandler creates an isolated editor session using explicit host paths.
// The engine and save implementation are retained from the existing module.
func NewHandler(assetsDir, workspaceDir, workspaceID, token string) http.Handler {
	return newServer(assetsDir, workspaceDir, workspaceID, token)
}
