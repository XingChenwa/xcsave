package main

import (
	"encoding/json"
	"testing"
)

func TestPS5UploadStatusRetainsSlotContext(t *testing.T) {
	manager := &ps5TransferManager{uploadStatus: PS5UploadStatus{
		State: transferStateUploadComplete, ModuleID: "sample",
		ChangedSlots: []string{"memory.dat", "SARC0000"},
	}}
	status := manager.currentUploadStatus()
	data, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		ModuleID     string   `json:"moduleId"`
		ChangedSlots []string `json:"changedSlots"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ModuleID != "sample" || len(decoded.ChangedSlots) != 2 || decoded.ChangedSlots[0] != "memory.dat" {
		t.Fatalf("status lost slot context: %s", data)
	}
	// A caller must not be able to alter the live task's slot list.
	status.ChangedSlots[0] = "other"
	if got := manager.currentUploadStatus().ChangedSlots[0]; got != "memory.dat" {
		t.Fatalf("status shares live slot storage: %q", got)
	}
}
