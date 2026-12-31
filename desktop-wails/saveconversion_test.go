package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xcsave/modulehub/saveshare"
	"xcsavebeta/saveformat/gta"
)

func conversionFixture(t *testing.T) (rawUploadFixture, RawWorkspaceManifest, map[string][]byte, []SaveTarget) {
	t.Helper()
	f := newRawUploadFixture(t)
	m, err := readRawWorkspaceManifest(f.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	v := rawUploadReadZip(t, filepath.Join("saveformat", "gta", "testdata", "golden.zip"))
	original := rawUploadReadZip(t, f.PackPath)
	for name, fixture := range map[string]string{"memory.dat": "auto.asav", "saves/SARC0001": "manual.asav"} {
		member := "image-000/" + f.Leaf + "/" + name
		original[member] = v[fixture]
		p := filepath.Join(m.WorkspaceDir, filepath.FromSlash(member))
		if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(p, v[fixture], 0600); err != nil {
			t.Fatal(err)
		}
	}
	rawUploadWriteZip(t, f.PackPath, original)
	root, err := os.OpenRoot(m.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	list, err := saveTargets(m, root)
	root.Close()
	if err != nil {
		t.Fatal(err)
	}
	var targets []SaveTarget
	for _, item := range list {
		if item.File == "memory.dat" || item.File == "saves/SARC0001" {
			targets = append(targets, item)
		}
	}
	if len(targets) != 2 {
		t.Fatal(targets)
	}
	return f, m, v, targets
}

func TestSingleConversionIsExplicitAndUsesOriginalTarget(t *testing.T) {
	for _, oldBug := range []bool{false, true} {
		t.Run(map[bool]string{false: "normal", true: "repair-old-jsav-copy"}[oldBug], func(t *testing.T) {
			f, m, v, targets := conversionFixture(t)
			var target SaveTarget
			for _, item := range targets {
				if item.File == "memory.dat" {
					target = item
				}
			}
			original := v["auto.asav"]
			if oldBug {
				original = v["shared.jsav"]
				if err := os.WriteFile(filepath.Join(m.WorkspaceDir, filepath.FromSlash(target.Path)), original, 0600); err != nil {
					t.Fatal(err)
				}
				target.Digest = saveshare.Digest(original)
				target.Encoding = "JSAV"
			}
			if target.ConversionFormat != "ASAV" {
				t.Fatal("original format not offered", target)
			}
			source := saveshare.Slot{TitleID: f.TitleID, Files: map[string][]byte{"SARC0012": v["shared.jsav"]}}
			if _, err := replaceSaveFileOptions(m, target.Path, target.Digest, source, "SARC0012", false); err == nil {
				t.Fatal("converted without consent")
			}
			backup, err := replaceSaveFileOptions(m, target.Path, target.Digest, source, "SARC0012", true)
			if err != nil {
				t.Fatal(err)
			}
			old, err := os.ReadFile(backup)
			if err != nil || !bytes.Equal(old, original) {
				t.Fatal("lost recovery file", err)
			}
			out, err := os.ReadFile(filepath.Join(m.WorkspaceDir, filepath.FromSlash(target.Path)))
			if err != nil {
				t.Fatal(err)
			}
			plain, err := gta.Decode(out, "memory.dat")
			if err != nil || !bytes.Equal(plain, v["shared.jsav"]) || len(out) != 2*1024*1024 {
				t.Fatal("wrong automatic result", err)
			}
			if !bytes.Equal(rawUploadReadZip(t, f.PackPath)[target.Path], v["auto.asav"]) {
				t.Fatal("original template changed")
			}
		})
	}
}

func TestBatchConversionChecksAllBeforeWriting(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(map[bool]string{false: "both-converted", true: "bad-second-source"}[invalid], func(t *testing.T) {
			f, m, v, targets := conversionFixture(t)
			source := saveshare.Slot{TitleID: f.TitleID, Files: map[string][]byte{"memory.dat": v["shared.jsav"], "saves/SARC0001": v["shared.jsav"]}}
			if invalid {
				source.Files["saves/SARC0001"] = []byte("JSAV invalid indexed payload")
			}
			_, err := applySaveBatchOptions(m, source, targets, true)
			if invalid {
				if err == nil {
					t.Fatal("accepted invalid second file")
				}
				for _, target := range targets {
					out, e := os.ReadFile(filepath.Join(m.WorkspaceDir, filepath.FromSlash(target.Path)))
					if e != nil || saveshare.Digest(out) != target.Digest {
						t.Fatal("partially replaced batch", e)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range targets {
				out, e := os.ReadFile(filepath.Join(m.WorkspaceDir, filepath.FromSlash(target.Path)))
				if e != nil {
					t.Fatal(e)
				}
				plain, e := gta.Decode(out, filepath.Base(target.File))
				if e != nil || !bytes.Equal(plain, v["shared.jsav"]) {
					t.Fatal("incorrect batch role", target.File, e)
				}
			}
		})
	}
}

func TestConversionDoesNotGuessMissingOrBrokenTemplate(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "invalid-template", true: "missing-template"}[missing], func(t *testing.T) {
			f, m, v, targets := conversionFixture(t)
			target := targets[0]
			if missing {
				if err := os.Remove(f.PackPath); err != nil {
					t.Fatal(err)
				}
			} else {
				original := rawUploadReadZip(t, f.PackPath)
				original[target.Path] = []byte("ASAV damaged template")
				rawUploadWriteZip(t, f.PackPath, original)
			}
			source := saveshare.Slot{TitleID: f.TitleID, Files: map[string][]byte{"SARC0012": v["shared.jsav"]}}
			_, err := replaceSaveFileOptions(m, target.Path, target.Digest, source, "SARC0012", true)
			if err == nil {
				t.Fatal("guessed a template")
			}
			got, e := os.ReadFile(filepath.Join(m.WorkspaceDir, filepath.FromSlash(target.Path)))
			if e != nil || saveshare.Digest(got) != target.Digest {
				t.Fatal("failed conversion changed file", e)
			}
		})
	}
}

func TestConversionCannotBypassTitleMismatch(t *testing.T) {
	_, m, v, targets := conversionFixture(t)
	target := targets[0]
	source := saveshare.Slot{TitleID: "PPSA99999", Files: map[string][]byte{"SARC0012": v["shared.jsav"]}}
	if _, err := replaceSaveFileOptions(m, target.Path, target.Digest, source, "SARC0012", true); err == nil || !strings.Contains(err.Error(), "游戏 ID") {
		t.Fatal(err)
	}
}
