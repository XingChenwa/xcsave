package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"time"
)

type moonChunkTraceKey struct{}
type moonChunkFreshKey struct{}
type moonChunkHTTPKey struct{ cdn bool }

// A busy HTTP/2 connection can hide a stalled body stream. Track the individual
// request's body consumption as well as the final WroteRequest acknowledgement.
type moonChunkWatch struct {
	mu               sync.Mutex
	cancel           context.CancelCauseFunc
	ack, idle        time.Duration
	timer, heartbeat *time.Timer
	generation       uint64
	closed           bool
	phase, label     string
	read, total      int64
	trace            *httptrace.ClientTrace
	logs             *clientLog
}

func moonChunkLabel(path string, cdn bool) string {
	index, _, _ := strings.Cut(strings.TrimPrefix(path, moonJobs+"/uploads/chunk/"), "?")
	number, _ := strconv.Atoi(index)
	route := "原站"
	if cdn {
		route = "CDN"
	}
	return fmt.Sprintf("分片 %d · %s", number+1, route)
}

func newMoonChunkWatch(cancel context.CancelCauseFunc, ack time.Duration, label string, total int, logs *clientLog) *moonChunkWatch {
	w := &moonChunkWatch{cancel: cancel, ack: ack, idle: min(30*time.Second, ack), label: label, total: int64(total), logs: logs}
	w.trace = &httptrace.ClientTrace{
		GotConn:      func(httptrace.GotConnInfo) { w.advance("发送", w.idle, 0) },
		WroteHeaders: func() { w.advance("发送", w.idle, 0) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				w.advance("等待确认", w.ack, 0)
			}
		},
	}
	return w
}

func (w *moonChunkWatch) logLocked() {
	if w.logs != nil {
		w.logs.info("service", "SaveNexus(CN) · 分片传输状态", fmt.Sprintf("%s · %s · 传输层已读取 %d/%d KiB", w.label, w.phase, (w.read+1023)/1024, (w.total+1023)/1024))
	}
}

func (w *moonChunkWatch) beat() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.logLocked()
	w.heartbeat = time.AfterFunc(10*time.Second, w.beat)
}

func (w *moonChunkWatch) dispatch() {
	w.advance("连接", 2*moonConnectBudget+5*time.Second, 0)
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed && w.logs != nil && w.heartbeat == nil {
		w.heartbeat = time.AfterFunc(10*time.Second, w.beat)
	}
}

func (w *moonChunkWatch) advance(phase string, budget time.Duration, read int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	changed := w.phase != phase
	w.phase = phase
	w.read = min(w.total, w.read+int64(read))
	w.generation++
	generation := w.generation
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(budget, func() {
		w.mu.Lock()
		if w.closed || w.generation != generation {
			w.mu.Unlock()
			return
		}
		w.closed = true
		if w.heartbeat != nil {
			w.heartbeat.Stop()
		}
		w.mu.Unlock()
		w.cancel(fmt.Errorf("分片%s无进展超时：%w", phase, context.DeadlineExceeded))
	})
	if changed {
		w.logLocked()
	}
}

func (w *moonChunkWatch) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
	}
	if w.heartbeat != nil {
		w.heartbeat.Stop()
	}
}

func moonChunkRequestContext(ctx context.Context) context.Context {
	if watch, ok := ctx.Value(moonChunkTraceKey{}).(*moonChunkWatch); ok {
		watch.dispatch()
		return httptrace.WithClientTrace(ctx, watch.trace)
	}
	return ctx
}

type moonChunkBody struct {
	io.ReadCloser
	watch *moonChunkWatch
}

func (b moonChunkBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.watch.advance("发送", b.watch.idle, n)
	}
	return n, err
}

func moonWatchChunkBody(r *http.Request) {
	watch, ok := r.Context().Value(moonChunkTraceKey{}).(*moonChunkWatch)
	if !ok || r.Body == nil {
		return
	}
	r.Body = moonChunkBody{ReadCloser: r.Body, watch: watch}
	if getBody := r.GetBody; getBody != nil {
		r.GetBody = func() (io.ReadCloser, error) {
			body, err := getBody()
			if err != nil {
				return nil, err
			}
			return moonChunkBody{ReadCloser: body, watch: watch}, nil
		}
	}
}
