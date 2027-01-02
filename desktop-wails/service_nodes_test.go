package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"xcsave/modulehub"
)

func nodeTestJSON(r *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}
}

func TestServiceNodeSelectionPersistsAndAppliesOnNextDesktop(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dir)
	t.Cleanup(func() { _ = modulehub.SetServiceNode(modulehub.ServiceNodeAuto) })
	d := newDesktopWithLogs(newClientLog(dir))
	if got := modulehub.SelectedServiceNode(); got != modulehub.ServiceNodeAuto {
		t.Fatalf("fresh desktop selected %q", got)
	}
	if err := d.SelectServiceNode("invalid"); err == nil {
		t.Fatal("invalid node accepted")
	}
	if err := d.SelectServiceNode(modulehub.ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	if modulehub.SelectedServiceNode() != modulehub.ServiceNodeEdgeOne {
		t.Fatal("selection was not applied immediately")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "service-node-v1.json"))
	if err != nil || !strings.Contains(string(raw), `"selected":"edgeone"`) {
		t.Fatalf("preference not persisted: %v %s", err, raw)
	}
	if info, err := os.Stat(filepath.Join(dir, "service-node-v1.json")); err != nil {
		t.Fatalf("preference file missing: %v", err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		// Windows does not expose POSIX mode bits; the file inherits the
		// per-user profile ACL there instead of the mode passed to WriteFile.
		t.Fatalf("preference permissions are too broad: %v", info)
	}
	_ = newDesktopWithLogs(newClientLog(dir))
	if got := modulehub.SelectedServiceNode(); got != modulehub.ServiceNodeEdgeOne {
		t.Fatalf("next desktop selected %q", got)
	}
	options := d.ServiceNodeOptions()
	if len(options) != 2 || options[0].BaseURL != "https://api.xcsave.fun/v2" || options[1].BaseURL != "https://savecdn.uuze.cn/v3" {
		t.Fatalf("unexpected options: %+v", options)
	}
}

