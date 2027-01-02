package main

import "fmt"

// Beta channel identity. These are the only place where the desktop beta
// channel identifies itself; build scripts inject betaVersion / betaBuild /
// betaCommit through -ldflags -X.
const (
	betaChannel          = "stable"
	betaProductName      = "xcsave"
	betaProductID        = "fun.xcsave"
	betaSingleInstanceID = betaProductID
	betaArtifactPrefix   = "xcsave"
)

// Synced from beta/channel.json by scripts/client-version.mjs.
var (
	betaVersion = "1.0.102"
	betaBuild   = "11553"
	betaCommit  = "local"
)

func desktopVersionLine() string {
	return fmt.Sprintf("%s v%s (build %s, channel %s, commit %s)", betaArtifactPrefix, betaVersion, betaBuild, betaChannel, betaCommit)
}

// AppInfo is what the frontend reads to show the channel badge and version.
type AppInfo struct {
	Product      string `json:"product"`
	ProductID    string `json:"productId"`
	Channel      string `json:"channel"`
	Version      string `json:"version"`
	Build        string `json:"build"`
	Commit       string `json:"commit"`
	ArtifactName string `json:"artifactName"`
}

// AppInfo returns the beta channel identity to the UI.
func (d *Desktop) AppInfo() AppInfo {
	return AppInfo{
		Product:      betaProductName,
		ProductID:    betaProductID,
		Channel:      betaChannel,
		Version:      betaVersion,
		Build:        betaBuild,
		Commit:       betaCommit,
		ArtifactName: betaArtifactPrefix,
	}
}
