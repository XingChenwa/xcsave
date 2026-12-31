package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"xcsave/modulehub"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	wasisys "github.com/tetratelabs/wazero/sys"
)

// Portable modules run as WASI commands using the host's supported engine.
// Command modules get fresh memory for each request. Framed modules retain a
// bounded guest for the session. No sockets or native process API is exposed.
type portableModule struct {
	mu            sync.Mutex
	runtime       wazero.Runtime
	compiled      wazero.CompiledModule
	releaseCache  func()
	config        wazero.ModuleConfig
	roots         []*os.Root
	ctx           context.Context
	stream        bool
	web           bool
	webClose      func()
	webGate       chan struct{}
	worker        *portableStream
	closeOnce     sync.Once
	webCloseOnce  sync.Once
	lifecycle     sync.Mutex
	closed        bool
	guestFailure  error
	logWebFailure func(string)
}

type portableStream struct {
	input   *io.PipeWriter
	output  *io.PipeReader
	done    chan error
	waiting atomic.Bool
	idle    chan struct{}
}

// WASI readv/writev can contain empty vectors; they must never wait on a pipe.
type portableSessionInput struct {
	io.Reader
	waiting *atomic.Bool
	idle    chan struct{}
}

func (r portableSessionInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.waiting.Store(true)
	select {
	case r.idle <- struct{}{}:
	default:
	}
	defer r.waiting.Store(false)
	return r.Reader.Read(p)
}

type portablePipeWriter struct{ io.Writer }

func (w portablePipeWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return w.Writer.Write(p)
}

type cappedModuleOutput struct {
	bytes.Buffer
	limit int
}

func (w *cappedModuleOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.Len() {
		return 0, errors.New("WASM 模块输出超过限制")
	}
	return w.Buffer.Write(p)
}

func noModuleLinks(root string) error {
	return filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("WASM 工作目录不能包含符号链接")
		}
		return nil
	})
}

func newPortableModule(ctx context.Context, pkg externalModulePackage, workspace RawWorkspaceManifest, prefs ModulePreferences) (*portableModule, error) {
	if err := noModuleLinks(pkg.Dir); err != nil {
		return nil, err
	}
	name, err := resolveExternalModulePath(pkg.Dir, pkg.Manifest.Entry.Command)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	code, err := io.ReadAll(io.LimitReader(f, (32<<20)+1))
	if err != nil || len(code) > 32<<20 || len(code) < 8 || !bytes.Equal(code[:8], []byte{0, 97, 115, 109, 1, 0, 0, 0}) {
		return nil, fmt.Errorf("入口必须是 32 MiB 以内的 WASI 模块")
	}
	stream := pkg.Manifest.Entry.Transport == modulehub.PortableStreamTransport
	pages := uint32(2048)
	if stream {
		pages = 4096
	}
	configRuntime := wazero.NewRuntimeConfig()
	// iOS executes only the app's signed, bundled WASI packages, without JIT.
	if runtime.GOOS == "ios" {
		configRuntime = wazero.NewRuntimeConfigInterpreter()
	}
	cache, releaseCache := portableCodeCache.acquire(accountDataDir(), code, pages)
	r := wazero.NewRuntimeWithConfig(ctx, configRuntime.WithCompilationCache(cache.cache).WithMemoryLimitPages(pages).WithCloseOnContextDone(true))
	keep := false
	defer func() {
		if !keep {
			_ = r.Close(context.Background())
			releaseCache()
		}
	}()
	if _, err = wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		return nil, err
	}
	if err = registerPortableByteOps(ctx, r); err != nil {
		return nil, err
	}
	compiled, err := cache.compile(ctx, r, code)
	if err != nil {
		return nil, fmt.Errorf("无法编译 WASM 模块：%w", err)
	}
	data := filepath.Join(accountDataDir(), "module-data", pkg.Manifest.ID)
	if err = os.MkdirAll(data, 0700); err != nil {
		return nil, err
	}
	if err = noModuleLinks(data); err != nil {
		return nil, err
	}
	var roots []*os.Root
	defer func() {
		if !keep {
			for _, root := range roots {
				_ = root.Close()
			}
		}
	}()
	fs := wazero.NewFSConfig()
	for _, mount := range []struct {
		dir, path string
		readOnly  bool
	}{{pkg.Dir, "/module", true}, {data, "/data", false}} {
		root, e := os.OpenRoot(mount.dir)
		if e != nil {
			return nil, e
		}
		roots = append(roots, root)
		fs = mountPortableRoot(fs, root, mount.path, mount.readOnly)
	}
	config := wazero.NewModuleConfig().WithName("").WithArgs(pkg.Manifest.Entry.Command).
		WithRandSource(rand.Reader).
		WithEnv("XCSAVE_MODULE_ID", pkg.Manifest.ID).WithEnv("XCSAVE_MODULE_VERSION", pkg.Manifest.Version).
		WithEnv("XCSAVE_MODULE_DIR", "/module").WithEnv("XCSAVE_MODULE_DATA_DIR", "/data").
		WithEnv("XCSAVE_MODULE_CONFIG", prefs.Config).WithEnv("XCSAVE_HOST_VERSION", betaVersion).
		WithEnv("XCSAVE_MODULE_TRANSPORT", pkg.Manifest.Entry.Transport).
		WithEnv("XCSAVE_HOST_OS", runtime.GOOS).WithEnv("XCSAVE_HOST_ARCH", runtime.GOARCH).
		WithSysWalltime().WithSysNanotime().WithSysNanosleep()
	if workspace.ID != "" {
		if workspace.WorkspaceDir == "" {
			return nil, fmt.Errorf("工作区路径为空")
		}
		if err = noModuleLinks(workspace.WorkspaceDir); err != nil {
			return nil, err
		}
		root, e := os.OpenRoot(workspace.WorkspaceDir)
		if e != nil {
			return nil, e
		}
		roots = append(roots, root)
		fs = mountPortableRoot(fs, root, "/workspace", false)
		config = config.WithEnv("XCSAVE_WORKSPACE_ID", workspace.ID).WithEnv("XCSAVE_WORKSPACE_PATH", "/workspace")
	}
	keep = true
	return &portableModule{runtime: r, compiled: compiled, releaseCache: releaseCache, config: config.WithFSConfig(fs), roots: roots, ctx: ctx, stream: stream, web: pkg.Manifest.Entry.WebRoot != "", webGate: make(chan struct{}, 1)}, nil
}

