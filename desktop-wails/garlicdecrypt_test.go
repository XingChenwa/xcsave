package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGarlicFileHTTPClientUsesLongTimeout(t *testing.T) {
	base := &http.Client{Timeout: garlicRequestTimeout}
	client := &garlicClient{httpClient: base}
	fileClient := client.fileHTTPClient()
	if fileClient == base {
		t.Fatal("fileHTTPClient must return a copy")
	}
	if fileClient.Timeout != garlicFileRequestTimeout {
		t.Fatalf("file timeout = %s", fileClient.Timeout)
	}
	if base.Timeout != garlicRequestTimeout {
		t.Fatalf("base timeout was mutated: %s", base.Timeout)
	}
	if resultClient := client.resultHTTPClient(); resultClient.Timeout != 0 {
		t.Fatalf("result timeout = %s, want none (idle timeout is enforced while streaming)", resultClient.Timeout)
	}
}

func TestGarlicNetworkErrorReasons(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "请求超时"},
		{context.Canceled, "请求已取消"},
		{errors.New("read tcp: connection reset by peer"), "连接被重置"},
		{errors.New("unexpected EOF"), "连接被断开"},
		{errors.New("dial tcp: connectex: No connection could be made because the target machine actively refused it"), "连接被拒绝"},
	}
	for _, testCase := range cases {
		if got := garlicNetworkError(testCase.err).Error(); !strings.Contains(got, testCase.want) {
			t.Fatalf("error for %v = %q, want %q", testCase.err, got, testCase.want)
		}
	}
}

