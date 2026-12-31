package enginebridge

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func call(t testing.TB, input map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewBufferString(Request(string(raw))))
	decoder.UseNumber()
	var reply map[string]any
	if err = decoder.Decode(&reply); err != nil {
		t.Fatal(err)
	}
	return reply
}
func data(t testing.TB, reply map[string]any) map[string]any {
	t.Helper()
	if reply["ok"] != true {
		t.Fatalf("engine request failed: %v", reply)
	}
	value, ok := reply["data"].(map[string]any)
	if !ok {
		t.Fatalf("missing engine payload: %v", reply)
	}
	return value
}
func openFixture(t testing.TB, id string) (map[string]any, string) {
	t.Helper()
	file, err := filepath.Abs(filepath.Join("..", "testdata", id+"-synthetic-workspace.zip"))
	if err != nil {
		t.Fatal(err)
	}
	opened := data(t, call(t, map[string]any{"op": "open", "moduleId": id, "inputPath": file, "dataDir": t.TempDir()}))
	sessionID := opened["sessionId"].(string)
	t.Cleanup(func() { call(t, map[string]any{"op": "close", "sessionId": sessionID}) })
	return opened, file
}

func TestNativeEngineLifecycleAndOriginalPreservation(t *testing.T) {
	catalog := data(t, call(t, map[string]any{"op": "catalog"}))
	if len(catalog["modules"].([]any)) != 2 {
		t.Fatal("Both compiled engines must be present")
	}
	for _, id := range []string{"gta6-standard-editor", "nioh3-save-editor"} {
		t.Run(id, func(t *testing.T) {
			opened, original := openFixture(t, id)
			before, err := os.ReadFile(original)
			if err != nil {
				t.Fatal(err)
			}
			doc := opened["document"].(map[string]any)
			categories, _ := doc["categories"].([]any)
			if len(categories) < 3 {
				t.Fatalf("Fixture did not produce an editable document: %v", doc)
			}
			t.Logf("schema=%v, categories=%d", doc["schemaVersion"], len(categories))
			sessionID := opened["sessionId"].(string)
			fresh := data(t, call(t, map[string]any{"op": "document", "sessionId": sessionID}))
			if fresh["title"] != doc["title"] {
				t.Fatal("Document identity changed")
			}
			if id == "gta6-standard-editor" {
				category := categories[0].(map[string]any)["id"].(string)
				query := url.Values{"categoryId": {category}, "offset": {"0"}, "limit": {"25"}}
				page := data(t, call(t, map[string]any{"op": "request", "sessionId": sessionID, "method": "GET", "path": "/xcsave/editor/page?" + query.Encode()}))
				if page["categoryId"] != category {
					t.Fatal("Pagination did not preserve its category")
				}
				stale := call(t, map[string]any{"op": "request", "sessionId": sessionID, "method": "POST", "path": "/xcsave/editor/save", "body": map[string]any{"workspaceId": opened["workspaceId"], "revision": "stale-fixture-revision"}})
				if stale["status"] != json.Number("409") {
					t.Fatal("Stale write must be rejected", stale)
				}
			}
			exported := data(t, call(t, map[string]any{"op": "export", "sessionId": sessionID}))
			z, err := zip.OpenReader(exported["path"].(string))
			if err != nil {
				t.Fatal(err)
			}
			if len(z.File) < 3 {
				t.Fatal("Export omitted workspace files")
			}
			z.Close()
			after, err := os.ReadFile(original)
			if err != nil || sha256.Sum256(before) != sha256.Sum256(after) {
				t.Fatal("Engine changed the imported original")
			}
			data(t, call(t, map[string]any{"op": "close", "sessionId": sessionID}))
			closed := call(t, map[string]any{"op": "document", "sessionId": sessionID})
			if closed["status"] != json.Number("410") {
				t.Fatal("Closed session remained accessible")
			}
		})
	}
}

func TestNativeEngineBoundary(t *testing.T) {
	for _, payload := range []string{"not json", `{"op":"catalog","unknown":true}`} {
		var reply response
		if err := json.Unmarshal([]byte(Request(payload)), &reply); err != nil || reply.OK || reply.Status != 400 {
			t.Fatal("Invalid envelope was accepted")
		}
	}
	opened, _ := openFixture(t, "gta6-standard-editor")
	for _, path := range []string{"https://external.invalid/xcsave/editor", "/not-an-editor", "/xcsave/editor/../../other"} {
		reply := call(t, map[string]any{"op": "request", "sessionId": opened["sessionId"], "path": path})
		if reply["ok"] == true {
			t.Fatalf("Unexpected engine route accepted: %s", path)
		}
	}
}

