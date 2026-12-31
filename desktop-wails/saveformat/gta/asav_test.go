package gta

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

func vectors(t testing.TB) map[string][]byte {
	t.Helper()
	z, err := zip.OpenReader("testdata/golden.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	out := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name], err = io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestPythonGoldenConversion(t *testing.T) {
	v := vectors(t)
	for name, kind := range map[string]string{"auto.asav": "memory.dat", "manual.asav": "SARC0001", "padded.asav": "SARC0001", "source.asav": "SARC0012"} {
		plain, err := Decode(v[name], kind)
		if err != nil {
			t.Fatal(name, err)
		}
		want := "original.jsav"
		if name == "source.asav" {
			want = "shared.jsav"
		}
		if !bytes.Equal(plain, v[want]) {
			t.Fatal("reference payload differs", name)
		}
		unchanged, err := Convert(v[name], v[name], kind, kind)
		if err != nil || !bytes.Equal(unchanged, v[name]) {
			t.Fatal("unchanged conversion lost original bytes", name, err)
		}
	}
	for _, test := range []struct{ template, target, golden string }{{"auto.asav", "memory.dat", "expected-auto.asav"}, {"manual.asav", "SARC0001", "expected-manual.asav"}, {"padded.asav", "SARC0001", ""}} {
		for _, source := range []struct{ file, name string }{{"shared.jsav", "SARC0012"}, {"source.asav", "SARC0012"}} {
			out, err := Convert(v[source.file], v[test.template], source.name, test.target)
			if err != nil {
				t.Fatal(source.file, test.target, err)
			}
			if test.golden != "" && !bytes.Equal(out, v[test.golden]) {
				t.Fatal("Go conversion differs from independent Python reference", test.target)
			}
			plain, err := Decode(out, test.target)
			if err != nil || !bytes.Equal(plain, v["shared.jsav"]) {
				t.Fatal("round trip differs", err)
			}
			if test.template == "padded.asav" && len(out) != 1024 {
				t.Fatal("manual allocation changed")
			}
			if test.target == "memory.dat" && len(out) != autoCapacity {
				t.Fatal("autosave capacity changed")
			}
		}
	}
	out, err := Convert(v["source.asav"], v["original.jsav"], "SARC0012", "memory.dat")
	if err != nil || !bytes.Equal(out, v["shared.jsav"]) {
		t.Fatal("ASAV -> JSAV", err)
	}
	out, err = Convert(v["expected-auto.asav"], v["manual.asav"], "memory.dat", "SARC0001")
	if err != nil || !bytes.Equal(out, v["expected-manual.asav"]) {
		t.Fatal("automatic -> manual", err)
	}
	var meta struct{ Tags map[string]string }
	if err := json.Unmarshal(v["vectors.json"], &meta); err != nil {
		t.Fatal(err)
	}
	for message, want := range meta.Tags {
		data, _ := hex.DecodeString(message)
		if hex.EncodeToString(integrityTag(data)) != want {
			t.Fatal("integrity-tag vector", message)
		}
	}
}

func TestPCV2RoundTrip(t *testing.T) {
	v := vectors(t)
	template := bytes.Clone(v["manual.asav"])
	binary.LittleEndian.PutUint32(template[4:], 2)
	resign(template)
	const name = "SARC0001"
	if _, err := Decode(template, name); err == nil {
		t.Fatal("PC v2 entered console import")
	}
	if _, err := DecodePCV2(v["manual.asav"], name); err == nil {
		t.Fatal("wrong container version")
	}
	plain, err := DecodePCV2(template, name)
	if err != nil || !bytes.Equal(plain, v["original.jsav"]) {
		t.Fatal("invalid PC story", err)
	}
	if restored, err := EncodePCV2(plain, template, name); err != nil || !bytes.Equal(restored, template) {
		t.Fatal("unchanged PC save must remain byte-identical", err)
	}
	edited, err := EncodePCV2(v["shared.jsav"], template, name)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodePCV2(edited, name); err != nil || !bytes.Equal(got, v["shared.jsav"]) {
		t.Fatal("invalid edited PC story", err)
	}
	if _, err := EncodePCV2([]byte("JSAV"), template, name); err == nil {
		t.Fatal("accepted incomplete editor output")
	}
	edited[len(edited)-1] ^= 1
	if _, err := DecodePCV2(edited, name); err == nil {
		t.Fatal("accepted damaged PC save")
	}
}

func TestImportPCV2PreservesStoryAndTargetSlot(t *testing.T) {
	v := vectors(t)
	template := bytes.Clone(v["auto.asav"])
	template = template[:binary.LittleEndian.Uint32(template[0x168:])]
	binary.LittleEndian.PutUint32(template[4:], 2)
	resign(template)
	result, err := ImportPCV2(v["source.asav"], template, "SARC0012", "SARC0015", 2000000000)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Decode(v["source.asav"], "SARC0012")
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodePCV2(result, "SARC0015")
	if err != nil || !bytes.Equal(back, plain) {
		t.Fatal("story changed", err)
	}
	if binary.LittleEndian.Uint64(result[0x20:]) < 2000000000 || !bytes.Equal(result[0x128:0x150], template[0x128:0x150]) ||
		!bytes.Equal(result[0x28:0x128], v["source.asav"][0x28:0x128]) {
		t.Fatal("display metadata or target identity mismatch")
	}
	broken := bytes.Clone(v["source.asav"])
	broken[headerSize+10] ^= 1
	if _, err = ImportPCV2(broken, template, "SARC0012", "SARC0015", 0); err == nil {
		t.Fatal("damaged source accepted")
	}
}

// This optional fixture generation reuses the existing golden codec helper;
// no user data or new cipher parameters are introduced into test data.
func TestPrepareNativeVodkaFixture(t *testing.T) {
	name := os.Getenv("XCSAVE_NATIVE_VODKA_FIXTURE")
	if name == "" {
		t.Skip("explicit fixture destination required")
	}
	v := vectors(t)
	template := bytes.Clone(v["manual.asav"])
	binary.LittleEndian.PutUint32(template[4:], 2)
	resign(template)
	if _, err := DecodePCV2(template, "SARC0001"); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(template); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestConversionRejectsCorruptionAndUnknownSlots(t *testing.T) {
	v := vectors(t)
	for _, offset := range []int{4, 0x10, 0x18, 0x1c, 0x128, 0x160, 0x168, headerSize + 9} {
		template := bytes.Clone(v["auto.asav"])
		template[offset] ^= 1
		if _, err := Convert(v["shared.jsav"], template, "SARC0012", "memory.dat"); err == nil {
			t.Fatal("accepted corrupted template", offset)
		}
	}
	source := bytes.Clone(v["source.asav"])
	source[len(source)-1] ^= 1
	if _, err := Convert(source, v["auto.asav"], "SARC0012", "memory.dat"); err == nil {
		t.Fatal("accepted bad source tag")
	}
	for _, source := range [][]byte{nil, []byte("JSAV"), v["shared.jsav"][:35], append(bytes.Clone(v["shared.jsav"]), byte('x'))} {
		if _, err := Convert(source, v["auto.asav"], "SARC0012", "memory.dat"); err == nil {
			t.Fatal("accepted invalid JSAV")
		}
	}
	for _, names := range [][2]string{{"Player", "memory.dat"}, {"SARC0012", "SettingsProfileSettings"}, {"SARC0012", "SARC0002"}} {
		if _, err := Convert(v["source.asav"], v["manual.asav"], names[0], names[1]); err == nil {
			t.Fatal("accepted invalid role", names)
		}
	}
	wrongAuto := bytes.Clone(v["auto.asav"])
	copy(wrongAuto[0x128:], []byte("SARC0012"))
	resign(wrongAuto)
	if _, err := Convert(v["shared.jsav"], wrongAuto, "SARC0012", "memory.dat"); err == nil {
		t.Fatal("accepted manual slot as autosave template")
	}
	if Supports("OTHER", "memory.dat") || Supports("PPSA01547", "Player") || !Supports("PPSA01547", "saves/SARC0012") || !Supports("PPSA38500", "memory.dat") {
		t.Fatal("title/role scope")
	}
}

func resign(data []byte) {
	binary.LittleEndian.PutUint32(data[0x160:], headerChecksum(data))
	end := int(binary.LittleEndian.Uint32(data[0x168:]))
	copy(data[end-32:end], integrityTag(data[:end-32]))
}

func TestInvalidJSAVIndexAndEnvelope(t *testing.T) {
	v := vectors(t)
	for _, offset := range []int{4, 8, 12, 16, 28, 32, 54} {
		data := bytes.Clone(v["shared.jsav"])
		data[offset] ^= 0x7f
		if ValidateJSAV(data) == nil {
			t.Fatal("accepted bad index/envelope", offset)
		}
	}
}

func TestConversionCapacityAndBoundedCompression(t *testing.T) {
	v := vectors(t)
	rng := rand.New(rand.NewPCG(1, 2))
	noise := make([]byte, 3*1024*1024)
	for i := range noise {
		noise[i] = byte(rng.Uint32())
	}
	block := []byte(fmt.Sprintf(`{"$0x7a47cb05":{"$0x0a11ce01":{"noise":"%s"}}}`, base64.StdEncoding.EncodeToString(noise)))
	prefix := []byte(`{"CodeSaveBlocks":[`)
	suffix := []byte(`],"ScriptSaveBlocks":[]}`)
	data := make([]byte, 36)
	copy(data, "JSAV")
	binary.LittleEndian.PutUint32(data[4:], 3)
	binary.LittleEndian.PutUint32(data[8:], 1)
	binary.LittleEndian.PutUint32(data[16:], 0x0a11ce01)
	binary.LittleEndian.PutUint32(data[28:], uint32(36+len(prefix)))
	binary.LittleEndian.PutUint32(data[32:], uint32(len(block)))
	data = append(data, prefix...)
	data = append(data, block...)
	data = append(data, suffix...)
	if err := ValidateJSAV(data); err != nil {
		t.Fatal(err)
	}
	if _, err := Convert(data, v["auto.asav"], "SARC0012", "memory.dat"); err == nil || !strings.Contains(err.Error(), "2 MiB") {
		t.Fatal("oversized autosave", err)
	}
	for _, input := range [][]byte{v["shared.jsav"], bytes.Repeat([]byte("abc"), 1024), noise[:1024]} {
		out, err := decompress(compress(input), len(input))
		if err != nil || !bytes.Equal(out, input) {
			t.Fatal("LZ4 round trip", err)
		}
	}
}

func TestLocalFeedbackConversionReadOnly(t *testing.T) {
	sourceName, templateName := os.Getenv("XCSAVE_CONVERSION_TEST_SOURCE"), os.Getenv("XCSAVE_CONVERSION_TEST_TEMPLATE")
	if sourceName == "" || templateName == "" {
		t.Skip("optional local feedback inputs")
	}
	source, err := os.ReadFile(sourceName)
	if err != nil {
		t.Fatal(err)
	}
	template, err := os.ReadFile(templateName)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Convert(source, template, "SARC0012", "memory.dat")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Decode(out, "memory.dat")
	if err != nil || !bytes.Equal(plain, source) || len(out) != autoCapacity {
		t.Fatal("feedback conversion", err)
	}
	t.Logf("read-only feedback conversion verified: source %d bytes, result %d bytes", len(source), len(out))
}

func FuzzDecode(f *testing.F) {
	v := vectors(f)
	f.Add(v["shared.jsav"])
	f.Add(v["manual.asav"])
	f.Add([]byte("ASAV"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 2*1024*1024 {
			return
		}
		_, _ = Decode(data, "SARC0001")
	})
}
