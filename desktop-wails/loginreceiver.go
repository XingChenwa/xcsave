package main

import (
	"net"
	"net/http"
	"sync"
	"time"

	"xcsave/modulehub"
)

// Only the browser on this machine can deliver the single-use proof. The
// separate poll secret stays in the Go client for the entire login.
type loginReceiver struct {
	listener net.Listener
	port     int
	timer    *time.Timer
	mu       sync.Mutex
	proof    string
}

func newLoginReceiver() (*loginReceiver, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &loginReceiver{listener: l, port: l.Addr().(*net.TCPAddr).Port}
	r.timer = time.AfterFunc(5*time.Minute, func() { _ = l.Close() })
	return r, nil
}
func (r *loginReceiver) close() {
	if r == nil {
		return
	}
	r.timer.Stop()
	_ = r.listener.Close()
}
func (r *loginReceiver) value() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.proof
}
func (r *loginReceiver) serve(id, base, complete string) {
	if complete == "" {
		complete = modulehub.SignInBase(base) + "/auth/complete"
	}
	local := r.listener.Addr().String()
	s := &http.Server{ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	s.SetKeepAlivesEnabled(false)
	s.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		proof := req.URL.Query().Get("proof")
		if req.Method != "GET" || req.Host != local || req.URL.Path != "/xcsave/"+id || !accountTokenPattern.MatchString(proof) {
			http.NotFound(w, req)
			return
		}
		r.mu.Lock()
		if r.proof != "" {
			r.mu.Unlock()
			w.WriteHeader(http.StatusGone)
			return
		}
		r.proof = proof
		r.mu.Unlock()
		http.Redirect(w, req, complete, http.StatusSeeOther)
		r.close()
	})
	go func() { _ = s.Serve(r.listener) }()
}
