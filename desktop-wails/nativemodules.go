package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Native handlers execute inside the compiled mobile host. Requests retain
// their existing validated document shape, without sockets or a WASI VM.
type nativeResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
	err    error
}

func (w *nativeResponse) Header() http.Header { return w.header }
func (w *nativeResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *nativeResponse) Write(data []byte) (int, error) {
	if len(data) > (4<<20)-w.body.Len() {
		w.err = fmt.Errorf("原生模块响应超过 4 MiB")
		return 0, w.err
	}
	w.WriteHeader(http.StatusOK)
	return w.body.Write(data)
}
func nativeModuleRoundTrip(run *externalModuleRun, request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	if err := run.ctx.Err(); err != nil {
		return nil, fmt.Errorf("原生模块会话已结束")
	}
	writer := &nativeResponse{header: make(http.Header)}
	run.native.ServeHTTP(writer, request)
	if writer.err != nil {
		return nil, writer.err
	}
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	if err := run.ctx.Err(); err != nil {
		return nil, fmt.Errorf("原生模块会话已结束")
	}
	if writer.status == 0 {
		writer.status = http.StatusOK
	}
	return &http.Response{StatusCode: writer.status, Header: writer.header, Body: io.NopCloser(bytes.NewReader(writer.body.Bytes()))}, nil
}

// The caller owns the same operation lock used for process-backed modules.
func (d *Desktop) launchNativeModule(pkg externalModulePackage, workspace RawWorkspaceManifest, prefs ModulePreferences) (ExternalModuleInfo, error) {
	sessionID, token, err := newModuleUISession()
	if err != nil {
		return ExternalModuleInfo{}, err
	}
	handler, err := newNativeModuleHandler(pkg, workspace, prefs, token)
	if err != nil {
		return ExternalModuleInfo{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &externalModuleRun{native: handler, ctx: ctx, cancelOpen: cancel, url: "http://127.0.0.1", openURL: true,
		ui: pkg.Manifest.UI, name: pkg.Manifest.Name.display(), sessionID: sessionID, token: token,
		workspaceID: workspace.ID, startedAt: time.Now(), done: make(chan struct{})}
	close(run.done)
	document, err := requestModuleForm(run, nil)
	if err != nil {
		cancel()
		return ExternalModuleInfo{}, err
	}
	run.initialForm = &document
	rt := d.externalRuntime()
	rt.mu.Lock()
	rt.running[pkg.Manifest.ID] = run
	delete(rt.lastErr, pkg.Manifest.ID)
	rt.mu.Unlock()
	if err = rt.openUI(modulePresentation(pkg.Manifest.ID, run)); err != nil {
		rt.mu.Lock()
		delete(rt.running, pkg.Manifest.ID)
		rt.mu.Unlock()
		cancel()
		return ExternalModuleInfo{}, err
	}
	return d.externalModuleInfo(pkg), nil
}
