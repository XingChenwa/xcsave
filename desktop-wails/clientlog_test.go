package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestClientLogCancellationAndDeadlineCauses(t *testing.T) {
	l := newClientLog(t.TempDir())
	l.failure("decrypt", "解密", fmt.Errorf("wrapped cancellation: %w", context.Canceled), "8 个镜像")
	entry := l.snapshot(0).Entries[0]
	if entry.Level != "warn" || entry.Message != "Decrypt Cancelled" || entry.Detail != "8 images" {
		t.Fatalf("cancellation logged as failure: %+v", entry)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(context.DeadlineExceeded)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://example.invalid/uploads/chunk/0", nil)
	client := &http.Client{Transport: moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
		return nil, r.Context().Err()
	})}
	_, err := l.request("test", client, req)
	if !errors.Is(err, context.DeadlineExceeded) || logReason(err) != "请求超时" {
		t.Fatalf("deadline reported as cancellation: %v", err)
	}
}

func TestClientLogsConsentAndRestart(t *testing.T) {
	dir := t.TempDir()
	l := newClientLog(dir)
	l.beginSession()
	l.info("decrypt", "session-only entry")
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("default created files", files, err)
	}
	if err := l.setSaving(true); err != nil {
		t.Fatal(err)
	}
	l.info("decrypt", "persisted entry")
	fresh := newClientLog(dir).snapshot(0)
	if !fresh.Saving || len(fresh.Entries) != 1 {
		t.Fatalf("saved state: %+v", fresh)
	}
	disk, _ := os.ReadFile(l.path(logFilename))
	if strings.Contains(string(disk), "session-only entry") {
		t.Fatal("backfilled entries without consent")
	}
	l.endSession()
	l = newClientLog(dir)
	l.beginSession()
	for _, e := range l.snapshot(0).Entries {
		if e.Level == "warn" {
			t.Fatal("normal exit marked as crash", e)
		}
	}
	if err := l.setSaving(false); err != nil {
		t.Fatal(err)
	}
	prior, _ := os.ReadFile(l.path(logFilename))
	l.info("decrypt", "after opt-out entry")
	l.endSession()
	after, _ := os.ReadFile(l.path(logFilename))
	if string(after) != string(prior) {
		t.Fatal("written after disabling")
	}
	if next := newClientLog(dir).snapshot(0); next.Saving || len(next.Entries) != 0 {
		t.Fatal("disabled restart loaded files", next)
	}
	if _, err := os.Stat(l.path(logFilename)); err != nil {
		t.Fatal("opt-out deleted saved files", err)
	}
}

func TestClientLogPlatformMetadata(t *testing.T) {
	l := newClientLog(t.TempDir())
	l.beginSession()
	l.info("decrypt", "Save operation completed")
	data, err := l.export()
	if err != nil {
		t.Fatal(err)
	}
	var row ClientLogEntry
	if err = json.Unmarshal(bytes.SplitN(data, []byte{'\n'}, 2)[0], &row); err != nil {
		t.Fatal(err)
	}
	if row.Platform != runtime.GOOS || row.Arch != runtime.GOARCH || row.Version != betaVersion || row.Build != betaBuild {
		t.Fatal("missing platform metadata", row)
	}
}

