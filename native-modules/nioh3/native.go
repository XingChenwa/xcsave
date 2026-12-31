package nioh3

import "net/http"

// NewHandler never changes process environment or shares mutable sessions.
func NewHandler(workspaceID, workspaceDir, dataDir, configuration, token string) http.Handler {
	return &editor{token: token, state: startupWithConfig(workspaceID, workspaceDir, dataDir, configuration)}
}