func (p *portableModule) close() {
	p.webCloseOnce.Do(func() {
		if p.webClose != nil {
			p.webClose()
		}
	})
	p.closeGuest()
}

// Keep the browser endpoint available after a guest failure so the active
// request and later retries can receive a useful error. Explicit stop closes
// both the endpoint and the guest through close().
func (p *portableModule) closeGuest() {
	p.closeOnce.Do(func() {
		p.lifecycle.Lock()
		p.closed = true
		worker := p.worker
		p.lifecycle.Unlock()
		if worker != nil {
			_ = worker.input.Close()
			_ = worker.output.Close()
		}
		_ = p.runtime.Close(context.Background())
		if p.releaseCache != nil {
			p.releaseCache()
		}
		for _, root := range p.roots {
			_ = root.Close()
		}
	})
}

func (p *portableModule) startStream() error {
	p.lifecycle.Lock()
	defer p.lifecycle.Unlock()
	if p.closed {
		return fmt.Errorf("WASM 会话已关闭")
	}
	in, write := io.Pipe()
	read, out := io.Pipe()
	p.worker = &portableStream{input: write, output: read, done: make(chan error, 1), idle: make(chan struct{}, 1)}
	worker := p.worker
	go func() {
		log := &portableDiagnosticOutput{}
		m, err := p.runtime.InstantiateModule(p.ctx, p.compiled, p.config.WithStdin(portableSessionInput{Reader: in, waiting: &worker.waiting, idle: worker.idle}).WithStdout(portablePipeWriter{out}).WithStderr(log))
		if m != nil {
			_ = m.Close(context.Background())
		}
		if exit, ok := err.(*wasisys.ExitError); ok && exit.ExitCode() == 0 {
			err = nil
		}
		if err == nil {
			err = io.EOF
		}
		err = p.rememberFailure(portableGuestFailure(err, log))
		_ = in.CloseWithError(err)
		_ = out.CloseWithError(err)
		worker.done <- err
	}()
	return nil
}

