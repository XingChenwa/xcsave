package savemeta

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestLoadConsoleUsersAndGTA6Saves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE user_info_tbl(user_id INTEGER,user_name TEXT,login_id TEXT,online_id TEXT)`,
		`INSERT INTO user_info_tbl VALUES
			(1,'Other user','user','online'),
			(2,NULL,'login2','Selected online'),
			(3,'   ',' ','')`,
		`CREATE TABLE dir_entry_info_tbl(id INTEGER,path TEXT,actual_size INTEGER,target_type INTEGER)`,
		`INSERT INTO dir_entry_info_tbl VALUES
			(137,'/user/home/00000002/savedata_prospero/PPSA01547/',4096,3),
			(138,'/user/home/00000001/savedata_prospero/PPSA99999/',4096,3),
			(139,'/user/home/00000002/savedata_prospero/PPSA38500/',8192,3),
			(140,'/user/home/00000004/savedata_prospero/PPSA29660/',1024,3),
			(141,'/user/home/00000002/savedata_prospero/PPSA01547/extra',4096,3),
			(142,'/user/home/00000002/savedata_prospero/PPSA01547/',4096,1)`,
		`CREATE TABLE users_savedata_tbl(user_id INTEGER,title_id TEXT,title_name TEXT)`,
		`INSERT INTO users_savedata_tbl VALUES
			(2,'PPSA01547',char(71,114,97,110,100,32,84,104,101,102,116,32,65,117,116,111,32,86,73)),
			(4,'PPSA29660','GTA VI Unknown')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	manifest, err := Load(path, []string{"PPSA01547", "PPSA38500", "PPSA29660"})
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Saves) != 3 {
		t.Fatalf("saves = %#v", manifest.Saves)
	}
	if len(manifest.OtherSaves) != 1 || manifest.OtherSaves[0].TitleID != "PPSA99999" ||
		manifest.OtherSaves[0].Owner != "00000001" {
		t.Fatalf("other saves = %#v", manifest.OtherSaves)
	}
	if manifest.Saves[0].ID != 137 || manifest.Saves[0].TitleName != "Grand Theft Auto VI" ||
		manifest.Saves[0].Owner != "00000002" || manifest.Saves[0].TitleID != "PPSA01547" {
		t.Fatalf("first save = %#v", manifest.Saves[0])
	}
	if manifest.Saves[2].Owner != "00000004" || manifest.Saves[2].TitleName != "GTA VI Unknown" {
		t.Fatalf("unknown-owner save = %#v", manifest.Saves[2])
	}
	if len(manifest.Users) != 4 {
		t.Fatalf("users = %#v", manifest.Users)
	}
	wantUsers := []User{
		{ID: "00000001", Name: "Other user", SaveCount: 0},
		{ID: "00000002", Name: "Selected online", SaveCount: 2},
		{ID: "00000003", Name: "PS5 用户", SaveCount: 0},
		{ID: "00000004", Name: "00000004", SaveCount: 1},
	}
	for i, want := range wantUsers {
		if manifest.Users[i] != want {
			t.Fatalf("user[%d] = %#v, want %#v", i, manifest.Users[i], want)
		}
	}

	// Raw catalogue: nil/empty title filter returns every valid save.
	all, err := Load(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Saves) != 4 || len(all.OtherSaves) != 0 {
		t.Fatalf("all saves = %#v / other = %#v", all.Saves, all.OtherSaves)
	}
	wantAllCounts := map[string]int{
		"00000001": 1,
		"00000002": 2,
		"00000003": 0,
		"00000004": 1,
	}
	for _, user := range all.Users {
		if wantAllCounts[user.ID] != user.SaveCount {
			t.Fatalf("all users = %#v", all.Users)
		}
	}
}
