package ps5mock

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	console "xcsave.fun/mobile-console"
	engine "xcsave.fun/mobile-engine/enginebridge"
)

func TestLegacyBackupReadOnlyExportRetainsEditedWorkspaceAndOriginals(t *testing.T) {
	base := t.TempDir()
	private := filepath.Join(base, "NativeConsole")
	must(t, map[string]any{"op": "console.configure", "dataDir": private})
	t.Cleanup(func() { call(t, map[string]any{"op": "console.close"}) })
	legacy := filepath.Join(base, "saves", "ps5", Owner, "PPSA01547", "20000101-000000")
	if err := os.MkdirAll(filepath.Join(legacy, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(legacy, "local", "workspace", "image-000", "sdimg_TEST"), 0700); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"schema": 1, "createdAt": int64(946684800), "owner": Owner, "entries": []any{map[string]any{"titleId": "PPSA01547", "titleName": "Synthetic old backup"}}, "files": []any{map[string]any{"local": "files/test-image", "size": 12, "image": true}}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	contents := map[string][]byte{"download.json": raw, "metadata.db": []byte("synthetic metadata"), "files/test-image": []byte("original-raw"), "local/workspace/workspace.json": []byte(`{"id":"old-edited-baseline-must-not-reset"}`), "local/workspace/image-000/sdimg_TEST/save": []byte("already-edited-content")}
	for name, data := range contents {
		if err = os.WriteFile(filepath.Join(legacy, filepath.FromSlash(name)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	listed := must(t, map[string]any{"op": "console.legacyBackups"})
	backups := listed["backups"].([]any)
	if listed["available"] != true || len(backups) != 1 {
		t.Fatal("old backup was not listed", listed)
	}
	backup := backups[0].(map[string]any)
	if backup["readOnly"] != true || backup["canReturn"] != false || backup["hasWorkspace"] != true || backup["hasRawBackup"] != true {
		t.Fatal("old backup capabilities were misrepresented", backup)
	}
	id := backup["id"].(string)
	if _, _, err = console.ModuleWorkspace(id); err == nil {
		t.Fatal("legacy edited workspace was granted a new editable/returnable baseline")
	}
	must(t, map[string]any{"op": "console.exportLegacyBackup", "backupId": id})
	status := wait(t, "legacy_exported")
	output := status["exportPath"].(string)
	if !strings.HasPrefix(output, filepath.Join(private, "console", "exports")+string(filepath.Separator)) {
		t.Fatal("legacy export escaped new private root")
	}
	z, err := zip.OpenReader(output)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	archived := map[string][]byte{}
	for _, member := range z.File {
		r, e := member.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		archived[member.Name] = data
	}
	for name, expected := range contents {
		if !bytes.Equal(archived[name], expected) {
			t.Fatalf("legacy export changed/omitted %s", name)
		}
		original, e := os.ReadFile(filepath.Join(legacy, filepath.FromSlash(name)))
		if e != nil || !bytes.Equal(original, expected) {
			t.Fatalf("legacy original changed: %s", name)
		}
	}
}

func TestDiscoveryUsesActualPublicConsoleProtocol(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var local net.IP
	var localPrefix int
	for _, network := range interfaces {
		addresses, _ := network.Addrs()
		for _, address := range addresses {
			ipnet, ok := address.(*net.IPNet)
			if ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() && !ipnet.IP.IsUnspecified() {
				local = ipnet.IP.To4()
				localPrefix, _ = ipnet.Mask.Size()
				break
			}
		}
		if local != nil {
			break
		}
	}
	if local == nil {
		t.Skip("host has no nonloopback IPv4 for the established discovery filter")
	}
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 1006})
	if err != nil {
		t.Skipf("dedicated discovery fixture port is occupied: %v", err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seenSourcePort := make(chan int, 1)
	go func() {
		for {
			buffer := make([]byte, 2048)
			n, remote, e := listener.ReadFromUDP(buffer)
			if e != nil || ctx.Err() != nil {
				return
			}
			if strings.HasPrefix(string(buffer[:n]), "SRCH ") {
				select {
				case seenSourcePort <- remote.Port:
				default:
				}
				_, _ = listener.WriteToUDP([]byte("HTTP/1.1 200 Ok\nhost-id:"+HostID+"\nhost-name:Synthetic PS5 fixture\nhost-type:PS5\nsystem-version:"+Firmware+"\nhost-request-port:1004\n"), remote)
			}
		}
	}()
	engine.SetSaveService(nil)
	must(t, map[string]any{"op": "console.configure", "dataDir": filepath.Join(t.TempDir(), "NativeConsole"), "localControlPort": 11004, "localDataPort": 11005, "localDiscoveryPort": 11006})
	must(t, map[string]any{"op": "console.network", "interfaceName": "native-fixture", "localAddresses": []any{map[string]any{"address": local.String(), "prefixLength": localPrefix}}})
	t.Cleanup(func() { call(t, map[string]any{"op": "console.close"}) })
	must(t, map[string]any{"op": "console.discover", "timeoutMs": 300})
	status := wait(t, "discovered")
	found := status["consoles"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["hostId"] != HostID {
		t.Fatal("wire discovery response did not reach the native bridge", status)
	}
	select {
	case port := <-seenSourcePort:
		if port <= 1023 || port == 11006 {
			t.Fatalf("active discovery did not preserve an ephemeral source while targeting remote 1006: %d", port)
		}
	default:
		t.Fatal("remote UDP1006 did not observe an active search")
	}
	diagnostics := status["discoveryDiagnostics"].(map[string]any)
	routes := diagnostics["routes"].([]any)
	if diagnostics["localPort"] != float64(0) || len(routes) != 1 || routes[0].(map[string]any)["localAddress"] != local.String() || diagnostics["sendSuccess"].(float64) < 1 || diagnostics["parsed"].(float64) < 1 {
		t.Fatal("public native-source broadcast diagnostics mismatch", diagnostics)
	}
}
