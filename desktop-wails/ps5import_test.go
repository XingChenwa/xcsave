package main

import (
	"path/filepath"
	"testing"
)

func TestBuildDecryptImageUploadNames(t *testing.T) {
	dir := t.TempDir()
	files := []ps5DownloadFileRecord{
		{EntryID: 1, RemotePath: "/user/home/1/save/sdimg_save", Local: "files/a", Image: true},
		{EntryID: 2, RemotePath: "/user/home/1/save/sdimg_save", Local: "files/b", Image: true},
		{EntryID: 3, RemotePath: "/user/home/1/save/sce_sys/param.sfo", Local: "files/c", Image: false},
	}
	uploads, sourceNames, originalNames, err := buildDecryptImageUploads(dir, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(uploads) != 2 ||
		sourceNames[0] != "sdimg_batch000_save" || sourceNames[1] != "sdimg_batch001_save" ||
		originalNames[0] != "sdimg_save" || originalNames[1] != "sdimg_save" ||
		uploads[0].Path != filepath.Join(dir, "files", "a") ||
		uploads[1].Path != filepath.Join(dir, "files", "b") {
		t.Fatalf("uploads = %#v; sources=%#v; originals=%#v", uploads, sourceNames, originalNames)
	}
}
