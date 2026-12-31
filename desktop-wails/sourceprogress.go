package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"xcsave/modulehub/saveshare"
)

// Read only the selected save's bounded sibling metadata, never another save's
// progress or account fields. Missing metadata does not prevent replacement.
func inspectRawSaveProgress(name string, data []byte, slot *saveshare.Slot) {
	dir := filepath.Dir(name)
	if strings.EqualFold(filepath.Base(dir), "saves") {
		dir = filepath.Dir(dir)
	}
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer root.Close()
		f, err := root.Open("sce_sys/param.sfo")
		if err == nil {
			defer f.Close()
			info, statErr := f.Stat()
			if statErr == nil && info.Mode().IsRegular() && info.Size() <= 1<<20 {
				meta, readErr := io.ReadAll(io.LimitReader(f, (1<<20)+1))
				if readErr == nil && len(meta) <= 1<<20 {
					title, id, parseErr := saveshare.Metadata(meta)
					if parseErr == nil {
						slot.Title, slot.TitleID, slot.Progress = title, id, saveshare.ProgressOf(meta)
					}
				}
			}
		}
	}
	if slot.TitleID != "" {
		slot.Progress = saveshare.WithStoryPercent(slot.TitleID, slot.Progress, data)
	} else if percent, ok := saveshare.StoryPercent(data); ok {
		slot.Progress = fmt.Sprintf("%d%%", percent)
	}
}