func TestAccountLoginAndCatalogUseSelectedNode2(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() {
		http.DefaultTransport = previous
		_ = modulehub.SetServiceNode(modulehub.ServiceNodeAuto)
	})
	dir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dir)
	if err := modulehub.SetServiceNode(modulehub.ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	const loginID = "0123456789abcdef0123456789abcdef"
	const pollToken = "PPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPP"
	const browserTicket = "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	var starts, deletes int32
	http.DefaultTransport = hubTransportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != modulehub.Node2Host {
			t.Errorf("request escaped node 2: %s %s", r.URL.Host, r.URL.Path)
			return nil, errors.New("unexpected host")
		}
		if !strings.HasPrefix(r.URL.Path, "/v3/") {
			t.Errorf("node 2 request used the wrong path: %s", r.URL.Path)
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v3/healthz" {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Error("health probe carried credentials")
			}
			return nodeTestJSON(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v3/auth/start" {
			atomic.AddInt32(&starts, 1)
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Error("login start carried stale credentials")
			}
			var body struct {
				Device  string `json:"deviceId"`
				Port    int    `json:"loopbackPort"`
				Website bool   `json:"website"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Device) != 32 || body.Port < 1024 || !body.Website {
				t.Error("login start body changed")
			}
			response := map[string]any{
				"loginId":     loginID,
				"pollToken":   pollToken,
				"browserUrl":  modulehub.Node2Origin + modulehub.Node2APIPath + "/auth/browser/" + browserTicket,
				"completeUrl": modulehub.Node2Origin + modulehub.Node2APIPath + "/auth/complete",
				"expiresAt":   time.Now().Add(5 * time.Minute).Unix(),
				"interval":    3,
			}
			raw, _ := json.Marshal(response)
			return nodeTestJSON(r, 200, string(raw)), nil
		}
		if r.Method == http.MethodPost && r.URL.Path == "/v3/auth/poll/"+loginID {
			if r.Header.Get("Authorization") != "Bearer "+pollToken {
				t.Error("poll lost its poll token")
			}
			return nodeTestJSON(r, 200, `{"status":"pending"}`), nil
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/v3/auth/poll/"+loginID {
			atomic.AddInt32(&deletes, 1)
			response := &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}
			return response, nil
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v3/modules" {
			if r.URL.Query().Get("runtime") != "native" {
				t.Error("module catalog lost its query")
			}
			return nodeTestJSON(r, 200, `{"schemaVersion":1,"modules":[]}`), nil
		}
		t.Errorf("unexpected node 2 request: %s %s", r.Method, r.URL.Path)
		return nodeTestJSON(r, 404, `{"error":"not found"}`), nil
	})
	client := newAccountClient()
	if client.baseURL != modulehub.ServiceOrigin {
		t.Fatalf("account base changed: %s", client.baseURL)
	}
	client.openBrowser = func(string) error { return errors.New("browser unavailable") }
	defer client.cancelLogin(context.Background())
	info, err := client.startLogin(context.Background())
	if err != nil {
		t.Fatal("login start through node 2 failed:", err)
	}
	if !strings.HasPrefix(info.BrowserURL, modulehub.Node2Origin+modulehub.Node2APIPath+"/auth/browser/") || info.CompleteURL != modulehub.Node2Origin+modulehub.Node2APIPath+"/auth/complete" || info.BrowserOpened || !client.accountStatus().Waiting {
		t.Fatalf("login start returned unexpected state: %+v", info)
	}
	pending, err := client.pollLogin(context.Background())
	if err != nil || pending.Status != "pending" {
		t.Fatalf("poll through node 2 failed: %+v %v", pending, err)
	}
	status := client.cancelLogin(context.Background())
	if status.Waiting || atomic.LoadInt32(&starts) != 1 || atomic.LoadInt32(&deletes) != 1 {
		t.Fatalf("cancel through node 2 failed: waiting=%v starts=%d deletes=%d", status.Waiting, starts, deletes)
	}
	var catalog struct {
		SchemaVersion int                `json:"schemaVersion"`
		Modules       []modulehub.Module `json:"modules"`
	}
	if err := storeJSON(context.Background(), modulehub.ServiceOrigin, "/modules?os=windows&arch=amd64&runtime=native", &catalog); err != nil {
		t.Fatal("catalog through node 2 failed:", err)
	}
}

func TestDesktopProbeReportsBothNodes(t *testing.T) {
	previous := http.DefaultTransport
	t.Cleanup(func() {
		http.DefaultTransport = previous
		_ = modulehub.SetServiceNode(modulehub.ServiceNodeAuto)
	})
	dir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dir)
	d := newDesktopWithLogs(newClientLog(dir))
	if err := d.SelectServiceNode(modulehub.ServiceNodeEdgeOne); err != nil {
		t.Fatal(err)
	}
	http.DefaultTransport = hubTransportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v2/healthz":
			time.Sleep(20 * time.Millisecond)
			return nodeTestJSON(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		case "/v3/healthz":
			return nodeTestJSON(r, 200, `{"status":"ok","service":"xcsave"}`), nil
		default:
			t.Errorf("unexpected probe request: %s", r.URL)
			return nodeTestJSON(r, 404, `{}`), nil
		}
	})
	report := d.ProbeServiceNodes()
	if len(report.Nodes) != 2 || report.Selected != modulehub.ServiceNodeEdgeOne || report.ProbedAt == 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
	// DNS lookup happens before the mocked transport, so its real latency varies
	// by platform and network. Assert the reported fastest matches the measured
	// minimum rather than assuming the zero-delay mock always wins.
	fastest := ""
	var fastestLatency int64
	for _, node := range report.Nodes {
		if node.Available && (fastest == "" || node.LatencyMS < fastestLatency) {
			fastest, fastestLatency = node.ID, node.LatencyMS
		}
	}
	if fastest == "" || report.Fastest != fastest {
		t.Fatalf("fastest node does not match measured latencies: fastest=%q %+v", fastest, report)
	}
	if !report.Nodes[0].Available || !report.Nodes[1].Available || report.Nodes[0].LatencyMS < 15 || report.Nodes[0].Endpoint != "https://api.xcsave.fun/v2/healthz" || report.Nodes[1].Endpoint != "https://savecdn.uuze.cn/v3/healthz" {
		t.Fatalf("unexpected node probes: %+v", report.Nodes)
	}
}
