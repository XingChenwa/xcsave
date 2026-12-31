package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"xcsavebeta/saveformat/gta"
)

// Optional interoperability check of the existing codec. It never edits the
// supplied archives, changes authentication checks, or prints decoded data.
func TestVodkaExistingCodecUserArchives(t *testing.T) {
	sourcePath := os.Getenv("XCSAVE_CODEC_PS5_ZIP")
	targetPath := os.Getenv("XCSAVE_CODEC_XBOX_ZIP")
	if sourcePath == "" || targetPath == "" {
		t.Skip("explicit local source and target required")
	}
	read := func(name, member string) []byte {
		t.Helper()
		z, err := zip.OpenReader(name)
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		for _, f := range z.File {
			if f.Name != member {
				continue
			}
			if !f.Mode().IsRegular() || f.UncompressedSize64 > 64<<20 {
				t.Fatal("invalid save entry")
			}
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			data, err := io.ReadAll(io.LimitReader(r, 64<<20+1))
			if err != nil || uint64(len(data)) != f.UncompressedSize64 {
				t.Fatal("save entry validation failed", err)
			}
			return data
		}
		t.Fatal("required save member absent")
		return nil
	}
	source := read(sourcePath, "sdimg_SAVEDATASARC0001/SARC0001")
	target := read(targetPath, "0")
	plain, err := gta.Decode(source, "SARC0001")
	if err != nil {
		t.Fatalf("existing PS5 codec did not validate the supplied save: %v", err)
	}
	t.Log("Existing PS5 codec validation passed")
	if _, err = gta.DecodePCV2(target, "SARC0015"); err != nil {
		t.Fatalf("existing Xbox codec did not validate the supplied template: %v", err)
	}
	t.Log("Existing Xbox codec validation passed")
	converted, err := gta.ImportPCV2(source, target, "SARC0001", "SARC0015", time.Now().Unix())
	if err != nil {
		t.Fatalf("existing template conversion failed: %v", err)
	}
	back, err := gta.DecodePCV2(converted, "SARC0015")
	if err != nil || !bytes.Equal(back, plain) {
		t.Fatal("existing codec interoperability check failed", err)
	}
	t.Log("Existing codec round-trip content matched")
	files, err := vodkaVersionFiles(mustReadProbeFile(t, targetPath))
	if err != nil {
		t.Fatal(err)
	}
	if _, slot, _, err := vodkaVersionParts(files); err != nil || slot != "SARC0015" {
		t.Fatal("template companion validation failed", err)
	}
	parts, err := vodkaReplaceVersion(files, converted)
	if err != nil {
		t.Fatal("native version layout validation failed", err)
	}
	end := int(binary.LittleEndian.Uint32(source[0x168:]))
	if !bytes.Equal(source[0x170:end-32], converted[0x170:len(converted)-32]) {
		t.Fatal("source's compressed story representation changed")
	}
	if outDir := os.Getenv("XCSAVE_CODEC_OUTPUT_DIR"); outDir != "" {
		if err = os.MkdirAll(outDir, 0700); err != nil {
			t.Fatal(err)
		}
		match := vodkaVersionName.FindStringSubmatch(filepath.Base(targetPath))
		if match == nil {
			t.Fatal("template filename missing version")
		}
		version, _ := strconv.Atoi(match[1])
		var output bytes.Buffer
		if err = writeVodkaVersionZIP(&output, parts); err != nil {
			t.Fatal(err)
		}
		if err = writeExclusive(filepath.Join(outDir, fmt.Sprintf("v%d.zip", version+1)), output.Bytes()); err != nil {
			t.Fatal(err)
		}
		t.Logf("Verified conversion copy written as v%d.zip; active game directory unchanged", version+1)
	}
}

func mustReadProbeFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestVodkaNativeVersionReferenceReader(t *testing.T) {
	name := os.Getenv("XCSAVE_NATIVE_VODKA_OUTPUT")
	if name == "" {
		t.Skip("explicit generated version ZIP required")
	}
	files, err := vodkaVersionFiles(mustReadProbeFile(t, name))
	if err != nil {
		t.Fatal(err)
	}
	data, slot, _, err := vodkaVersionParts(files)
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Data []byte `json:"data"`
		Slot string `json:"slot"`
	}
	if err = vodkaCall("", "", map[string]any{"action": "version_read", "files": files}, &reference); err != nil {
		t.Fatal(err)
	}
	if reference.Slot != slot || !bytes.Equal(reference.Data, data) {
		t.Fatal("independent version reader disagreed")
	}
	t.Log("Existing reference reader accepted the independently generated version files")
}
