package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyPlaintextPackRebuildsOnlyUnambiguousImages(t *testing.T) {
	for _, kind := range []string{"local-duplicate", "local-order", "local-metadata", "console-missing", "local-missing", "ambiguous"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			pack := filepath.Join(dir, "local", "imported.zip")
			members := map[string][]byte{"image-000/slot-a/sce_sys/param.sfo": librarySFO("PPSA00001"), "image-000/slot-a/data.bin": []byte("untouched")}
			r := ps5DownloadRecord{Schema: 1, LocalOnly: true}
			input := []rawImageInput{{Leaf: "slot-a", EntryID: 1}}
			good := true
			switch kind {
			case "local-duplicate":
				input = append(input, input[0])
			case "local-order":
				members["image-001/slot-b/data.bin"] = []byte("second")
				input = []rawImageInput{{Index: 0, Leaf: "slot-b", EntryID: 2}, {Index: 1, Leaf: "slot-a", EntryID: 1}}
			case "local-metadata":
				input = nil
			case "console-missing":
				r.LocalOnly = false
				input = append(input, rawImageInput{Index: 1, Leaf: "slot-b", EntryID: 2})
				good = false
			case "local-missing":
				r.Entries = []PS5TransferSave{{ID: 1}, {ID: 2}}
				input = append(input, rawImageInput{Index: 1, Leaf: "slot-b", EntryID: 2})
				good = false
			case "ambiguous":
				input = append(input, rawImageInput{Leaf: "slot-a", EntryID: 2})
				good = false
			}
			rawUploadWriteZip(t, pack, members)
			before, _ := os.ReadFile(pack)
			manifest, err := buildRawWorkspaceMode(dir, pack, r, input, nil, true)
			if good {
				if err != nil || len(manifest.Images) == 0 || manifest.Images[0].Leaf != "slot-a" || manifest.Images[0].Index != 0 {
					t.Fatal("legacy mapping", manifest.Images, err)
				}
			} else if err == nil {
				t.Fatal("accepted incomplete or ambiguous import")
			} else if _, statErr := os.Stat(filepath.Join(dir, rawWorkspaceRel)); !os.IsNotExist(statErr) {
				t.Fatal("partial workspace published")
			}
			after, _ := os.ReadFile(pack)
			if !bytes.Equal(before, after) {
				t.Fatal("original package modified")
			}
		})
	}
}

func TestImportMismatchGivesCountsAndRecovery(t *testing.T) {
	message := importImageCountError(3, 1).Error()
	for _, expected := range []string{"记录 3 个", "包内 1 个", "同一次备份", "local/workspace", "不要删除"} {
		if !strings.Contains(message, expected) {
			t.Fatal("missing recovery guidance", expected)
		}
	}
}
