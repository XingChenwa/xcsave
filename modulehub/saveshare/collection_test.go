package saveshare

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCollection(t *testing.T) {
	a := Slot{Title: "Game", TitleID: "PPSA99999"}
	f := fstest.MapFS{}
	for _, k := range []string{"one", "two"} {
		f["private-user/"+k+"/sce_sys/param.sfo"] = &fstest.MapFile{Data: a.publicSFO()}
		f["private-user/"+k+"/save.dat"] = &fstest.MapFile{Data: []byte(k)}
		f["private-user/"+k+"/chives.dat"] = &fstest.MapFile{Data: []byte("private")}
	}
	got, e := ReadDir(f)
	if e != nil || got.Count() != 2 || string(got.Files["one/save.dat"]) != "one" || len(got.Files) != 2 {
		t.Fatal(e, got.Names())
	}
	a.Progress = "再会赫德"
	f["private-user/one/sce_sys/param.sfo"] = &fstest.MapFile{Data: a.publicSFO()}
	a.Progress = "路的尽头"
	f["private-user/two/sce_sys/param.sfo"] = &fstest.MapFile{Data: a.publicSFO()}
	progress, e := ReadDir(f)
	if e != nil || progress.Progress != "再会赫德、路的尽头" || len(progress.Progresses) != 2 {
		t.Fatal(progress.Progress, progress.Progresses, e)
	}
	packed, e := progress.Pack()
	if e != nil {
		t.Fatal(e)
	}
	round, e := ReadZip(packed)
	if e != nil || round.Progress != progress.Progress {
		t.Fatal(round.Progress, e)
	}
	a.Progress = ""
	f["private-user/one/sce_sys/param.sfo"] = &fstest.MapFile{Data: a.publicSFO()}
	f["private-user/two/sce_sys/param.sfo"] = &fstest.MapFile{Data: a.publicSFO()}
	checkCollection(t, got)
	a.TitleID = "PPSA00001"
	f["private-user/two/sce_sys/param.sfo"] = &fstest.MapFile{Data: a.publicSFO()}
	if _, e := ReadDir(f); e == nil {
		t.Fatal("mixed IDs")
	}
	delete(f, "private-user/two/sce_sys/param.sfo")
	if _, e := ReadDir(f); e == nil {
		t.Fatal("orphan files")
	}
}
func checkCollection(t *testing.T, s Slot) {
	b, e := s.Pack()
	if e != nil {
		t.Fatal(e)
	}
	out, e := ReadZip(b)
	if e != nil || out.Count() != s.Count() || out.TitleID != s.TitleID || len(out.Files) != len(s.Files) {
		t.Fatal(e, out.Count())
	}
	for k, v := range s.Files {
		if strings.Contains(k, "private") || Private(k) || Digest(v) != Digest(out.Files[k]) {
			t.Fatal("round trip mismatch", k)
		}
	}
	repacked, e := out.Pack()
	if e != nil || Digest(repacked) != Digest(b) {
		t.Fatal("unstable archive")
	}
}
func TestLocalSaveCollection(t *testing.T) {
	file := os.Getenv("XCSAVE_TEST_COLLECTION")
	if file == "" {
		t.Skip("optional local fixture")
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	s, e := ReadZip(data)
	if e != nil {
		t.Fatal(e)
	}
	t.Log(s.TitleID, s.Count(), len(s.Files))
	checkCollection(t, s)
}
