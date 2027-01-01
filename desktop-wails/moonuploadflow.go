package main

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type moonUploadFlowKey struct{}

// Limits each upload separately. A congested upload drains its current requests
// before admitting another; it never cancels a chunk that is still progressing.
type moonUploadFlow struct {
	mu                     sync.Mutex
	active, limit, maximum int
	successes              int
	fresh                  bool
	changed                chan struct{}
	logs                   *clientLog
}

func newMoonUploadFlow(chunks int, logs *clientLog) *moonUploadFlow {
	maximum := max(1, min(chunks, 4))
	return &moonUploadFlow{limit: min(2, maximum), maximum: maximum, changed: make(chan struct{}), logs: logs}
}

func (f *moonUploadFlow) wakeLocked() {
	close(f.changed)
	f.changed = make(chan struct{})
}

func (f *moonUploadFlow) acquire(ctx context.Context) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f.mu.Lock()
		if f.active < f.limit {
			f.active++
			f.mu.Unlock()
			return func() {
				f.mu.Lock()
				f.active--
				f.wakeLocked()
				f.mu.Unlock()
			}, nil
		}
		changed := f.changed
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

func (f *moonUploadFlow) observe(status int, err error, elapsed time.Duration) {
	congested := moonRetryable(err) || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500
	success := err == nil && status >= 200 && status < 300
	if !congested && !success {
		return
	}
	f.mu.Lock()
	previous := f.limit
	if congested {
		f.fresh = true
		f.limit = max(1, f.limit/2)
		f.successes = 0
	} else if elapsed <= 15*time.Second {
		f.successes++
		if f.successes >= 8 {
			f.limit = min(f.maximum, f.limit+1)
			f.successes = 0
		}
	} else {
		// A slow but successful uplink should keep its current concurrency.
		f.successes = 0
	}
	current := f.limit
	if current != previous {
		f.wakeLocked()
	}
	f.mu.Unlock()
	if f.logs != nil && current != previous {
		level, reason := "info", "连续分片上传成功"
		if congested {
			level, reason = "warn", logReason(err)
			if err == nil {
				reason = fmt.Sprintf("HTTP %d", status)
			}
		}
		f.logs.add(level, "service", "SaveNexus(CN) · 调整上传并发", fmt.Sprintf("previous=%d current=%d reason=%s", previous, current, reason))
	}
}

func (f *moonUploadFlow) needsFreshConnection() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fresh
}