func (p *portableModule) streamRequest(ctx context.Context, input []byte) ([]byte, error) {
	if p.worker == nil {
		if err := p.startStream(); err != nil {
			return nil, err
		}
	}
	worker := p.worker
	type result struct {
		data []byte
		err  error
	}
	reply := make(chan result, 1)
	go func() {
		var prefix [4]byte
		binary.LittleEndian.PutUint32(prefix[:], uint32(len(input)))
		if _, err := worker.input.Write(prefix[:]); err != nil {
			reply <- result{err: err}
			return
		}
		if _, err := worker.input.Write(input); err != nil {
			reply <- result{err: err}
			return
		}
		if _, err := io.ReadFull(worker.output, prefix[:]); err != nil {
			reply <- result{err: err}
			return
		}
		size := binary.LittleEndian.Uint32(prefix[:])
		limit := uint32(5 << 20)
		if p.web {
			limit = 48 << 20
		}
		if size == 0 || size > limit {
			reply <- result{err: fmt.Errorf("WASM 响应帧超过限制")}
			return
		}
		data := make([]byte, size)
		_, err := io.ReadFull(worker.output, data)
		reply <- result{data, err}
	}()
	select {
	case value := <-reply:
		if value.err != nil {
			err := p.rememberFailure(value.err)
			p.closeGuest()
			return nil, err
		}
		// A guest must return to reading its next frame. This prevents a
		// background busy loop from escaping the per-request execution limit.
		idle := time.NewTimer(time.Second)
		defer idle.Stop()
		for !worker.waiting.Load() {
			select {
			case <-worker.idle:
			case <-ctx.Done():
				p.closeGuest()
				return nil, ctx.Err()
			case <-idle.C:
				p.closeGuest()
				return nil, fmt.Errorf("WASM 模块未返回等待请求状态")
			case err := <-worker.done:
				p.closeGuest()
				return nil, err
			}
		}
		return value.data, value.err
	case err := <-worker.done:
		p.closeGuest()
		return nil, err
	case <-ctx.Done():
		p.closeGuest()
		return nil, ctx.Err()
	}
}

