package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
	"xcsave/modulehub"
)

// Each browser session has its own loopback origin and a secret URL prefix.
// Only files under webRoot are served; /api requests enter the bounded WASI
// guest. The browser never receives the host bridge token or a filesystem path.
type portableWebAssets struct {
	Origin string   `json:"origin"`
	Prefix string   `json:"prefix"`
	Paths  []string `json:"paths"`
}

func portableWebContentType(value string) bool {
	kind, _, err := mime.ParseMediaType(value)
	if err != nil || strings.ContainsAny(value, "\r\n") {
		return false
	}
	switch kind {
	case "application/json", "application/octet-stream", "text/csv", "text/plain", "image/png", "image/jpeg", "image/webp":
		return true
	}
	return false
}

func (p *portableModule) startWeb(pkg externalModulePackage, token string, prefs ModulePreferences) (string, error) {
	dir, err := resolveExternalModulePath(pkg.Dir, pkg.Manifest.Entry.WebRoot)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			root.Close()
		}
	}()
	index, err := root.Open("index.html")
	if err != nil {
		return "", fmt.Errorf("网页模块缺少 index.html")
	}
	index.Close()
	remote := portableWebAssets{}
	allowed := map[string]bool{}
	online := true
	var settings map[string]any
	if strings.TrimSpace(prefs.Config) != "" {
		if json.Unmarshal([]byte(prefs.Config), &settings) != nil {
			online = false
		}
		if value, exists := settings["onlineImages"]; exists {
			online = online && value == true
		}
	}
	if pkg.Manifest.Entry.WebAssets != "" && online {
		file, e := resolveExternalModulePath(pkg.Dir, pkg.Manifest.Entry.WebAssets)
		if e != nil {
			return "", e
		}
		f, e := os.Open(file)
		if e != nil {
			return "", e
		}
		raw, e := io.ReadAll(io.LimitReader(f, (4<<20)+1))
		f.Close()
		if e != nil || len(raw) > 4<<20 || json.Unmarshal(raw, &remote) != nil {
			return "", fmt.Errorf("网页资源目录无效")
		}
		u, e := url.Parse(remote.Origin)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.Port() != "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) != nil || strings.EqualFold(u.Hostname(), "localhost") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
			return "", fmt.Errorf("网页在线资源需要 HTTPS 公共域名 origin")
		}
		prefix := strings.Trim(remote.Prefix, "/")
		if _, e = modulehub.SafeMember(prefix); e != nil {
			return "", fmt.Errorf("网页在线资源前缀无效")
		}
		remote.Prefix = "/" + prefix + "/"
		for _, name := range remote.Paths {
			if _, e = modulehub.SafeMember(name); e != nil || !strings.HasSuffix(name, ".webp") {
				return "", fmt.Errorf("网页图片目录包含非法路径")
			}
			allowed[name] = true
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	origin := "http://" + listener.Addr().String()
	prefix := "/" + token + "/"
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != listener.Addr().String() || !strings.HasPrefix(r.URL.Path, prefix) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin) {
			http.NotFound(w, r)
			return
		}
		member := strings.TrimPrefix(r.URL.Path, prefix)
		if member == "" {
			member = "index.html"
		}
		if _, e := modulehub.SafeMember(member); e != nil || strings.Contains(member, "\\") {
			http.NotFound(w, r)
			return
		}
		csp := "default-src 'self'; script-src 'self' 'unsafe-inline' blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self' data: blob:; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-src 'none'"
		if remote.Origin != "" {
			csp = strings.Replace(csp, "img-src 'self' data: blob:", "img-src 'self' data: blob: "+remote.Origin, 1)
			csp = strings.Replace(csp, "connect-src 'self' data: blob:", "connect-src 'self' data: blob: "+remote.Origin, 1)
		}
		w.Header().Set("Content-Security-Policy", csp)
		if strings.HasPrefix(member, "api/") {
			if r.Method != "GET" && r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			request := r.Clone(r.Context())
			request.URL.Path = "/" + member
			request.Body = http.MaxBytesReader(w, r.Body, 8<<20)
			response, e := p.request(request)
			if e != nil {
				p.writeWebRequestError(w, e)
				return
			}
			defer response.Body.Close()
			w.Header().Set("Content-Type", response.Header.Get("Content-Type"))
			w.WriteHeader(response.StatusCode)
			io.Copy(w, response.Body)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		f, e := root.Open(member)
		if e != nil {
			name := strings.TrimPrefix(member, "gallery/")
			if strings.HasPrefix(member, "gallery/") && allowed[name] {
				http.Redirect(w, r, remote.Origin+remote.Prefix+name, http.StatusFound)
				return
			}
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		kind := mime.TypeByExtension(path.Ext(member))
		// Never depend on a user's Windows registry for executable web assets.
		switch path.Ext(member) {
		case ".css":
			kind = "text/css; charset=utf-8"
		case ".js", ".mjs":
			kind = "text/javascript; charset=utf-8"
		case ".html":
			kind = "text/html; charset=utf-8"
		case ".json", ".map":
			kind = "application/json"
		case ".svg":
			kind = "image/svg+xml"
		case ".wasm":
			kind = "application/wasm"
		}
		if kind == "" {
			kind = "application/octet-stream"
		}
		w.Header().Set("Content-Type", kind)
		http.ServeContent(w, r, info.Name(), time.Time{}, f)
	})
	p.webClose = func() { server.Close(); root.Close() }
	keep = true
	go func() { _ = server.Serve(listener) }()
	return origin + prefix, nil
}

func (p *portableModule) writeWebRequestError(w http.ResponseWriter, err error) {
	status, code := http.StatusBadGateway, "module_request_failed"
	message := "模块请求失败，请停止模块后重新打开；若仍失败，请导出客户端日志。"
	p.lifecycle.Lock()
	closed := p.closed
	p.lifecycle.Unlock()
	var failure *portableFailure
	if errors.As(err, &failure) {
		status, code, message = http.StatusServiceUnavailable, failure.code, failure.Error()
	} else if errors.Is(err, context.DeadlineExceeded) {
		status, code = http.StatusGatewayTimeout, "module_timeout"
		message = "模块读取超时，请停止模块后重新打开，并更新客户端后重试。"
	} else if closed {
		status, code = http.StatusServiceUnavailable, "module_stopped"
		message = "模块运行已中断，请停止模块后重新打开。"
	}
	if p.logWebFailure != nil {
		// Never include the session URL, query, save bytes or guest stderr.
		p.logWebFailure(code)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message, "code": code})
}
