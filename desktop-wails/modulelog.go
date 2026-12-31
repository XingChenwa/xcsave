package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

var moduleLogToken = regexp.MustCompile("^[a-zA-Z0-9._+-]{1,100}$")

func moduleLogIdentity(id, version string) string {
	if !moduleLogToken.MatchString(id) {
		id = "module"
	}
	if !moduleLogToken.MatchString(version) {
		version = "unknown"
	}
	return id + " · " + version
}

// Output from third-party processes is untrusted and may include save contents
// or keys. Record known exception names and aggregate counts only. Keep the
// child pipes drained, without collecting raw streams on disk or in memory.
type moduleLogWriter struct {
	mu               sync.Mutex
	logs             *clientLog
	identity, stream string
	bytes            int64
	seen             map[string]bool
}

func (w *moduleLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bytes += int64(len(p))
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	for _, name := range []string{"ModuleNotFoundError", "ImportError", "SyntaxError", "TypeError", "ReferenceError", "ValueError", "PermissionError", "FileNotFoundError", "RuntimeError", "panic:"} {
		if !w.seen[name] && bytes.Contains(p, []byte(name)) {
			w.seen[name] = true
			w.logs.add("error", "module", "模块输出异常", w.identity+" · "+w.stream+" · "+strings.TrimSuffix(name, ":"))
		}
	}
	return len(p), nil
}
func (w *moduleLogWriter) finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.bytes > 0 {
		w.logs.info("module", "模块输出统计", fmt.Sprintf("%s · %s · %d bytes", w.identity, w.stream, w.bytes))
	}
}

func (l *clientLog) moduleExited(identity string, err error, stopping bool) {
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	}
	level := "info"
	if err != nil && !stopping {
		level = "error"
	}
	l.add(level, "module", "模块进程已结束", fmt.Sprintf("%s · exit %d", identity, code))
}
