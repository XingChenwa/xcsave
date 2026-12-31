package consolecore

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xcsavebeta/ps5"
)

func testCoordinator(t *testing.T) *coordinator {
	t.Helper()
	c := &coordinator{status: emptyStatus(), previews: map[string]preparedPreview{}}
	if _, err := c.configure(filepath.Join(t.TempDir(), "NativeConsole")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.stop(true) })
	return c
}

func testRecord(t *testing.T, c *coordinator) record {
	t.Helper()
	id := strings.Repeat("b", 32)
	dir, _ := c.backupDir(id)
	workspace := filepath.Join(dir, "workspace")
	image := filepath.Join(workspace, "image-000", "sdimg_TEST")
	if err := os.MkdirAll(image, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "workspace.json"), []byte(`{"id":"`+id+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	entry := Entry{ID: 7, Owner: "126a48d9", TitleID: "PPSA01547", Path: "/user/home/126a48d9/savedata_prospero/PPSA01547/"}
	hash := hashBytes([]byte("test"))
	r := record{Backup: Backup{ID: id, WorkspaceID: id, WorkspacePath: workspace, PackPath: filepath.Join(dir, "imported.zip"), Owner: entry.Owner, TitleID: entry.TitleID, Console: Console{Host: "127.0.0.1", HostID: "aabbccddeeff", Firmware: "14220000"}}, Entries: []Entry{entry}, Files: []fileRecord{{EntryID: 7, RemotePath: entry.Path + "sdimg_TEST", Local: "files/test-image", Size: 4, SHA256: hash, Header: make([]byte, 1304), Image: true}}, Images: []imageRecord{{Index: 0, Name: "sdimg_TEST", EntryID: 7, FileLocal: "files/test-image", OriginalHash: hash, OriginalSize: 4, WorkspaceHash: hash, SFOSHA256: hash}}, MetadataHash: hash}
	if err := c.saveRecord(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestConfigureCanonicalizesNativeGrantedOSAlias(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("OS does not permit test symlink: %v", err)
	}
	c := &coordinator{status: emptyStatus()}
	if _, err := c.configure(alias); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	if c.root != filepath.Join(canonical, "console") {
		t.Fatal("native-granted root alias was not resolved", c.root)
	}
}

func TestConfigureLocalPortsAreValidatedAndResetByZeroDefaults(t *testing.T) {
	c := testCoordinator(t)
	directory := filepath.Dir(c.root)
	for _, ports := range []LocalPorts{{LocalControlPort: -1}, {LocalDataPort: 65536}, {LocalControlPort: 11004, LocalDataPort: 11004}} {
		if _, err := c.configure(directory, ports); err == nil {
			t.Fatal("invalid/repeated local listener accepted", ports)
		}
	}
	ports := LocalPorts{LocalControlPort: 11004, LocalDataPort: 11005, LocalDiscoveryPort: 11006}
	if _, err := c.configure(directory, ports); err != nil {
		t.Fatal(err)
	}
	if c.snapshot().LocalPorts != ports {
		t.Fatal("explicit listeners not retained")
	}
	if _, err := c.configure(directory); err != nil {
		t.Fatal(err)
	}
	if c.snapshot().LocalPorts != (LocalPorts{}) {
		t.Fatal("legacy/default configuration inherited Android ports")
	}
}

func TestNetworkRefreshIsIdempotentAndChangeInvalidatesOnlyCatalog(t *testing.T) {
	c := testCoordinator(t)
	r := testRecord(t, c)
	originalRoot := c.root
	profile := ps5.NetworkProfile{AndroidNetworkHandle: "42", InterfaceName: "wifi-fixture", LocalAddresses: []ps5.LocalAddress{{Address: "192.0.2.7", PrefixLength: 24}}}
	if _, err := c.setNetwork(profile); err != nil {
		t.Fatal(err)
	}
	session := &ps5.TransferSession{}
	cancelled := false
	c.session = session
	c.sessionCancel = func() { cancelled = true }
	c.status.State = "catalog_ready"
	c.status.Users = []User{{ID: r.Backup.Owner}}
	c.status.Entries = r.Entries
	if _, err := c.setNetwork(profile); err != nil || cancelled || c.session != session || c.status.State != "catalog_ready" {
		t.Fatal("same native network closed a live catalogue", err)
	}
	c.status.Busy = true
	other := profile
	other.AndroidNetworkHandle = "43"
	if _, err := c.setNetwork(other); err == nil || !c.network.Equal(profile) || cancelled {
		t.Fatal("busy operation changed its network")
	}
	c.status.Busy = false
	if _, err := c.setNetwork(other); err != nil {
		t.Fatal(err)
	}
	if !cancelled || c.session != nil || len(c.status.Users) != 0 || len(c.status.Entries) != 0 || c.status.State != "network_changed" || c.root != originalRoot {
		t.Fatal("network change failed to invalidate only the old session")
	}
	if _, err := c.loadRecord(r.Backup.ID); err != nil {
		t.Fatal("network update reset stored backups", err)
	}
}

func TestRecordsCannotRedirectWorkspacePackOrImage(t *testing.T) {
	c := testCoordinator(t)
	original := testRecord(t, c)
	for _, kind := range []string{"workspace", "pack", "image", "file"} {
		t.Run(kind, func(t *testing.T) {
			r := original
			r.Images = append([]imageRecord(nil), original.Images...)
			r.Files = append([]fileRecord(nil), original.Files...)
			switch kind {
			case "workspace":
				r.Backup.WorkspacePath = t.TempDir()
			case "pack":
				r.Backup.PackPath = filepath.Join(t.TempDir(), "other.zip")
			case "image":
				r.Images[0].Name = "../../outside"
			case "file":
				r.Files[0].Local = "files/../../outside"
			}
			if err := c.saveRecord(r); err != nil {
				t.Fatal(err)
			}
			if _, err := c.loadRecord(r.Backup.ID); err == nil {
				t.Fatal("redirected backup record accepted")
			}
		})
	}
}

func TestImageHashAndWorkspaceGrantRejectInternalLinks(t *testing.T) {
	c := testCoordinator(t)
	r := testRecord(t, c)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "file"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "linked-image")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("OS does not permit test symlink: %v", err)
	}
	if _, _, _, err := imageHash(link); err == nil {
		t.Fatal("image root symlink accepted")
	}
	imageParent := filepath.Join(r.Backup.WorkspacePath, "image-000")
	if err := os.RemoveAll(imageParent); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, imageParent); err != nil {
		t.Fatal(err)
	}
	if err := validateWorkspaceRoots(r); err == nil {
		t.Fatal("intermediate workspace symlink accepted")
	}
}