func TestGarlicSavesDecryptJobDirectUpload(t *testing.T) {
	oldThreshold, oldChunk := garlicChunkThresholdBytes, garlicUploadChunkBytes
	garlicChunkThresholdBytes, garlicUploadChunkBytes = 48<<20, 10<<20
	t.Cleanup(func() {
		garlicChunkThresholdBytes, garlicUploadChunkBytes = oldThreshold, oldChunk
	})
	workerKey := strings.Repeat("w", 32)
	installationID := "decrypt-direct"
	source := filepath.Join(t.TempDir(), "save-image.bin")
	sourceContent := []byte("direct-decrypt-payload")
	if err := os.WriteFile(source, sourceContent, 0o600); err != nil {
		t.Fatal(err)
	}
	resultContent := []byte("PK\x03\x04direct-decrypted-batch")
	var mu sync.Mutex
	var capturedFields map[string]string
	var capturedName string
	var capturedContent []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Worker-Key") != workerKey || r.Header.Get("X-Installation-Id") != installationID {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/jobs":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, `{"message":"bad multipart"}`, http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("files")
			if err != nil {
				http.Error(w, `{"message":"missing file"}`, http.StatusBadRequest)
				return
			}
			content, _ := io.ReadAll(file)
			_ = file.Close()
			mu.Lock()
			capturedFields = map[string]string{
				"operation":       r.FormValue("operation"),
				"include_sce_sys": r.FormValue("include_sce_sys"),
				"platform":        r.FormValue("platform"),
				"upload_ids":      r.FormValue("upload_ids"),
			}
			capturedName = header.Filename
			capturedContent = content
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"job_id":"decrypt-direct","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/decrypt-direct":
			_, _ = w.Write([]byte(`{"status":"done"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/decrypt-direct/result":
			_, _ = w.Write(resultContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &garlicClient{
		httpClient:     server.Client(),
		baseURL:        server.URL,
		dataDir:        t.TempDir(),
		version:        "test",
		workerKey:      workerKey,
		installationID: installationID,
	}
	resultPath := filepath.Join(t.TempDir(), "decrypted", "batch.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var progressEvents []garlicFileJobProgress
	var progressMu sync.Mutex
	if err := client.decryptSavesWithProgress(ctx, []garlicJobFile{{Name: "image.bin", Path: source}}, resultPath,
		func(progress garlicFileJobProgress) {
			progressMu.Lock()
			progressEvents = append(progressEvents, progress)
			progressMu.Unlock()
		}); err != nil {
		t.Fatal(err)
	}
	downloading := false
	progressMu.Lock()
	for _, progress := range progressEvents {
		if progress.Phase == "downloading" && progress.DownloadedBytes == int64(len(resultContent)) &&
			progress.DownloadTotalBytes == int64(len(resultContent)) {
			downloading = true
		}
	}
	progressMu.Unlock()
	if !downloading {
		t.Fatalf("direct decrypt progress = %#v", progressEvents)
	}
	raw, err := os.ReadFile(resultPath)
	if err != nil || string(raw) != string(resultContent) {
		t.Fatalf("decrypted result = %q / %v", raw, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if capturedFields["operation"] != "decrypt" || capturedFields["include_sce_sys"] != "true" ||
		capturedFields["platform"] != "ps5" || capturedFields["upload_ids"] != "" {
		t.Fatalf("job fields = %#v", capturedFields)
	}
	if capturedName != "image.bin" || string(capturedContent) != string(sourceContent) {
		t.Fatalf("uploaded file = %q / %q", capturedName, capturedContent)
	}
}

func TestGarlicSavesDecryptJobChunkedUpload(t *testing.T) {
	oldThreshold, oldChunk := garlicChunkThresholdBytes, garlicUploadChunkBytes
	garlicChunkThresholdBytes, garlicUploadChunkBytes = 4, 3
	t.Cleanup(func() {
		garlicChunkThresholdBytes, garlicUploadChunkBytes = oldThreshold, oldChunk
	})
	workerKey := strings.Repeat("w", 32)
	installationID := "decrypt-chunked"
	source := filepath.Join(t.TempDir(), "save-image.bin")
	sourceContent := []byte("0123456789")
	if err := os.WriteFile(source, sourceContent, 0o600); err != nil {
		t.Fatal(err)
	}
	const uploadID = "123e4567-e89b-12d3-a456-426614174000"
	resultContent := []byte("PK\x03\x04chunked-decrypted-batch")
	var mu sync.Mutex
	var chunks [][]byte
	chunkAttempts := 0
	var jobFields map[string]string
	completed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Worker-Key") != workerKey || r.Header.Get("X-Installation-Id") != installationID {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/upload/init":
			var payload struct {
				Filename  string `json:"filename"`
				TotalSize int64  `json:"total_size"`
				ChunkSize int64  `json:"chunk_size"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil ||
				payload.Filename != "save-image.bin" || payload.TotalSize != int64(len(sourceContent)) ||
				payload.ChunkSize != garlicUploadChunkBytes {
				http.Error(w, `{"message":"bad upload init"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"upload_id":"` + uploadID + `"}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/upload/"+uploadID+"/chunk/"):
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			chunkAttempts++
			if chunkAttempts == 1 {
				mu.Unlock()
				http.Error(w, `{"message":"temporary failure"}`, http.StatusServiceUnavailable)
				return
			}
			chunks = append(chunks, body)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/api/upload/"+uploadID+"/complete":
			mu.Lock()
			completed = true
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/jobs":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, `{"message":"bad multipart"}`, http.StatusBadRequest)
				return
			}
			mu.Lock()
			jobFields = map[string]string{
				"operation":       r.FormValue("operation"),
				"include_sce_sys": r.FormValue("include_sce_sys"),
				"platform":        r.FormValue("platform"),
				"upload_ids":      r.FormValue("upload_ids"),
			}
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"job_id":"decrypt-chunked","status":"queued"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/decrypt-chunked":
			_, _ = w.Write([]byte(`{"status":"done"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/jobs/decrypt-chunked/result":
			_, _ = w.Write(resultContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := &garlicClient{
		httpClient:     server.Client(),
		baseURL:        server.URL,
		dataDir:        t.TempDir(),
		version:        "test",
		workerKey:      workerKey,
		installationID: installationID,
	}
	resultPath := filepath.Join(t.TempDir(), "batch.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var progressEvents []garlicFileJobProgress
	var progressMu sync.Mutex
	if err := client.decryptSavesWithProgress(ctx, []garlicJobFile{{Name: "save-image.bin", Path: source}}, resultPath,
		func(progress garlicFileJobProgress) {
			progressMu.Lock()
			progressEvents = append(progressEvents, progress)
			progressMu.Unlock()
		}); err != nil {
		t.Fatal(err)
	}
	uploadProgress := false
	downloadProgress := false
	progressMu.Lock()
	for _, progress := range progressEvents {
		if progress.Phase == "uploading" && progress.UploadedBytes > 0 &&
			progress.UploadTotalBytes == int64(len(sourceContent)) {
			uploadProgress = true
		}
		if progress.Phase == "downloading" && progress.DownloadedBytes == int64(len(resultContent)) {
			downloadProgress = true
		}
	}
	progressMu.Unlock()
	if !uploadProgress || !downloadProgress {
		t.Fatalf("chunked decrypt progress = %#v", progressEvents)
	}
	raw, err := os.ReadFile(resultPath)
	if err != nil || string(raw) != string(resultContent) {
		t.Fatalf("decrypted result = %q / %v", raw, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !completed || len(chunks) != 4 || chunkAttempts != 5 {
		t.Fatalf("upload complete=%v chunks=%d attempts=%d", completed, len(chunks), chunkAttempts)
	}
	var reassembled []byte
	for _, chunk := range chunks {
		reassembled = append(reassembled, chunk...)
	}
	if string(reassembled) != string(sourceContent) {
		t.Fatalf("uploaded chunks = %q", reassembled)
	}
	if jobFields["operation"] != "decrypt" || jobFields["include_sce_sys"] != "true" ||
		jobFields["platform"] != "ps5" || !strings.Contains(jobFields["upload_ids"], uploadID) {
		t.Fatalf("job fields = %#v", jobFields)
	}
}