func (p *portableModule) request(req *http.Request) (*http.Response, error) {
	if err := p.failure(); err != nil {
		return nil, err
	}
	if p.web {
		select {
		case p.webGate <- struct{}{}:
			defer func() { <-p.webGate }()
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	} else {
		p.mu.Lock()
		defer p.mu.Unlock()
	}
	timeout := 30 * time.Second
	if p.stream {
		timeout = 60 * time.Second
		if p.worker == nil {
			timeout = 90 * time.Second
		}
	}
	if p.web {
		timeout = 120 * time.Second
	}
	ctx, cancel := context.WithTimeout(req.Context(), timeout)
	defer cancel()
	var body json.RawMessage
	var bodyBase64 string
	requestLimit := int64(1 << 20)
	if p.web {
		requestLimit = 8 << 20
	}
	if req.Body != nil {
		b, err := io.ReadAll(io.LimitReader(req.Body, requestLimit+1))
		if err != nil {
			return nil, err
		}
		if int64(len(b)) > requestLimit {
			return nil, fmt.Errorf("WASM 请求超过大小限制")
		}
		kind, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
		if len(b) > 0 && p.web && kind != "application/json" {
			bodyBase64 = base64.StdEncoding.EncodeToString(b)
		} else {
			body = b
		}
	}
	input, err := json.Marshal(struct {
		Method      string          `json:"method"`
		Path        string          `json:"path"`
		Query       string          `json:"query"`
		Body        json.RawMessage `json:"body,omitempty"`
		BodyBase64  string          `json:"bodyBase64,omitempty"`
		ContentType string          `json:"contentType,omitempty"`
	}{req.Method, req.URL.Path, req.URL.RawQuery, body, bodyBase64, req.Header.Get("Content-Type")})
	if err != nil {
		return nil, err
	}
	frameLimit := int64((1 << 20) + 4096)
	if p.web {
		frameLimit = 12 << 20
	}
	if int64(len(input)) > frameLimit {
		return nil, fmt.Errorf("WASM 请求封装超过限制")
	}
	if p.stream {
		output, err := p.streamRequest(ctx, input)
		if err != nil {
			return nil, err
		}
		if err = ctx.Err(); err != nil {
			p.closeGuest()
			return nil, err
		}
		response, err := decodePortableWebResponse(output, p.web)
		if err != nil {
			p.closeGuest()
		}
		return response, err
	}
	out := &cappedModuleOutput{limit: 5 << 20}
	log := &portableDiagnosticOutput{}
	m, err := p.runtime.InstantiateModule(ctx, p.compiled, p.config.WithStdin(bytes.NewReader(input)).WithStdout(out).WithStderr(log))
	if m != nil {
		_ = m.Close(context.Background())
	}
	if err != nil {
		var exit *wasisys.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 0 {
			return nil, portableGuestFailure(err, log)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return decodePortableResponse(out.Bytes())
}

func decodePortableResponse(output []byte) (*http.Response, error) {
	return decodePortableWebResponse(output, false)
}

func decodePortableWebResponse(output []byte, web bool) (*http.Response, error) {
	var response struct {
		Status      int             `json:"status"`
		Body        json.RawMessage `json:"body"`
		BodyBase64  *string         `json:"bodyBase64"`
		ContentType string          `json:"contentType"`
	}
	dec := json.NewDecoder(bytes.NewReader(output))
	if err := dec.Decode(&response); err != nil || response.Status < 200 || response.Status > 599 || (len(response.Body) == 0 && response.BodyBase64 == nil) || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("WASM 模块必须返回一个有效的 status/body JSON 对象")
	}
	if response.BodyBase64 != nil {
		if !web || len(response.Body) != 0 || len(*response.BodyBase64) > 44<<20 || !portableWebContentType(response.ContentType) {
			return nil, fmt.Errorf("无效的 WASM 网页二进制响应")
		}
		decoded, err := base64.StdEncoding.Strict().DecodeString(*response.BodyBase64)
		if err != nil || len(decoded) > 32<<20 {
			return nil, fmt.Errorf("WASM 网页响应超过限制或编码无效")
		}
		return &http.Response{StatusCode: response.Status, Header: http.Header{"Content-Type": []string{response.ContentType}}, Body: io.NopCloser(bytes.NewReader(decoded))}, nil
	}
	limit := 4 << 20
	if web {
		limit = 32 << 20
	}
	if len(response.Body) > limit {
		return nil, fmt.Errorf("WASM 业务响应超过限制")
	}
	return &http.Response{StatusCode: response.Status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(response.Body))}, nil
}

func moduleRoundTrip(run *externalModuleRun, client *http.Client, req *http.Request) (*http.Response, error) {
	if run.native != nil {
		return nativeModuleRoundTrip(run, req)
	}
	if run.portable != nil {
		return nil, fmt.Errorf("通用运行层已停用，请重新打开原生模块")
	}
	return client.Do(req)
}

// Caller holds the module operation lock, just like native process startup.
func (d *Desktop) launchPortableModule(pkg externalModulePackage, workspace RawWorkspaceManifest, prefs ModulePreferences) (ExternalModuleInfo, error) {
	ctx, cancel := context.WithCancel(context.Background())
	p, err := newPortableModule(ctx, pkg, workspace, prefs)
	if err != nil {
		cancel()
		return ExternalModuleInfo{}, err
	}
	session, token, err := newModuleUISession()
	if err != nil {
		cancel()
		p.close()
		return ExternalModuleInfo{}, err
	}
	p.config = p.config.WithEnv("XCSAVE_MODULE_TOKEN", token)
	p.logWebFailure = func(code string) {
		d.logs.failure("module", "网页模块请求失败", errors.New(code), "模块："+pkg.Manifest.ID)
	}
	run := &externalModuleRun{portable: p, ctx: ctx, url: "http://127.0.0.1", openURL: true, ui: pkg.Manifest.UI, name: pkg.Manifest.Name.display(), sessionID: session, token: token, workspaceID: workspace.ID, startedAt: time.Now(), done: make(chan struct{})}
	run.cancelOpen = func() { cancel(); p.close() }
	close(run.done)
	if p.web {
		run.url, err = p.startWeb(pkg, token, prefs)
	} else {
		var document modulehub.FormDocument
		document, err = requestModuleForm(run, nil)
		if err == nil {
			run.initialForm = &document
		}
	}
	if err != nil {
		run.cancelOpen()
		return ExternalModuleInfo{}, err
	}
	rt := d.externalRuntime()
	rt.mu.Lock()
	rt.running[pkg.Manifest.ID] = run
	delete(rt.lastErr, pkg.Manifest.ID)
	rt.mu.Unlock()
	if err = rt.openUI(modulePresentation(pkg.Manifest.ID, run)); err != nil {
		rt.mu.Lock()
		delete(rt.running, pkg.Manifest.ID)
		rt.mu.Unlock()
		run.cancelOpen()
		return ExternalModuleInfo{}, err
	}
	return d.externalModuleInfo(pkg), nil
}
