package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMoonResultRetriesTruncatedOriginWithoutNewJob(t *testing.T) {
	for _, alwaysFail := range []bool{false, true} {
		t.Run(fmt.Sprint(alwaysFail), func(t *testing.T) {
			var gets atomic.Int32
			m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != moonJobs+"/job/result" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(400)
					return
				}
				count := gets.Add(1)
				w.Header().Set("Content-Length", "8")
				if alwaysFail || count == 1 {
					io.WriteString(w, "bad")
					return
				}
				io.WriteString(w, "complete")
			}, func(w http.ResponseWriter, r *http.Request) { t.Error("CDN should be disabled") })
			m.cdn.download = false
			path := filepath.Join(t.TempDir(), "result.zip")
			err := m.fetch(context.Background(), "job", path, nil)
			if alwaysFail {
				if err == nil || gets.Load() != int32(moonTransferAttempts) {
					t.Fatalf("err=%v requests=%d", err, gets.Load())
				}
				if _, err = os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("partial file was retained")
				}
			} else {
				data, readErr := os.ReadFile(path)
				if err != nil || readErr != nil || string(data) != "complete" || gets.Load() != 2 {
					t.Fatalf("err=%v read=%v data=%q requests=%d", err, readErr, data, gets.Load())
				}
			}
		})
	}
}

func TestMoonResultHonorsLongRetryAfterWithoutPollingAgain(t *testing.T) {
	var gets atomic.Int32
	m := moonCDNFixture(t, func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(202)
	}, func(w http.ResponseWriter, r *http.Request) { t.Error("CDN disabled") })
	m.cdn.download = false
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := m.fetch(ctx, "job", filepath.Join(t.TempDir(), "result.zip"), nil)
	if err == nil || !strings.Contains(err.Error(), "稍后重试") || gets.Load() != 1 {
		t.Fatalf("err=%v requests=%d", err, gets.Load())
	}
}

func TestGarlicResultRejectsIncompleteOrEmptyBeforePublishing(t *testing.T) {
	for _, size := range []int64{0, 8} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			c := &garlicClient{baseURL: "https://example.invalid", workerKey: "key", installationID: "installation"}
			client := &http.Client{Transport: moonCDNTransportFunc(func(r *http.Request) (*http.Response, error) {
				body := ""
				if size > 0 {
					body = "bad"
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), ContentLength: size, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			path := filepath.Join(t.TempDir(), "result.zip")
			_, err := c.downloadGarlicResult(context.Background(), client, "/result", path, nil)
			if err == nil {
				t.Fatal("incomplete response accepted")
			}
			if _, err = os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("incomplete result published")
			}
			entries, _ := os.ReadDir(filepath.Dir(path))
			if len(entries) != 0 {
				t.Fatal("temporary download retained")
			}
		})
	}
}