func TestClientLogBoundedRotationAndClear(t *testing.T) {
	dir := t.TempDir()
	l := newClientLog(dir)
	if err := l.setSaving(true); err != nil {
		t.Fatal(err)
	}
	l.beginSession()
	for i := 0; i < 1600; i++ {
		l.info("decrypt", "Save operation", fmt.Sprintf("%d %s", i, strings.Repeat("sample record counter ", 40)))
	}
	snap := l.snapshot(0)
	if len(snap.Entries) != logCapacity {
		t.Fatal("unbounded entries", len(snap.Entries))
	}
	if l.snapshot(snap.Revision) != nil {
		t.Fatal("unchanged snapshot returned again")
	}
	snap.Entries[0].Message = "modified outside"
	if l.snapshot(0).Entries[0].Message == "modified outside" {
		t.Fatal("snapshot mutated logger")
	}
	for _, name := range []string{logFilename, logFilename + ".1"} {
		st, err := os.Stat(l.path(name))
		if err != nil || st.Size() > logFileLimit {
			t.Fatal("rotation limit", name, st, err)
		}
	}
	loaded := newClientLog(dir).snapshot(0).Entries
	if len(loaded) == 0 || len(loaded) > logCapacity || loaded[len(loaded)-1].Detail != l.snapshot(0).Entries[logCapacity-1].Detail {
		t.Fatal("cannot reload rotated logs")
	}
	if err := os.WriteFile(l.path("keep.txt"), []byte("user file"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ps5-return.jsonl", "ps5-return.jsonl.1", "external-demo.log"} {
		if err := os.WriteFile(l.path(name), []byte("legacy"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.clear(); err != nil {
		t.Fatal(err)
	}
	if len(l.snapshot(0).Entries) != 0 {
		t.Fatal("clear kept memory entries")
	}
	files, _ := os.ReadDir(l.path(""))
	if len(files) != 2 {
		t.Fatal("incorrect clear scope", files)
	}
	if _, err := os.Stat(l.path("keep.txt")); err != nil {
		t.Fatal("removed unrelated file", err)
	}
	if _, err := os.Stat(l.path(logMarker)); err != nil {
		t.Fatal("clear lost active-session marker", err)
	}
	l.info("module", "清空后")
	if len(l.snapshot(0).Entries) != 1 {
		t.Fatal("clear stopped recording")
	}
}

func TestClientLogFailureDoesNotBreakOperations(t *testing.T) {
	dir := t.TempDir()
	l := newClientLog(dir)
	if err := l.setSaving(true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.path(logFilename), []byte(""), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(l.path(logFilename)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(l.path(logFilename), 0700); err != nil {
		t.Fatal(err)
	}
	l.info("module", "Entry retained after disk write failure")
	if s := l.snapshot(0); s.Warning == "" || s.Entries[len(s.Entries)-1].Message != "Entry retained after disk write failure" {
		t.Fatal(s)
	}
	data, err := l.export()
	if err != nil || !strings.Contains(string(data), "Entry retained after disk write failure") {
		t.Fatal("memory export failed", err)
	}
	other := newClientLog(t.TempDir())
	if err := os.Mkdir(filepath.Join(other.dir, logSetting), 0700); err != nil {
		t.Fatal(err)
	}
	if err := other.setSaving(true); err == nil || other.snapshot(0).Saving {
		t.Fatal("ignored preference write failure")
	}
}

func TestClientLogUnexpectedExitAndSafeCrashDetails(t *testing.T) {
	dir := t.TempDir()
	l := newClientLog(dir)
	if err := l.setSaving(true); err != nil {
		t.Fatal(err)
	}
	l.beginSession()
	// Simulate a process that never reached its graceful shutdown callback.
	fresh := newClientLog(dir)
	fresh.beginSession()
	n := 0
	for _, e := range fresh.snapshot(0).Entries {
		if e.Message == "Previous session ended unexpectedly" {
			n++
		}
	}
	if n != 1 {
		t.Fatal("missing unexpected exit", n)
	}
	fresh.beginSession()
	fresh.crash("客户端", []byte("secret-panic user@example.com\nD:/Users/private/ps5transfer.go:123 +0x1234\n"))
	data, err := fresh.export()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "ps5transfer.go:123") {
		t.Fatal("missing crash location")
	}
	for _, secret := range []string{"secret-panic", "user@example.com", "Users/private", "0x1234"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("unsafe crash detail", secret)
		}
	}
	fresh.endSession()
}

func TestClientLogRequestsAndModuleOutputExcludePrivateData(t *testing.T) {
	private := "auth-token-123 user@example.com 192.168.1.6 C:/Users/private/save.dat"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502); _, _ = io.WriteString(w, private) }))
	defer server.Close()
	l := newClientLog(t.TempDir())
	for _, provider := range []string{"SaveNexus(CN)", "GarlicSaves"} {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/jobs/auth-token-123/result?key=secret", strings.NewReader(private))
		req.Header.Set("Authorization", "Bearer auth-token-123")
		res, err := l.request(provider, server.Client(), req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	l.failure("decrypt", "解密", errors.New(private))
	w := &moduleLogWriter{logs: l, identity: "test.module · 1.0.0", stream: "stderr"}
	_, _ = w.Write([]byte("RuntimeError: " + private))
	w.finish()
	data, _ := l.export()
	for _, secret := range []string{"auth-token-123", "user@example.com", "192.168.1.6", "C:/Users/", "?key=", "Bearer", server.URL} {
		if strings.Contains(string(data), secret) {
			t.Fatal("leaked private detail", secret)
		}
	}
	for _, expected := range []string{"HTTP 502", "SaveNexus(CN)", "GarlicSaves", "RuntimeError", "Module output counters"} {
		if !strings.Contains(string(data), expected) {
			t.Fatal("missing useful diagnostic", expected)
		}
	}
	if logReason(context.Canceled) != "已取消" || logReason(context.DeadlineExceeded) != "请求超时" {
		t.Fatal("wrong error class")
	}
	kept := logDetail(errors.New("找不到原始镜像，请刷新存档库"))
	if !strings.Contains(kept, "请刷新存档库") {
		t.Fatal("dropped useful error", kept)
	}
	redacted := logDetail(errors.New("读取失败 " + private))
	for _, secret := range []string{"auth-token-123", "user@example.com", "192.168.1.6", "C:/Users/"} {
		if strings.Contains(redacted, secret) {
			t.Fatal("detail leaked", redacted)
		}
	}
	if !strings.Contains(redacted, "读取失败") {
		t.Fatal("dropped safe wording", redacted)
	}
}

func TestClientLogsConcurrentToggleAndExport(t *testing.T) {
	l := newClientLog(t.TempDir())
	var wg sync.WaitGroup
	for worker := 0; worker < 5; worker++ {
		wg.Go(func() {
			for i := 0; i < 70; i++ {
				l.info("decrypt", "Concurrent operation")
				_, _ = l.export()
			}
		})
	}
	wg.Go(func() {
		for i := 0; i < 12; i++ {
			if err := l.setSaving(i%2 == 0); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()
	data, err := l.export()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var entry ClientLogEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal("corrupt export", err)
		}
	}
}
