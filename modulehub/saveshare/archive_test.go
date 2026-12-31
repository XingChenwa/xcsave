package saveshare

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
	"testing/fstest"
)

func TestPrivateMetadataAndEncryptedPair(t *testing.T) {
	s := Slot{Title: "PS5 示例", TitleID: "PPSA12345"}
	raw := s.publicSFO()
	files := fstest.MapFS{"sce_sys/param.sfo": {Data: raw}, "SAVE": {Data: []byte("data")}, "SAVE.bin": {Data: []byte("key")}}
	if _, e := ReadDir(files); e == nil {
		t.Fatal("accepted encrypted pair")
	}
	delete(files, "SAVE.bin")
	files["sce_sys/param.sfo"] = &fstest.MapFile{Data: append(raw, []byte("private-account")...)}
	out, e := ReadDir(files)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(out.publicSFO(), []byte("private-account")) {
		t.Fatal("private original SFO retained")
	}
}
func TestProgressSurvivesSanitize(t *testing.T) {
	src := Slot{Title: "GTA VI", TitleID: "PPSA01547", Progress: "(自动保存) 路的尽头", Files: map[string][]byte{"memory.dat": []byte("JSAVdata")}}
	dir := fstest.MapFS{"sce_sys/param.sfo": {Data: append(src.publicSFO(), []byte("private-account")...)}, "memory.dat": {Data: []byte("JSAVdata")}}
	got, e := ReadDir(dir)
	if e != nil || got.Progress != src.Progress {
		t.Fatal(got.Progress, e)
	}
	packed, e := got.Pack()
	if e != nil {
		t.Fatal(e)
	}
	out, e := ReadZip(packed)
	if e != nil || out.Progress != src.Progress || out.TitleID != src.TitleID {
		t.Fatal(out.Progress, e)
	}
	zr, e := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if e != nil {
		t.Fatal(e)
	}
	for _, file := range zr.File {
		if file.Name != "sce_sys/param.sfo" {
			continue
		}
		r, e := file.Open()
		if e != nil {
			t.Fatal(e)
		}
		raw, e := io.ReadAll(r)
		r.Close()
		if e != nil || bytes.Contains(raw, []byte("private-account")) || ProgressOf(raw) != src.Progress {
			t.Fatal(ProgressOf(raw), e)
		}
	}
}

func TestLocalReadAcceptsWrappedStorySave(t *testing.T) {
	src := Slot{Title: "GTA VI", TitleID: "PPSA01547"}
	dir := fstest.MapFS{"sce_sys/param.sfo": {Data: src.publicSFO()}, "memory.dat": {Data: []byte("ASAVwrapped")}}
	if _, e := ReadDir(dir); e == nil {
		t.Fatal("public read accepted ASAV")
	}
	got, e := ReadLocalDir(dir)
	if e != nil || string(got.Files["memory.dat"]) != "ASAVwrapped" {
		t.Fatal(got.Files, e)
	}
}

func TestLocalCollectionAcceptsWrappedStorySave(t *testing.T) {
	src := Slot{Title: "GTA VI", TitleID: "PPSA01547"}
	dir := fstest.MapFS{
		"auto/sce_sys/param.sfo":   {Data: src.publicSFO()},
		"auto/memory.dat":          {Data: []byte("ASAVwrapped")},
		"manual/sce_sys/param.sfo": {Data: src.publicSFO()},
		"manual/SARC0001":          {Data: []byte("JSAVdata")},
	}
	if _, e := ReadDir(dir); e == nil {
		t.Fatal("public collection accepted ASAV")
	}
	got, e := ReadLocalDir(dir)
	if e != nil || got.Count() != 2 || string(got.Files["auto/memory.dat"]) != "ASAVwrapped" {
		t.Fatal(got.Files, e)
	}
}

func TestSanitize(t *testing.T) {
	src := Slot{Title: "存档测试", TitleID: "PPSA01547", Files: map[string][]byte{"slot1": []byte("data")}}
	dir := fstest.MapFS{"slot/sce_sys/param.sfo": {Data: append(src.publicSFO(), []byte("secret")...)}, "slot/sce_sys/keystone": {Data: []byte("secret")}, "slot/chives.json": {Data: []byte("secret")}, "slot/slot1": {Data: []byte("data")}}
	got, e := ReadDir(dir)
	if e != nil || len(got.Files) != 1 {
		t.Fatal(e)
	}
	z, e := got.Pack()
	if e != nil || bytes.Contains(z, []byte("secret")) {
		t.Fatal(e)
	}
	out, e := ReadZip(z)
	if e != nil || out.TitleID != src.TitleID || out.Title != src.Title || string(out.Files["slot1"]) != "data" {
		t.Fatal(out, e)
	}
	delete(dir, "slot/sce_sys/param.sfo")
	if _, e = ReadDir(dir); e == nil {
		t.Fatal("missing SFO")
	}
	for _, n := range []string{"../file", "game.exe", "sdimg_SAVEDATA", "a.zip", "sce_sys/key", "nested/param.sfo", "a\\file"} {
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		f, _ := w.Create("sce_sys/param.sfo")
		f.Write(src.publicSFO())
		f, _ = w.Create(n)
		f.Write([]byte("data"))
		w.Close()
		if _, e = ReadZip(buf.Bytes()); e == nil {
			t.Fatalf("accepted %s", n)
		}
	}
}
