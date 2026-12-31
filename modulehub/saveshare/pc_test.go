package saveshare

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

func TestPCShareRoundTripAllSlotsWithoutConsoleMetadata(t *testing.T) {
	story := append([]byte("JSAV"), bytes.Repeat([]byte{1}, 64)...)
	source := Slot{Platform: "pc", Title: "Grand Theft Auto VI", TitleID: "GTA6", Files: map[string][]byte{"SARC0001": story, "SARC0015": story}}
	packed, err := source.Pack()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := ReadZip(packed)
	if err != nil || decoded.Platform != "pc" || decoded.TitleID != "GTA6" || decoded.Count() != 2 {
		t.Fatal(decoded, err)
	}
	for name, data := range decoded.Files {
		if !bytes.Equal(data, source.Files[name]) {
			t.Fatal("payload changed")
		}
	}
	z, _ := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if len(z.File) != 3 {
		t.Fatal("extra metadata packed")
	}
	for _, entry := range z.File {
		if Private(entry.Name) || entry.Name == "sce_sys/param.sfo" {
			t.Fatal("console metadata packed")
		}
	}
	packed2, err := decoded.Pack()
	if err != nil || !bytes.Equal(packed, packed2) {
		t.Fatal("exchange digest is not stable", err)
	}
}

func TestPCShareRejectsMixedPrivateAndUnknownFiles(t *testing.T) {
	story := append([]byte("JSAV"), bytes.Repeat([]byte{1}, 64)...)
	for _, extra := range []string{"sce_sys/param.sfo", "cookies.sqlite", "launcher-config.json", "SARC0001/other", "../SARC0002", "SARC0002.asav"} {
		t.Run(extra, func(t *testing.T) {
			var b bytes.Buffer
			w := zip.NewWriter(&b)
			for name, data := range map[string][]byte{PCManifest: []byte(`{"schemaVersion":1,"platform":"pc","titleId":"GTA6"}`), "SARC0001": story, extra: story} {
				f, _ := w.Create(name)
				f.Write(data)
			}
			w.Close()
			if _, err := ReadZip(b.Bytes()); err == nil {
				t.Fatal("mixed PC archive accepted")
			}
		})
	}
	for _, data := range [][]byte{[]byte("ASAVwrapped"), []byte("JSAVshort")} {
		if _, err := (Slot{Platform: "pc", TitleID: "GTA6", Files: map[string][]byte{"SARC0001": data}}).Pack(); err == nil {
			t.Fatal("unvalidated PC payload accepted")
		}
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range []string{PCManifest, "SARC0001", "SARC0001"} {
		f, _ := w.Create(name)
		if name == PCManifest {
			io.WriteString(f, `{"schemaVersion":1,"platform":"pc","titleId":"GTA6"}`)
		} else {
			f.Write(story)
		}
	}
	w.Close()
	if _, err := ReadZip(b.Bytes()); err == nil {
		t.Fatal("duplicate PC slot accepted")
	}
}
