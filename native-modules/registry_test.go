package nativemodules

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompiledNativeRegistryAndSessionIsolation(t *testing.T) {
	manifests := Manifests()
	if len(manifests) != 2 {
		t.Fatalf("compiled registry count=%d", len(manifests))
	}
	for _, raw := range manifests {
		var m struct {
			ID, Version string
			Entry       struct{ Type string }
		}
		if err := json.Unmarshal(raw, &m); err != nil || m.Entry.Type != "native" {
			t.Fatal(string(raw), err)
		}
		t.Run(m.ID, func(t *testing.T) {
			directory, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			assets, err := PrepareAssets(m.ID, directory)
			if err != nil {
				t.Fatal(err)
			}
			first, err := NewHandler(m.ID, Config{Token: "first-session", AssetsDir: assets})
			if err != nil {
				t.Fatal(err)
			}
			second, err := NewHandler(m.ID, Config{Token: "second-session", AssetsDir: assets})
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				handler http.Handler
				token   string
				status  int
			}{
				{first, "first-session", 200}, {second, "first-session", 401},
				{first, "second-session", 401}, {second, "second-session", 200}, {first, "", 401},
			} {
				request := httptest.NewRequest("GET", "/xcsave/editor", nil)
				request.Header.Set("Authorization", "Bearer "+tc.token)
				request.Header.Set("X-XCSAVE-Editor-Protocol", "2")
				response := httptest.NewRecorder()
				tc.handler.ServeHTTP(response, request)
				if response.Code != tc.status {
					t.Fatalf("status %d: %s", response.Code, response.Body.String())
				}
				if tc.status == 200 && !strings.Contains(response.Body.String(), "schemaVersion") {
					t.Fatal("missing editor document")
				}
			}
		})
	}
	if _, err := NewHandler("gta6-story-editor", Config{Token: "test"}); err == nil {
		t.Fatal("unimplemented story editor aliased to standard")
	}
	if _, err := NewHandler("nioh3-save-editor", Config{}); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestCompiledNativeResourcesRejectChangesAndExtraFiles(t *testing.T) {
	for _, mutation := range []string{"changed", "extra"} {
		t.Run(mutation, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			directory, err := PrepareAssets("nioh3-save-editor", base)
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(directory, "icon.png")
			if mutation == "extra" {
				name = filepath.Join(directory, "unexpected.txt")
			}
			if err = os.WriteFile(name, []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = PrepareAssets("nioh3-save-editor", base); err == nil {
				t.Fatal("modified application data accepted")
			}
		})
	}
}