func TestNativeDocumentStoreOpaquePayloadNames(t *testing.T) {
	fixture := filepath.Join("..", "testdata", "gta6-standard-editor-synthetic-workspace.zip")
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	payload := filepath.Join(directory, "data")
	if err = os.WriteFile(payload, raw, 0600); err != nil {
		t.Fatal(err)
	}
	opened := data(t, call(t, map[string]any{"op": "open", "moduleId": "gta6-standard-editor", "inputPath": payload, "dataDir": filepath.Join(directory, "engine")}))
	defer call(t, map[string]any{"op": "close", "sessionId": opened["sessionId"]})
	doc := opened["document"].(map[string]any)
	if len(doc["categories"].([]any)) < 3 {
		t.Fatal("Opaque native document payload failed to open")
	}
}

func TestNativeEditedSaveExportAndReopen(t *testing.T) {
	opened, original := openFixture(t, "nioh3-save-editor")
	before, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	doc := opened["document"].(map[string]any)
	values := doc["values"].(map[string]any)
	goldID := ""
	for _, category := range doc["categories"].([]any) {
		fields, _ := category.(map[string]any)["fields"].([]any)
		for _, raw := range fields {
			field := raw.(map[string]any)
			if field["label"] == "金钱" && field["readOnly"] != true {
				goldID = field["id"].(string)
				break
			}
		}
		if goldID != "" {
			break
		}
	}
	if goldID == "" {
		t.Fatal("Synthetic Nioh fixture did not expose its existing gold field")
	}
	current, err := values[goldID].(json.Number).Int64()
	if err != nil {
		t.Fatal(err)
	}
	wanted := json.Number(fmt.Sprintf("%d", current+1))
	values[goldID] = wanted
	sessionID := opened["sessionId"].(string)
	saved := data(t, call(t, map[string]any{"op": "request", "sessionId": sessionID, "method": "POST", "path": "/xcsave/editor", "body": map[string]any{"workspaceId": opened["workspaceId"], "values": values}}))
	if saved["values"].(map[string]any)[goldID] != wanted {
		t.Fatal("Existing editor did not retain the requested field")
	}
	exported := data(t, call(t, map[string]any{"op": "export", "sessionId": sessionID}))
	data(t, call(t, map[string]any{"op": "close", "sessionId": sessionID}))
	reopened := data(t, call(t, map[string]any{"op": "open", "moduleId": "nioh3-save-editor", "inputPath": exported["path"], "dataDir": t.TempDir()}))
	defer call(t, map[string]any{"op": "close", "sessionId": reopened["sessionId"]})
	reloaded := reopened["document"].(map[string]any)
	found := false
	// Workspace-relative identities can change after reimport, so locate by
	// the same original form label instead of persisting a generated field ID.
	for _, category := range reloaded["categories"].([]any) {
		for _, raw := range category.(map[string]any)["fields"].([]any) {
			field := raw.(map[string]any)
			if field["label"] == "金钱" && reloaded["values"].(map[string]any)[field["id"].(string)] == wanted {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("Saved value did not survive export and reopen")
	}
	after, err := os.ReadFile(original)
	if err != nil || sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("Editing modified its imported original")
	}
}

func TestNativeEngineRejectsUnsafeArchives(t *testing.T) {
	for _, names := range [][]string{{"../outside.txt"}, {"same.txt", "SAME.txt"}, {"/outside.txt"}, {"folder\\outside.txt"}} {
		directory := t.TempDir()
		file := filepath.Join(directory, "unsafe.zip")
		out, err := os.Create(file)
		if err != nil {
			t.Fatal(err)
		}
		archive := zip.NewWriter(out)
		for _, name := range names {
			writer, e := archive.Create(name)
			if e != nil {
				t.Fatal(e)
			}
			writer.Write([]byte("synthetic archive boundary fixture"))
		}
		archive.Close()
		out.Close()
		reply := call(t, map[string]any{"op": "open", "moduleId": "gta6-standard-editor", "inputPath": file, "dataDir": filepath.Join(directory, "private")})
		if reply["ok"] == true {
			t.Fatal("Unsafe archive was opened")
		}
		if _, err := os.Stat(filepath.Join(directory, "outside.txt")); !os.IsNotExist(err) {
			t.Fatal("Archive wrote outside its workspace")
		}
	}
}

func BenchmarkNativeOpenFixture(b *testing.B) {
	for i := 0; i < b.N; i++ {
		opened, _ := openFixture(b, "gta6-standard-editor")
		call(b, map[string]any{"op": "close", "sessionId": opened["sessionId"]})
	}
}
