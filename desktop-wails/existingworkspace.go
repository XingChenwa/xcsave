package main

// PS5ExistingRawWorkspace reads an already prepared local workspace. Missing
// files are errors: this entry point never imports or prepares a new copy.
func (d *Desktop) PS5ExistingRawWorkspace(path string) (RawWorkspaceManifest, error) {
	workspaceDir, packPath, err := resolveRawWorkspacePaths(path)
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	manifest, err := readRawWorkspaceManifest(workspaceDir)
	if err != nil {
		return RawWorkspaceManifest{}, err
	}
	manifest.WorkspaceDir = workspaceDir
	manifest.PackPath = packPath
	return manifest, nil
}
