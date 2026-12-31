package main

import (
	"context"
	"testing"
)

func TestLibraryProgressUsesActualPhasesAndPreservesActiveTask(t *testing.T) {
	m := &ps5TransferManager{}
	if err := m.beginLibrary("decrypt"); err != nil {
		t.Fatal(err)
	}
	d := &Desktop{ps5transfer: m}
	first := d.LibraryProgress()
	if !first.Active || first.Kind != "decrypt" || first.StartedAt == 0 {
		t.Fatal(first)
	}
	if err := m.beginLibrary("import"); err == nil {
		t.Fatal("overlapping library operation accepted")
	}
	if d.LibraryProgress().Kind != "decrypt" {
		t.Fatal("overwrote active task")
	}
	m.libraryDecryptProgress(garlicFileJobProgress{Phase: "uploading", FilesTotal: 3, FilesDone: 1, UploadedBytes: 200, UploadTotalBytes: 1000})
	next := d.LibraryProgress()
	if next.Phase != "uploading" || next.UploadedBytes != 200 || next.UploadTotalBytes != 1000 || next.PhaseStartedAt == 0 {
		t.Fatal(next)
	}
	m.libraryPhase("importing")
	m.finishLibrary(context.Canceled)
	if d.LibraryProgress().Active || d.LibraryProgress().Phase != "failed" {
		t.Fatal("task not finished")
	}
	m.libraryPhase("processing")
	if d.LibraryProgress().Phase != "failed" {
		t.Fatal("late progress revived old task")
	}
}
