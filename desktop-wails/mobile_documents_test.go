package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMobileDocumentsCopyExportAndDelete(t *testing.T) {
	root := filepath.Join(t.TempDir(), "documents")
	source := filepath.Join(t.TempDir(), "存档.sav")
	contents := []byte("user-provided-save-copy")
	if err := os.WriteFile(source, contents, 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := importMobileDocument(root, source)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Name != "存档.sav" || doc.Size != int64(len(contents)) {
		t.Fatal("metadata does not describe original file")
	}
	// Changing the original must not mutate the imported copy.
	if err := os.WriteFile(source, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := listMobileDocuments(root)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	_, stored, err := readMobileDocument(root, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "export.sav")
	if err := copyMobileDocument(stored, target); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(target)
	if string(raw) != string(contents) {
		t.Fatal("export changed user bytes")
	}
	if err := copyMobileDocument(stored, target); err == nil {
		t.Fatal("export overwrote existing file")
	}
	for _, id := range []string{"../outside", doc.ID + "/..", "", "C:\\outside"} {
		if err := removeMobileDocument(root, id); err == nil {
			t.Fatal("unsafe document id accepted")
		}
	}
	if err := removeMobileDocument(root, doc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("deleting copy removed original")
	}
	rows, err = listMobileDocuments(root)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestMobileDocumentsRejectOversizeAndCorruption(t *testing.T) {
	root := filepath.Join(t.TempDir(), "documents")
	source := filepath.Join(t.TempDir(), "large.sav")
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(mobileDocumentLimit + 1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := importMobileDocument(root, source); err == nil {
		t.Fatal("oversize file imported")
	}
	if err := os.WriteFile(source, []byte("save"), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := importMobileDocument(root, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, doc.ID, "metadata.json"), []byte(`{"id":"different","name":"../outside"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readMobileDocument(root, doc.ID); err == nil {
		t.Fatal("corrupt metadata accepted")
	}
}
