package main

import (
	"strings"
	"testing"

	"xcsave/modulehub"
	"xcsavebeta/pstitle"
)

// PS5TitleDataLicense exposes the embedded MIT notice for the PlayStation
// Title ID snapshot. The snapshot itself is used by pstitle.Lookup.
func (d *Desktop) PS5TitleDataLicense() string {
	return pstitle.License
}

// Keep the offline index on the host. Only send records for titles the user owns.
func (d *Desktop) LibraryTitles(ids []string) []modulehub.GameProfile {
	rows := make([]modulehub.GameProfile, 0)
	for _, id := range ids {
		info, ok := pstitle.Lookup(id)
		if !ok || info.ID != strings.ToUpper(strings.TrimSpace(id)) {
			continue
		}
		group := ""
		if info.ConceptID != "" && strings.Trim(info.ConceptID, "0") != "" && info.ConceptID != "-" {
			group = "ps-" + info.ConceptID
		}
		rows = append(rows, modulehub.GameProfile{Platform: "ps5", TitleID: info.ID, Name: info.Name, Region: info.Region, SeriesKey: group})
	}
	if !testing.Testing() {
		applyCachedArtwork(rows)
		scheduleArtwork(rows)
	}
	return rows
}

// SameGameTitles lists regional Title IDs for the same PlayStation concept.
func (d *Desktop) SameGameTitles(titleID string) []modulehub.GameProfile {
	ids := make([]string, 0)
	for _, title := range pstitle.Regional(titleID) {
		ids = append(ids, title.ID)
	}
	if len(ids) == 0 && strings.TrimSpace(titleID) != "" {
		ids = append(ids, strings.ToUpper(strings.TrimSpace(titleID)))
	}
	return d.LibraryTitles(ids)
}
