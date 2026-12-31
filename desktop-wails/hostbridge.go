package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	hostBridgeVersion = 1
	hostBridgeMaxBody = 1 << 20
)

// HostBridgeInfo describes the local module bridge. External module backends
// (and external/browser UIs) use the loopback URL + bearer token to read host
// context/workspaces and to request PS5 return/upload preparation.
type HostBridgeInfo struct {
	Running    bool   `json:"running"`
	URL        string `json:"url,omitempty"`
	Token      string `json:"token,omitempty"`
	BridgeFile string `json:"bridgeFile,omitempty"`
	Version    int    `json:"version"`
}

type hostBridgeServer struct {
	desktop  *Desktop
	listener net.Listener
	server   *http.Server
	url      string
	token    string
	filePath string
	started  time.Time
	stopOnce sync.Once
}

func newHostBridgeServer(desktop *Desktop) (*hostBridgeServer, error) {
	if desktop == nil {
		return nil, fmt.Errorf("host bridge requires a desktop instance")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("无法启动 Host Bridge 端口：%w", err)
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("无法生成 Bridge 令牌：%w", err)
	}
	bridge := &hostBridgeServer{
		desktop:  desktop,
		listener: listener,
		token:    hex.EncodeToString(tokenBytes),
		url:      "http://" + listener.Addr().String(),
		started:  time.Now(),
		filePath: filepath.Join(accountDataDir(), "bridge.json"),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/bridge/v1/", bridge.handle)
	bridge.server = &http.Server{
		Handler:           bridge.withCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		_ = bridge.server.Serve(listener)
	}()
	if err := bridge.writeInfoFile(); err != nil {
		_ = bridge.server.Close()
		_ = listener.Close()
		return nil, err
	}
	return bridge, nil
}

func (b *hostBridgeServer) writeInfoFile() error {
	if err := os.MkdirAll(filepath.Dir(b.filePath), 0o700); err != nil {
		return fmt.Errorf("无法创建 Bridge 信息目录：%w", err)
	}
	info := HostBridgeInfo{
		Running:    true,
		URL:        b.url,
		Token:      b.token,
		BridgeFile: b.filePath,
		Version:    hostBridgeVersion,
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	temporary := b.filePath + ".tmp"
	if err := os.WriteFile(temporary, raw, 0o600); err != nil {
		return fmt.Errorf("无法写入 Bridge 信息文件：%w", err)
	}
	if err := os.Rename(temporary, b.filePath); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("无法写入 Bridge 信息文件：%w", err)
	}
	return nil
}

func (b *hostBridgeServer) stop() {
	b.stopOnce.Do(func() {
		_ = b.server.Close()
		_ = os.Remove(b.filePath)
	})
}

func (b *hostBridgeServer) info() HostBridgeInfo {
	if b == nil {
		return HostBridgeInfo{}
	}
	return HostBridgeInfo{
		Running:    true,
		URL:        b.url,
		Token:      b.token,
		BridgeFile: b.filePath,
		Version:    hostBridgeVersion,
	}
}

func (b *hostBridgeServer) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-XCSave-Bridge-Token")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (b *hostBridgeServer) authorized(r *http.Request) bool {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-XCSave-Bridge-Token"))
	}
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(b.token)) == 1
}

func bridgeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(payload)
}

func bridgeError(w http.ResponseWriter, status int, message string) {
	bridgeJSON(w, status, map[string]any{"error": message, "status": status})
}

