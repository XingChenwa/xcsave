package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServiceQueueMetadataAndUnknownFields(t *testing.T) {
	var state map[string]any
	_ = json.Unmarshal([]byte(`{"job_id":"sample","operation":"encrypt","status":"queued","queue_position":2,"queue_total":9,"job_token":"do-not-expose","worker_key":"secret"}`), &state)
	job := parseServiceJob(state)
	if job.QueuePosition == nil || *job.QueuePosition != 2 || !strings.Contains(serviceJobMessage(job), "共 9") {
		t.Fatal(job)
	}
	raw, _ := json.Marshal(job)
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "do-not-expose") {
		t.Fatal("credentials exposed")
	}
	missing := parseServiceJob(map[string]any{"status": "queued"})
	if missing.QueuePosition != nil || missing.QueueTotal != nil || serviceJobMessage(missing) != "存档任务正在排队" {
		t.Fatal(missing)
	}
	if serviceCount(map[string]any{"n": -1.0}, "n") != nil || serviceCount(map[string]any{"n": 1.5}, "n") != nil {
		t.Fatal("invalid counts accepted")
	}
}
func TestSaveServiceStatsBothProvidersWithoutCredentials(t *testing.T) {
	for _, moon := range []bool{false, true} {
		t.Run(map[bool]string{false: "garlic", true: "moon"}[moon], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Worker-Key") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("public stats received credentials")
				}
				want := "/api/v1/stats"
				if moon {
					want = "/slot/api/v1/stats"
				}
				if r.URL.Path != want {
					t.Error(r.URL.Path)
				}
				if moon {
					w.Write([]byte(`{"queued":0,"running":1,"workers_online":1,"paid_queued":2}`))
				} else {
					w.Write([]byte(`{"queued":3,"workers_online":7,"stats":{"spm":4.5,"save_submissions_per_min":8.5},"weekly_jobs":100}`))
				}
			}))
			defer server.Close()
			c := &garlicClient{baseURL: server.URL, workerKey: "private-test-credential", moon: &moonService{base: server.URL}}
			c.moonEnabled.Store(moon)
			result, err := (&Desktop{garlic: c}).SaveServiceStats()
			if err != nil || result.Queued == nil {
				t.Fatal(result, err)
			}
			if moon {
				if result.SavesPerMinute != nil || result.PriorityQueued == nil {
					t.Fatal(result)
				}
			} else if result.SavesPerMinute == nil || *result.SavesPerMinute != 4.5 {
				t.Fatal(result)
			}
		})
	}
}
func TestSaveServiceJobListUsesSelectedProvider(t *testing.T) {
	for _, moon := range []bool{false, true} {
		t.Run(map[bool]string{false: "garlic", true: "moon"}[moon], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := "/api/v1/jobs"
				if moon {
					want = "/slot/api/v1/jobs"
				}
				if r.URL.Path != want {
					t.Error(r.URL.Path)
				}
				w.Write([]byte(`{"jobs":[{"job_id":"sample","operation":"decrypt","status":"done","job_token":"private"}]}`))
			}))
			defer server.Close()
			c := &garlicClient{baseURL: server.URL, httpClient: server.Client(), workerKey: strings.Repeat("a", 32), installationID: "test-installation"}
			c.moon = &moonService{base: server.URL, http: server.Client(), account: moonAccount{Token: strings.Repeat("a", 32)}}
			c.moonEnabled.Store(moon)
			rows, err := (&Desktop{garlic: c}).SaveServiceJobs()
			if err != nil || len(rows) != 1 || rows[0].Status != "done" {
				t.Fatal(rows, err)
			}
		})
	}
}

func TestSaveServiceResultRequiresCompletedFileTask(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if strings.HasSuffix(r.URL.Path, "/result") {
			t.Error("downloaded unfinished task")
		}
		w.Write([]byte(`{"job_id":"sample","operation":"decrypt","status":"queued"}`))
	}))
	defer server.Close()
	c := &garlicClient{baseURL: server.URL, httpClient: server.Client(), workerKey: strings.Repeat("a", 32), installationID: "sample-installation"}
	d := &Desktop{garlic: c}
	if _, err := d.DownloadSaveServiceResult("../other"); err == nil || requests != 0 {
		t.Fatal("unsafe task id accepted")
	}
	if _, err := d.DownloadSaveServiceResult("sample"); err == nil || requests != 1 {
		t.Fatal("unfinished result accepted", err, requests)
	}
}
func TestServicePollingReportsQueueAndRunning(t *testing.T) {
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		switch count {
		case 1:
			w.Write([]byte(`{"job_id":"sample","status":"queued","queue_position":2,"queue_total":5}`))
		case 2:
			w.Write([]byte(`{"job_id":"sample","status":"running"}`))
		default:
			w.Write([]byte(`{"job_id":"sample","status":"done"}`))
		}
	}))
	defer server.Close()
	c := &garlicClient{baseURL: server.URL, httpClient: server.Client(), workerKey: strings.Repeat("a", 32), installationID: "sample-installation"}
	var seen []SaveServiceJob
	err := c.waitGarlicFileJob(context.Background(), server.Client(), "sample", func(job SaveServiceJob) { seen = append(seen, job) })
	if err != nil || len(seen) != 3 || seen[0].QueuePosition == nil || *seen[0].QueuePosition != 2 || seen[1].Status != "running" || seen[2].Status != "done" {
		t.Fatal(seen, err)
	}
	if serviceProgressMessage(garlicFileJobProgress{Phase: "downloading"}) == serviceJobMessage(seen[0]) {
		t.Fatal("queue message survived result phase")
	}
}

func TestCNJobListFallsBackToCurrentAccountSession(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) }))
	defer server.Close()
	c := &garlicClient{moon: &moonService{base: server.URL, http: server.Client(), account: moonAccount{Token: strings.Repeat("a", 32), Name: "account-a"}}}
	c.moonEnabled.Store(true)
	c.rememberServiceJob(SaveServiceJob{ID: "sample", Operation: "decrypt", Status: "done"})
	rows, err := (&Desktop{garlic: c}).SaveServiceJobs()
	if err != nil || len(rows) != 1 || rows[0].Operation != "decrypt" {
		t.Fatal(rows, err)
	}
	c.moon.mu.Lock()
	c.moon.account.Name = "account-b"
	c.moon.mu.Unlock()
	rows, err = (&Desktop{garlic: c}).SaveServiceJobs()
	if err != nil || len(rows) != 0 {
		t.Fatal("another account saw job history", rows, err)
	}
}
