package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingWorkspaceReadsOnlyPreparedMetadata(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"schema":1,"id":"local-demo","owner":"alice","workspaceDir":"stale-path","titles":[{"titleId":"DEMO00001"}]}`)
	manifestPath := filepath.Join(workspace, "workspace.json")
	if err := os.WriteFile(manifestPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "imported.zip"), []byte("metadata fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := (&Desktop{}).PS5ExistingRawWorkspace(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "local-demo" || got.Owner != "alice" || got.WorkspaceDir != workspace || got.PackPath != filepath.Join(root, "imported.zip") {
		t.Fatalf("unexpected local metadata: %+v", got)
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil || string(after) != string(data) {
		t.Fatal("reading changed the manifest", err)
	}
}

func TestExistingWorkspaceMissingMetadataDoesNotCreateFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "local-file.asav")
	if err := os.WriteFile(path, []byte("local metadata fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{path, root, filepath.Join(root, "missing")} {
		if _, err := (&Desktop{}).PS5ExistingRawWorkspace(candidate); err == nil {
			t.Fatalf("expected missing workspace error for %s", candidate)
		}
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 || files[0].Name() != "local-file.asav" {
		t.Fatal("read created or imported files", err)
	}
}

func TestExistingWorkspaceRejectsDamagedManifest(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "workspace.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "imported.zip"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Desktop{}).PS5ExistingRawWorkspace(workspace); err == nil {
		t.Fatal("accepted damaged metadata")
	}
}
