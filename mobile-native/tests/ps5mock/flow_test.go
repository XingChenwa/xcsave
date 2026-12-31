package ps5mock

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	console "xcsave.fun/mobile-console"
	engine "xcsave.fun/mobile-engine/enginebridge"
)

func call(t testing.TB, q map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err = json.Unmarshal([]byte(engine.Request(string(raw))), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func must(t testing.TB, q map[string]any) map[string]any {
	t.Helper()
	out := call(t, q)
	if out["ok"] != true {
		t.Fatalf("request failed: %v", out)
	}
	v, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("missing object payload: %v", out)
	}
	return v
}
func wait(t testing.TB, state string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		s := must(t, map[string]any{"op": "console.status"})
		if s["state"] == "failed" {
			t.Fatalf("console failed while waiting for %s: %v", state, s)
		}
		if s["state"] == state && (s["busy"] == false || state == "waiting" || state == "waiting_console") {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("console did not reach %s: %v", state, must(t, map[string]any{"op": "console.status"}))
	return nil
}
func setup(t *testing.T) (*Host, *Service, string, string) {
	return setupWithPorts(t, false)
}

func setupWithPorts(t *testing.T, highListeners bool) (*Host, *Service, string, string) {
	t.Helper()
	root := t.TempDir()
	fixturePath, err := filepath.Abs(filepath.Join("..", "..", "engine", "testdata", "gta6-standard-editor-synthetic-workspace.zip"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := LoadFixture(fixturePath, filepath.Join(root, "fixture"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHost(f)
	if err != nil {
		t.Fatal(err)
	}
	if highListeners {
		h.ControlPort = 1004
		h.DataPort = 1005
		h.DiscoveryPort = 1006
	}
	s := NewService(root, h)
	engine.SetSaveService(s)
	configuration := map[string]any{"op": "console.configure", "dataDir": root}
	if highListeners {
		configuration["localControlPort"] = 11004
		configuration["localDataPort"] = 11005
		configuration["localDiscoveryPort"] = 11006
	}
	must(t, configuration)
	if highListeners {
		must(t, map[string]any{"op": "console.network", "interfaceName": "native-loopback-fixture", "localAddresses": []any{map[string]any{"address": "127.0.0.1", "prefixLength": 8}}})
	}
	t.Cleanup(func() { call(t, map[string]any{"op": "console.close"}); engine.SetSaveService(nil) })
	pair := h.Console()
	pair["op"] = "console.pair"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var announcements <-chan Announcement
	if highListeners {
		announcements, err = h.ObserveAnnouncement(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}
	must(t, pair)
	if highListeners {
		observed := <-announcements
		if observed.Err != nil || observed.SourcePort != 11006 || observed.ControlPort != 11004 {
			t.Fatalf("high-port pairing announcement mismatch: %+v", observed)
		}
		h.PeerControlPort = observed.ControlPort
		h.PeerDataPort = observed.ControlPort + 1
	}
	if err = h.Pair(ctx); err != nil {
		t.Fatal(err)
	}
	wait(t, "paired")
	done, err := h.StartDownload(ctx)
	if err != nil {
		t.Fatal(err)
	}
	catalog := h.Console()
	catalog["op"] = "console.catalog"
	must(t, catalog)
	listed := wait(t, "catalog_ready")
	if len(listed["users"].([]any)) != 1 || len(listed["entries"].([]any)) != 1 {
		t.Fatal("real SQLite parser did not produce the synthetic user/entry", listed)
	}
	// The UI intentionally chooses after a pause. A catalog worker must not
	// cancel the session context or send finish merely because listing ended.
	time.Sleep(150 * time.Millisecond)
	lateCancel := must(t, map[string]any{"op": "console.cancel"})
	if lateCancel["state"] != "catalog_ready" || lateCancel["operationId"] != listed["operationId"] {
		t.Fatal("late cancel changed the idle catalogue before the user's download", lateCancel)
	}
	must(t, map[string]any{"op": "console.download", "owner": Owner, "titleId": f.TitleID, "entryIds": []int{EntryID}})
	status := wait(t, "downloaded")
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	id := status["workspaceId"].(string)
	workspace, granted, err := console.ModuleWorkspace(id)
	if err != nil || granted != id {
		t.Fatalf("registered workspace unavailable: %s %v", granted, err)
	}
	return h, s, id, workspace
}

func TestHighListenersAnnounceToSelectedConsoleAndKeepRemotePorts(t *testing.T) {
	h, service, id, _ := setupWithPorts(t, true)
	status := must(t, map[string]any{"op": "console.status"})
	if status["localControlPort"] != float64(11004) || status["localDataPort"] != float64(11005) || status["localDiscoveryPort"] != float64(11006) {
		t.Fatal("configured listener ports were not retained", status)
	}
	backups := status["backups"].([]any)
	if len(backups) != 1 {
		t.Fatal("missing high-port backup")
	}
	remote := backups[0].(map[string]any)["console"].(map[string]any)
	if remote["controlPort"] != float64(1004) || remote["dataPort"] != float64(1005) || remote["discoveryPort"] != float64(1006) {
		t.Fatal("local listener ports replaced persisted PS5 endpoints", remote)
	}
	// Reload the saved record under the current native listener configuration.
	// Its console endpoints remain 1004/1005/1006 during the return below.
	must(t, map[string]any{"op": "console.configure", "dataDir": service.Root, "localControlPort": 11004, "localDataPort": 11005, "localDiscoveryPort": 11006})
	must(t, map[string]any{"op": "console.network", "interfaceName": "native-loopback-fixture", "localAddresses": []any{map[string]any{"address": "127.0.0.1", "prefixLength": 8}}})
	editAndSave(t, id, service.Root)
	preview := must(t, map[string]any{"op": "console.preview", "backupId": id})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	announcements, err := h.ObserveAnnouncement(ctx)
	if err != nil {
		t.Fatal(err)
	}
	must(t, map[string]any{"op": "console.return", "backupId": id, "confirmationToken": preview["confirmationToken"]})
	observed := <-announcements
	if observed.Err != nil || observed.SourcePort != 11006 || observed.ControlPort != 11004 {
		t.Fatalf("high-port return announcement mismatch: %+v", observed)
	}
	h.PeerControlPort = observed.ControlPort
	h.PeerDataPort = observed.ControlPort + 1
	if err = h.ReceiveReturn(ctx); err != nil {
		t.Fatal(err)
	}
	wait(t, "returned")
	reserve, receipt, release, _, early := service.Counts()
	if reserve != 1 || receipt != 1 || release != 0 || early {
		t.Fatalf("high-port transfer ledger mismatch: %d/%d/%d early=%t", reserve, receipt, release, early)
	}
}

func editAndSave(t *testing.T, id, root string) string {
	t.Helper()
	opened := must(t, map[string]any{"op": "open", "moduleId": "gta6-standard-editor", "backupId": id, "dataDir": root})
	session := opened["sessionId"].(string)
	t.Cleanup(func() { call(t, map[string]any{"op": "close", "sessionId": session}) })
	doc := opened["document"].(map[string]any)
	for _, category := range doc["categories"].([]any) {
		categoryID := category.(map[string]any)["id"].(string)
		path := "/xcsave/editor/page?" + url.Values{"categoryId": {categoryID}, "offset": {"0"}, "limit": {"100"}}.Encode()
		reply := call(t, map[string]any{"op": "request", "sessionId": session, "method": "GET", "path": path})
		if reply["ok"] != true {
			continue
		}
		page := reply["data"].(map[string]any)
		for _, rowRaw := range page["rows"].([]any) {
			row := rowRaw.(map[string]any)
			for _, actionRaw := range row["actions"].([]any) {
				action := actionRaw.(map[string]any)
				if action["mutates"] != true || action["disabled"] != nil || action["target"] != nil {
					continue
				}
				fields, _ := action["fields"].([]any)
				if len(fields) != 1 {
					continue
				}
				field := fields[0].(map[string]any)
				if field["type"] != "integer" && field["type"] != "number" {
					continue
				}
				values, _ := action["values"].(map[string]any)
				if values == nil {
					values = map[string]any{}
				}
				name := field["id"].(string)
				value, _ := values[name].(float64)
				value++
				if max, ok := field["max"].(float64); ok && value > max {
					value = max - 1
				}
				if min, ok := field["min"].(float64); ok && value < min {
					value = min
				}
				values[name] = value
				state := page["state"].(map[string]any)
				invoke := map[string]any{"workspaceId": id, "revision": state["revision"], "query": map[string]any{"categoryId": categoryID, "offset": 0, "limit": 100}, "rowId": row["id"], "actionId": action["id"], "values": values}
				changed := call(t, map[string]any{"op": "request", "sessionId": session, "method": "POST", "path": "/xcsave/editor/action", "body": invoke})
				if changed["ok"] != true {
					continue
				}
				result := changed["data"].(map[string]any)
				if result["dirty"] != true {
					continue
				}
				must(t, map[string]any{"op": "request", "sessionId": session, "method": "POST", "path": "/xcsave/editor/save", "body": map[string]any{"workspaceId": id, "revision": result["revision"]}})
				t.Logf("real editor action %v / %v saved on console-managed workspace", row["title"], action["label"])
				return session
			}
		}
	}
	t.Fatal("synthetic fixture did not expose a numeric action that changes its save")
	return ""
}

func TestPairCatalogDelayedDownloadNativeEditorReturnAndReceipt(t *testing.T) {
	h, service, id, workspace := setup(t)
	root := service.Root
	if _, err := os.Stat(filepath.Join(workspace, "image-000", h.Fixture.Leaf, "SARC0000")); err != nil {
		t.Fatal(err)
	}
	session := editAndSave(t, id, root)
	preview := must(t, map[string]any{"op": "console.preview", "backupId": id})
	if len(preview["changedImages"].([]any)) != 1 {
		t.Fatal("saved module changes did not reach the console preview", preview)
	}
	service.FailReceipt = 1
	must(t, map[string]any{"op": "console.return", "backupId": id, "confirmationToken": preview["confirmationToken"]})
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := h.ReceiveReturn(ctx); err != nil {
		t.Fatal(err)
	}
	wait(t, "returned_pending_receipt")
	reserve, receipt, release, _, early := service.Counts()
	if reserve != 1 || receipt != 1 || release != 0 || early {
		t.Fatalf("invalid post-confirmation ledger %d/%d/%d early=%t", reserve, receipt, release, early)
	}
	// Retry persists and settles the already returned lease, without a second
	// upload or a second reservation. Restarting configure exercises disk state.
	must(t, map[string]any{"op": "console.configure", "dataDir": root})
	must(t, map[string]any{"op": "console.retryReceipts"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if must(t, map[string]any{"op": "console.status"})["busy"] == false {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	reserve, receipt, release, _, early = service.Counts()
	if reserve != 1 || receipt != 2 || release != 0 || early {
		t.Fatalf("receipt retry changed upload ledger %d/%d/%d early=%t", reserve, receipt, release, early)
	}
	settled := must(t, map[string]any{"op": "console.status"})
	for attempt := 0; attempt < 3; attempt++ {
		lateCancel := must(t, map[string]any{"op": "console.cancel"})
		if lateCancel["state"] != settled["state"] || lateCancel["operationId"] != settled["operationId"] {
			t.Fatal("repeated cancel overwrote the sealed transfer state", lateCancel)
		}
	}
	reserve, receipt, release, _, early = service.Counts()
	if reserve != 1 || receipt != 2 || release != 0 || early {
		t.Fatal("late cancel changed the already sealed reservation ledger")
	}
	before, err := os.ReadFile(filepath.Join(workspace, "image-000", h.Fixture.Leaf, "SARC0000"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, h.Fixture.Files["SARC0000"]) {
		t.Fatal("editor never changed the synthetic content")
	}
	returned, err := unwrapOpaque(h.Returned[h.Fixture.RemotePath()+h.Fixture.Leaf])
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(returned), int64(len(returned)))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, member := range z.File {
		if strings.HasSuffix(member.Name, "/SARC0000") {
			r, e := member.Open()
			if e != nil {
				t.Fatal(e)
			}
			raw, e := io.ReadAll(r)
			r.Close()
			if e != nil || !bytes.Equal(before, raw) {
				t.Fatal("console did not receive the module's saved bytes")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("returned payload omitted edited content")
	}
	must(t, map[string]any{"op": "close", "sessionId": session})
}

func TestPreviewIsBoundToExactWorkspaceAndSameSlotSFO(t *testing.T) {
	h, service, id, workspace := setup(t)
	editAndSave(t, id, service.Root)
	preview := must(t, map[string]any{"op": "console.preview", "backupId": id})
	file := filepath.Join(workspace, "image-000", h.Fixture.Leaf, "SARC0000")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, append(raw, []byte("synthetic-change-after-preview")...), 0600); err != nil {
		t.Fatal(err)
	}
	must(t, map[string]any{"op": "console.return", "backupId": id, "confirmationToken": preview["confirmationToken"]})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		status := must(t, map[string]any{"op": "console.status"})
		if status["busy"] == false {
			if status["state"] != "failed" {
				t.Fatal("stale preview was not rejected", status)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	reserve, _, _, _, _ := service.Counts()
	if reserve != 0 {
		t.Fatal("stale confirmation reached the service reservation")
	}
	sfo := filepath.Join(workspace, "image-000", h.Fixture.Leaf, "sce_sys", "param.sfo")
	if err = os.WriteFile(sfo, append(h.Fixture.Files["sce_sys/param.sfo"], 0), 0600); err != nil {
		t.Fatal(err)
	}
	if out := call(t, map[string]any{"op": "console.preview", "backupId": id}); out["ok"] == true {
		t.Fatal("changed same-slot SFO accepted", out)
	}
}

func TestCancelInterruptsNativeCallbackAndReleasesUnconfirmedLease(t *testing.T) {
	_, service, id, _ := setup(t)
	editAndSave(t, id, service.Root)
	preview := must(t, map[string]any{"op": "console.preview", "backupId": id})
	service.BlockEncrypt = true
	must(t, map[string]any{"op": "console.return", "backupId": id, "confirmationToken": preview["confirmationToken"]})
	select {
	case <-service.EncryptEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("native file callback did not start")
	}
	must(t, map[string]any{"op": "console.cancel"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, _, release, cancel, _ := service.Counts()
		if release == 1 && cancel > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	reserve, receipt, release, cancel, early := service.Counts()
	if reserve != 1 || receipt != 0 || release != 1 || cancel == 0 || early {
		t.Fatalf("cancel ledger %d/%d/%d cancel=%d early=%t", reserve, receipt, release, cancel, early)
	}
}

func ExampleHost_Console() {
	fmt.Println("TEST ONLY: no real PS5, account or encrypted save is required")
	// Output: TEST ONLY: no real PS5, account or encrypted save is required
}