func (b *hostBridgeServer) handle(w http.ResponseWriter, r *http.Request) {
	if !b.authorized(r) {
		bridgeError(w, http.StatusUnauthorized, "需要有效的 Host Bridge 令牌")
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/bridge/v1"), "/")
	parts := strings.Split(path, "/")
	if path == "" {
		bridgeError(w, http.StatusNotFound, "未知的 Bridge 端点")
		return
	}
	switch parts[0] {
	case "context":
		if r.Method != http.MethodGet {
			bridgeError(w, http.StatusMethodNotAllowed, "只支持 GET")
			return
		}
		b.handleContext(w)
	case "workspaces":
		b.handleWorkspaces(w, r, parts[1:])
	case "upload":
		if len(parts) == 2 && parts[1] == "status" {
			if r.Method != http.MethodGet {
				bridgeError(w, http.StatusMethodNotAllowed, "只支持 GET")
				return
			}
			bridgeJSON(w, http.StatusOK, b.desktop.PS5UploadStatus())
			return
		}
		bridgeError(w, http.StatusNotFound, "未知的 Bridge 端点")
	default:
		bridgeError(w, http.StatusNotFound, "未知的 Bridge 端点")
	}
}

func (b *hostBridgeServer) handleContext(w http.ResponseWriter) {
	root := ""
	workspaceCount := 0
	if b.desktop.ps5transfer != nil {
		if resolved, err := b.desktop.ps5transfer.effectiveBackupRoot(); err == nil {
			root = resolved
		}
		if workspaces, err := b.desktop.PS5RawWorkspaces(); err == nil {
			workspaceCount = len(workspaces)
		}
	}
	payload := map[string]any{
		"bridgeVersion":   hostBridgeVersion,
		"hostVersion":     betaVersion,
		"dataDir":         accountDataDir(),
		"backupRoot":      root,
		"workspaces":      workspaceCount,
		"modules":         b.desktop.GameModules(),
		"externalModules": b.desktop.ExternalModules(),
		"modulesRoot":     externalModulesRoot(),
		"capabilities": []string{
			"context", "workspaces", "pc-workspace", "open-folder", "return-preview", "return-confirm", "upload-status",
		},
	}
	bridgeJSON(w, http.StatusOK, payload)
}

func (b *hostBridgeServer) handleWorkspaces(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			bridgeError(w, http.StatusMethodNotAllowed, "只支持 GET")
			return
		}
		workspaces, err := b.desktop.PS5RawWorkspaces()
		if err != nil {
			bridgeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		bridgeJSON(w, http.StatusOK, map[string]any{"workspaces": workspaces})
		return
	}
	id := rest[0]
	action := ""
	if len(rest) > 1 {
		action = strings.Join(rest[1:], "/")
	}
	switch action {
	case "":
		if r.Method != http.MethodGet {
			bridgeError(w, http.StatusMethodNotAllowed, "只支持 GET")
			return
		}
		manifest, err := b.desktop.moduleWorkspace(id)
		if err != nil {
			bridgeError(w, http.StatusNotFound, err.Error())
			return
		}
		bridgeJSON(w, http.StatusOK, manifest)
	case "open", "open-folder":
		if r.Method != http.MethodPost {
			bridgeError(w, http.StatusMethodNotAllowed, "只支持 POST")
			return
		}
		manifest, err := b.desktop.moduleWorkspace(id)
		if err != nil {
			bridgeError(w, http.StatusNotFound, err.Error())
			return
		}
		if action == "open-folder" {
			if err := openFolderPath(manifest.WorkspaceDir); err != nil {
				bridgeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			bridgeJSON(w, http.StatusOK, map[string]any{"opened": true, "workspaceDir": manifest.WorkspaceDir})
			return
		}
		bridgeJSON(w, http.StatusOK, map[string]any{
			"workspace":    manifest,
			"workspaceDir": manifest.WorkspaceDir,
			"packPath":     manifest.PackPath,
		})
	case "return":
		if r.Method != http.MethodPost {
			bridgeError(w, http.StatusMethodNotAllowed, "只支持 POST")
			return
		}
		manifest, err := b.desktop.ps5transfer.rawWorkspaceByID(id)
		if err != nil {
			bridgeError(w, http.StatusNotFound, err.Error())
			return
		}
		preview, err := b.desktop.PreparePS5Upload(manifest.WorkspaceDir)
		if err != nil {
			bridgeError(w, http.StatusBadRequest, err.Error())
			return
		}
		bridgeJSON(w, http.StatusOK, preview)
	case "return/confirm":
		if r.Method != http.MethodPost {
			bridgeError(w, http.StatusMethodNotAllowed, "只支持 POST")
			return
		}
		manifest, err := b.desktop.ps5transfer.rawWorkspaceByID(id)
		if err != nil {
			bridgeError(w, http.StatusNotFound, err.Error())
			return
		}
		var body struct {
			Token           string `json:"token"`
			VerifyRoundTrip bool   `json:"verifyRoundTrip"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, hostBridgeMaxBody)).Decode(&body)
		}
		if strings.TrimSpace(body.Token) == "" {
			bridgeError(w, http.StatusBadRequest, "缺少 return/confirm 的 token（先调用 return 获取确认令牌）")
			return
		}
		status, err := b.desktop.StartPS5Upload(manifest.WorkspaceDir, body.Token, body.VerifyRoundTrip)
		if err != nil {
			bridgeError(w, http.StatusBadRequest, err.Error())
			return
		}
		bridgeJSON(w, http.StatusAccepted, status)
	default:
		bridgeError(w, http.StatusNotFound, "未知的 Bridge 工作区操作")
	}
}

/* ---------- Desktop bridge lifecycle ---------- */

// StartHostBridge starts the loopback module bridge and writes bridge.json to
// the host data directory for external module backends.
func (d *Desktop) StartHostBridge() (HostBridgeInfo, error) {
	d.bridgeMu.Lock()
	defer d.bridgeMu.Unlock()
	if d.bridge != nil {
		return d.bridge.info(), nil
	}
	bridge, err := newHostBridgeServer(d)
	if err != nil {
		return HostBridgeInfo{}, err
	}
	d.bridge = bridge
	return bridge.info(), nil
}

// StopHostBridge stops the module bridge and removes bridge.json.
func (d *Desktop) StopHostBridge() {
	d.bridgeMu.Lock()
	bridge := d.bridge
	d.bridge = nil
	d.bridgeMu.Unlock()
	if bridge != nil {
		bridge.stop()
	}
}

// HostBridgeInfo returns the current bridge status; Token is empty when the
// bridge is not running.
func (d *Desktop) HostBridgeInfo() HostBridgeInfo {
	d.bridgeMu.Lock()
	bridge := d.bridge
	d.bridgeMu.Unlock()
	if bridge == nil {
		return HostBridgeInfo{Version: hostBridgeVersion}
	}
	return bridge.info()
}
