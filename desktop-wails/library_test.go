package main

import "testing"

func TestWorkspaceNeverGuessesFirstSave(t *testing.T) {
	t.Setenv("XCSAVE_DATA_DIR", t.TempDir())
	d := NewDesktop()
	root := t.TempDir()
	d.ps5transfer.backupRootOverride = root
	writeTestRawWorkspace(t, root, "existing")
	m := externalModuleManifest{Platforms: []string{"ps5"}, UI: "editor"}
	if ws, err := d.selectExternalWorkspace(m, ""); err != nil || ws.ID != "" {
		t.Fatalf("unrelated save attached %q: %v", ws.ID, err)
	}
	m.WorkspaceMode = "required"
	if _, err := d.selectExternalWorkspace(m, ""); err == nil {
		t.Fatal("missing save accepted")
	}
	m.WorkspaceMode = "none"
	if _, err := d.selectExternalWorkspace(m, "existing"); err == nil {
		t.Fatal("standalone save accepted")
	}
	m.WorkspaceMode = "optional"
	if ws, err := d.selectExternalWorkspace(m, "existing"); err != nil || ws.ID != "existing" {
		t.Fatal(err)
	}
}

func TestLibraryConceptID(t *testing.T) {
	d := new(Desktop)
	rows := d.LibraryTitles([]string{"PPSA01547", "ppsa29660", "PPSA38500", "PPSA00000"})
	if len(rows) != 3 || rows[0].SeriesKey == "" || rows[0].SeriesKey != rows[1].SeriesKey || rows[0].SeriesKey != rows[2].SeriesKey || rows[0].TitleID == rows[1].TitleID || rows[0].Region == rows[1].Region {
		t.Fatal(rows)
	}
	regional := d.SameGameTitles("PPSA38500")
	ids := map[string]bool{}
	for _, row := range regional {
		ids[row.TitleID] = true
	}
	if !ids["PPSA01547"] || !ids["PPSA38500"] || !ids["PPSA29660"] {
		t.Fatal(regional)
	}
}
