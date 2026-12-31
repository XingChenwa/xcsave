package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// workspaceBackupFolders identifies a local source copy, independently of its
// display names. No input filename is used as an output filesystem path.
func workspaceBackupFolders(m RawWorkspaceManifest) ([]string, error) {
	physical, err := filepath.EvalSymlinks(m.WorkspaceDir)
	if err != nil {
		return nil, err
	}
	physical, err = filepath.Abs(physical)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		physical = strings.ToLower(physical)
	}
	source := "source-unknown"
	if m.LocalOnly {
		source = "local"
	} else if strings.TrimSpace(m.HostID) != "" {
		source = backupFolderSegment("device-", m.HostID)
	} else if strings.TrimSpace(m.Host) != "" {
		source = backupFolderSegment("address-", m.Host)
	}
	titles := make(map[string]bool)
	for _, title := range m.Titles {
		id := strings.ToUpper(strings.TrimSpace(title.TitleID))
		if id != "" && id != "UNKNOWN" {
			titles[id] = true
		}
	}
	ordered := make([]string, 0, len(titles))
	for title := range titles {
		ordered = append(ordered, title)
	}
	sort.Strings(ordered)
	game := "game-unknown"
	if len(ordered) == 1 {
		game = backupFolderSegment("game-", ordered[0])
	} else if len(ordered) > 1 {
		game = "games-" + backupFolderDigest(strings.Join(ordered, "\n"))
	}
	return []string{source, backupFolderSegment("user-", m.Owner), game, "copy-" + backupFolderDigest(physical+"\x00"+m.ID)}, nil
}

func backupFolderSegment(prefix, value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return prefix + "unknown"
	}
	valid := len(value) <= 24
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' || char == '_') {
			valid = false
			break
		}
	}
	if valid {
		return prefix + value
	}
	return prefix + backupFolderDigest(value)
}

// A compact storage key for names that cannot be used verbatim in a directory.
func backupFolderDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:12])
}