func TestCancelDoesNotAllowNewWorkerUntilCleanupFinishes(t *testing.T) {
	c := testCoordinator(t)
	cleanup := make(chan struct{})
	entered := make(chan struct{})
	if _, err := c.start("test", "test", func(ctx context.Context, _ string) error { close(entered); <-ctx.Done(); <-cleanup; return ctx.Err() }); err != nil {
		t.Fatal(err)
	}
	<-entered
	c.stop(true)
	if _, err := c.start("conflict", "conflict", func(context.Context, string) error { return nil }); err == nil {
		t.Fatal("new worker entered before cancelled worker released its ports")
	}
	if _, err := c.configure(filepath.Join(t.TempDir(), "NativeConsole")); err == nil {
		t.Fatal("root changed while cancelled worker was cleaning up")
	}
	close(cleanup)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		id := c.workerID
		c.mu.Unlock()
		if id == "" {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("cancelled worker did not finish")
}

func TestCancelIsIdempotentAfterCompletionAndForIdleCatalog(t *testing.T) {
	for _, state := range []string{"returned", "receipts_settled", "catalog_ready"} {
		t.Run(state, func(t *testing.T) {
			c := testCoordinator(t)
			r := testRecord(t, c)
			r.Confirmed = true
			if err := c.saveRecord(r); err != nil {
				t.Fatal(err)
			}
			dir, _ := c.backupDir(r.Backup.ID)
			recordPath := filepath.Join(dir, "record.json")
			beforeRecord, err := os.ReadFile(recordPath)
			if err != nil {
				t.Fatal(err)
			}
			c.status.State = state
			c.status.Message = "completed synthetic operation"
			c.status.OperationID = "completed-operation"
			beforeStatus := envelope(c.snapshot(), 200, nil)
			cancelled := false
			c.cancel = func() { cancelled = true }
			var session *ps5.TransferSession
			if state == "catalog_ready" {
				session = &ps5.TransferSession{}
				c.session = session
				c.sessionCancel = func() { cancelled = true }
			}
			for attempt := 0; attempt < 3; attempt++ {
				c.stopIfRunning(true)
			}
			if envelope(c.snapshot(), 200, nil) != beforeStatus || cancelled || c.session != session {
				t.Fatal("late cancel changed a completed operation or idle catalogue")
			}
			afterRecord, err := os.ReadFile(recordPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(beforeRecord) != string(afterRecord) {
				t.Fatal("late cancel changed the sealed backup record")
			}
		})
	}
}

func TestWorkerPanicBecomesFailureState(t *testing.T) {
	c := testCoordinator(t)
	if _, err := c.start("test", "test", func(context.Context, string) error { panic("synthetic worker failure") }); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		s := c.snapshot()
		if !s.Busy {
			if s.State != "failed" || s.Error == "" {
				t.Fatal("worker panic did not produce a visible failure", s)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("panicked worker remained busy")
}

type ledgerService struct{ Calls []string }

func (s *ledgerService) Execute(payload string) string {
	var q map[string]any
	_ = json.Unmarshal([]byte(payload), &q)
	op, _ := q["op"].(string)
	s.Calls = append(s.Calls, op)
	state := "released"
	if strings.HasSuffix(op, "receipt") {
		state = "sealed"
	}
	return envelope(map[string]any{"state": state}, 200, nil)
}

func TestUnconfirmedLeaseRequiresExplicitAbandonAndConfirmedCannotAbandon(t *testing.T) {
	c := testCoordinator(t)
	r := testRecord(t, c)
	r.Reservation = &reservation{SID: strings.Repeat("a", 32), Artifact: "test", Account: "fixture-user"}
	if err := c.saveRecord(r); err != nil {
		t.Fatal(err)
	}
	service := &ledgerService{}
	c.service = service
	if err := c.retryReceipts(context.Background(), "test"); err == nil {
		t.Fatal("uncertain persisted transfer was automatically settled")
	}
	if len(service.Calls) != 0 {
		t.Fatal("uncertain transfer reached a receipt/release callback")
	}
	if err := c.abandonReturn(context.Background(), "test", r.Backup.ID); err != nil {
		t.Fatal(err)
	}
	if len(service.Calls) != 1 || !strings.HasSuffix(service.Calls[0], "release") {
		t.Fatal("explicit abandon did not exclusively release", service.Calls)
	}
	r.Confirmed = true
	if err := c.saveRecord(r); err != nil {
		t.Fatal(err)
	}
	if err := c.abandonReturn(context.Background(), "test", r.Backup.ID); err == nil {
		t.Fatal("confirmed transfer was abandoned")
	}
	if len(service.Calls) != 1 {
		t.Fatal("confirmed transfer incorrectly called release")
	}
}
