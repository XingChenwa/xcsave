package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
)

func TestDiagnosticLogsAreEnglishQuietAndFiltered(t *testing.T) {
	l := newClientLog(t.TempDir())
	l.beginSession()
	l.info("app", "客户端界面已就绪")
	l.info("update", "开始检查软件更新")
	l.info("update", "当前已是最新版本")
	if len(l.snapshot(0).Entries) != 0 {
		t.Fatal("routine lifecycle or update noise retained")
	}
	l.add("error", "service", "SaveNexus(CN) · 上传分片", "HTTP 503 · elapsed_ms=124 · worker_key=private-secret user@example.com")
	l.add("warn", "app", "客户端异常", "Device code: secret-value")
	rows := l.snapshot(0).Entries
	if len(rows) != 2 || rows[0].Provider != "moon" || rows[0].Category != "save-service" || rows[0].HTTPStatus == nil || *rows[0].HTTPStatus != 503 || rows[0].DurationMs == nil || *rows[0].DurationMs != 124 {
		t.Fatal(rows)
	}
	all, _ := l.export()
	if strings.Contains(string(all), "secret-value") {
		t.Fatal("device code leaked")
	}
	data, err := l.exportFiltered(ClientLogFilter{Category: "save-service", Provider: "moon", Level: "error"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "private-secret") || strings.Contains(string(data), "user@example.com") || strings.Contains(string(data), "secret-value") {
		t.Fatal("private data leaked")
	}
	var row ClientLogEntry
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &row); err != nil || row.Source != "service" {
		t.Fatal(row, err)
	}
	for _, r := range row.Message + row.Detail {
		if unicode.Is(unicode.Han, r) {
			t.Fatal("Chinese log content persisted", row)
		}
	}
	if _, err := l.exportFiltered(ClientLogFilter{Category: "client", Provider: "moon"}); err == nil {
		t.Fatal("export ignored selected filter")
	}
}

func TestQuietLogSettingsStillNotifyView(t *testing.T) {
	l := newClientLog(t.TempDir())
	initial := l.snapshot(0)
	if initial == nil || len(initial.Entries) != 0 {
		t.Fatal(initial)
	}
	if err := l.setSaving(true); err != nil {
		t.Fatal(err)
	}
	enabled := l.snapshot(initial.Revision)
	if enabled == nil || !enabled.Saving || len(enabled.Entries) != 0 {
		t.Fatal("settings update relied on a noisy log entry", enabled)
	}
	if err := l.setSaving(false); err != nil {
		t.Fatal(err)
	}
	disabled := l.snapshot(enabled.Revision)
	if disabled == nil || disabled.Saving || len(disabled.Entries) != 0 {
		t.Fatal(disabled)
	}
}

func TestServiceFailureCategoryIncludesSanitizedReason(t *testing.T) {
	l := newClientLog(t.TempDir())
	c := &garlicClient{logs: l}
	c.moonEnabled.Store(true)
	c.logJobState(SaveServiceJob{ID: "private-job-id", Status: "failed", Error: "input_transfer_interrupted_retry_limit"}, 1500)
	data, err := l.exportFiltered(ClientLogFilter{Category: "save-service", Provider: "moon"})
	if err != nil || !strings.Contains(string(data), "input_transfer_interrupted_retry_limit") {
		t.Fatal("service export lost failure reason", string(data), err)
	}
	if strings.Contains(string(data), "private-job-id") {
		t.Fatal("service export leaked private task ID")
	}
}

func TestLogScopeValuesAreIndependentOfInterfaceTranslations(t *testing.T) {
	for raw, want := range map[string]string{"单个存档槽": "scope=slot", "单个游戏": "scope=game", "全部存档": "scope=all"} {
		if got := englishLogText(raw); got != want {
			t.Fatalf("scope changed with UI translation: %q != %q", got, want)
		}
	}
}
