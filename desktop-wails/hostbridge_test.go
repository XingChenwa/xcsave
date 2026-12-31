package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xcsavebeta/rawps5"
)

func writeTestRawWorkspace(t *testing.T, backupRoot, id string) (downloadDir, workspaceDir string) {
	t.Helper()
	downloadDir = filepath.Join(backupRoot, "ps5", "00000002", "PPSA01547", "20260101-000000")
	workspaceDir = filepath.Join(downloadDir, "local", "workspace")
	if err := os.MkdirAll(workspaceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadDir, "download.json"), []byte(`{"schema":1,"raw":true,"owner":"00000002"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	packPath := filepath.Join(downloadDir, "local", "imported.zip")
	dir := filepath.Join(workspaceDir, "image-000", "sdimg_fake")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "slot"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := rawps5.WritePack(workspaceDir, packPath); err != nil {
		t.Fatal(err)
	}
	manifest := RawWorkspaceManifest{
		Schema:       1,
		ID:           id,
		CreatedAt:    1767225600,
		Host:         "127.0.0.1",
		HostID:       "aabbccddeeff",
		Firmware:     "14220000",
		Owner:        "00000002",
		OwnerName:    "Transfer Tester",
		DownloadDir:  downloadDir,
		WorkspaceDir: workspaceDir,
		PackPath:     packPath,
		Images: []RawWorkspaceImage{{
			Index: 0, Prefix: "image-000", Leaf: "sdimg_fake", EntryID: 7,
			TitleID: "PPSA01547", Title: "Grand Theft Auto VI",
		}},
		Titles: []RawWorkspaceTitle{{
			TitleID: "PPSA01547", Name: "Grand Theft Auto VI", SaveCount: 1, ImageCount: 1,
		}},
	}
	if err := writeRawWorkspaceManifest(workspaceDir, manifest); err != nil {
		t.Fatal(err)
	}
	return downloadDir, workspaceDir
}

func bridgeRequest(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestHostBridgeContextAndWorkspaces(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("XCSAVE_DATA_DIR", dataDir)
	t.Setenv("XCSAVE_MODULES_DIR", filepath.Join(t.TempDir(), "modules"))
	desktop := NewDesktop()
	backupRoot := filepath.Join(t.TempDir(), "ps5-backups")
	desktop.ps5transfer.backupRootOverride = backupRoot
	_, workspaceDir := writeTestRawWorkspace(t, backupRoot, "ws-test")
	defer desktop.StopHostBridge()

	info, err := desktop.StartHostBridge()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Running || info.URL == "" || info.Token == "" {
		t.Fatalf("bridge info = %#v", info)
	}
	defer desktop.StopHostBridge()

	// Unauthorized requests must be rejected.
	unauthorized := bridgeRequest(t, http.MethodGet, info.URL+"/bridge/v1/context", "", nil)
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.StatusCode)
	}
	_ = unauthorized.Body.Close()

	contextResponse := bridgeRequest(t, http.MethodGet, info.URL+"/bridge/v1/context", info.Token, nil)
	if contextResponse.StatusCode != http.StatusOK {
		t.Fatalf("context status = %d", contextResponse.StatusCode)
	}
	var contextPayload struct {
		BridgeVersion int      `json:"bridgeVersion"`
		HostVersion   string   `json:"hostVersion"`
		Workspaces    int      `json:"workspaces"`
		Capabilities  []string `json:"capabilities"`
	}
	if err := json.NewDecoder(contextResponse.Body).Decode(&contextPayload); err != nil {
		t.Fatal(err)
	}
	_ = contextResponse.Body.Close()
	if contextPayload.BridgeVersion != 1 || contextPayload.HostVersion != betaVersion ||
		contextPayload.Workspaces != 1 || len(contextPayload.Capabilities) == 0 {
		t.Fatalf("context = %#v", contextPayload)
	}

	listResponse := bridgeRequest(t, http.MethodGet, info.URL+"/bridge/v1/workspaces", info.Token, nil)
	if listResponse.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", listResponse.StatusCode)
	}
	var listPayload struct {
		Workspaces []RawWorkspaceSummary `json:"workspaces"`
	}
	if err := json.NewDecoder(listResponse.Body).Decode(&listPayload); err != nil {
		t.Fatal(err)
	}
	_ = listResponse.Body.Close()
	if len(listPayload.Workspaces) != 1 || listPayload.Workspaces[0].ID != "ws-test" ||
		listPayload.Workspaces[0].WorkspaceDir != workspaceDir {
		t.Fatalf("workspaces = %#v", listPayload.Workspaces)
	}

	detailResponse := bridgeRequest(t, http.MethodGet, info.URL+"/bridge/v1/workspaces/ws-test", info.Token, nil)
	if detailResponse.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d", detailResponse.StatusCode)
	}
	var manifest RawWorkspaceManifest
	if err := json.NewDecoder(detailResponse.Body).Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	_ = detailResponse.Body.Close()
	if manifest.ID != "ws-test" || manifest.Owner != "00000002" || len(manifest.Titles) != 1 {
		t.Fatalf("manifest = %#v", manifest)
	}

	openResponse := bridgeRequest(t, http.MethodPost, info.URL+"/bridge/v1/workspaces/ws-test/open", info.Token, map[string]any{})
	if openResponse.StatusCode != http.StatusOK {
		t.Fatalf("open status = %d", openResponse.StatusCode)
	}
	var openPayload struct {
		WorkspaceDir string `json:"workspaceDir"`
		PackPath     string `json:"packPath"`
	}
	if err := json.NewDecoder(openResponse.Body).Decode(&openPayload); err != nil {
		t.Fatal(err)
	}
	_ = openResponse.Body.Close()
	if openPayload.WorkspaceDir != workspaceDir || !strings.HasSuffix(openPayload.PackPath, filepath.Join("local", "imported.zip")) {
		t.Fatalf("open payload = %#v", openPayload)
	}

	missing := bridgeRequest(t, http.MethodGet, info.URL+"/bridge/v1/workspaces/missing", info.Token, nil)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing status = %d", missing.StatusCode)
	}
	_ = missing.Body.Close()

	// Return preview requires a connected GarlicSaves account; verify the
	// endpoint reaches the host and returns a structured error rather than 404.
	returnResponse := bridgeRequest(t, http.MethodPost, info.URL+"/bridge/v1/workspaces/ws-test/return", info.Token, map[string]any{})
	if returnResponse.StatusCode != http.StatusBadRequest {
		t.Fatalf("return status = %d", returnResponse.StatusCode)
	}
	_ = returnResponse.Body.Close()

	// bridge.json is written with 0600 and contains the URL/token.
	bridgeFile := filepath.Join(dataDir, "bridge.json")
	raw, err := os.ReadFile(bridgeFile)
	if err != nil {
		t.Fatalf("bridge.json: %v", err)
	}
	var fileInfo HostBridgeInfo
	if err := json.Unmarshal(raw, &fileInfo); err != nil {
		t.Fatal(err)
	}
	if fileInfo.URL != info.URL || fileInfo.Token != info.Token {
		t.Fatalf("bridge.json = %#v", fileInfo)
	}

	desktop.StopHostBridge()
	if _, err := os.Stat(bridgeFile); !os.IsNotExist(err) {
		t.Fatalf("bridge.json should be removed on stop: %v", err)
	}
	if desktop.HostBridgeInfo().Running {
		t.Fatal("bridge still reports running")
	}
}
