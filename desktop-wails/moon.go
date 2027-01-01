package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const moonOrigin = "https://notgot.xyz"

var moonCode = regexp.MustCompile("^[A-Z0-9]{5}-[A-Z0-9]{5}$")

type moonAccount struct {
	Token, Name string
	RenewAt     int64
	ExpiresAt   int64
	Remember    bool
}
type moonService struct {
	logs            *clientLog
	mu              sync.Mutex
	base, dir       string
	http            *http.Client
	cdn             *moonCDN
	account         moonAccount
	pending         *garlicPending
	next            int64
	pendingRemember bool
	lastError       string
}

func newMoonService(dir string) *moonService {
	m := &moonService{base: moonOrigin, dir: dir, http: newMoonHTTPClient(), cdn: newMoonCDN()}
	if b, e := os.ReadFile(m.file()); e == nil {
		if data, e := unprotectAccountSecret(b); e == nil {
			var a moonAccount
			if json.Unmarshal(data, &a) == nil && validMoonSecret(a.Token) && a.Remember && a.ExpiresAt > time.Now().Unix() && a.ExpiresAt <= time.Now().Add(7*24*time.Hour).Unix() {
				m.account = a
			} else {
				m.lastError = moonExpiredMessage
				_ = os.Remove(m.file())
			}
		}
	}
	return m
}
func (m *moonService) file() string { return filepath.Join(m.dir, "moon-session.dat") }
func (m *moonService) persist() error {
	if !m.account.Remember {
		if err := os.Remove(m.file()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, e := json.Marshal(m.account)
	if e != nil {
		return e
	}
	sealed, e := protectAccountSecret(b)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(m.dir, 0700); e != nil {
		return e
	}
	tmp := m.file() + "." + saveKey() + ".tmp"
	defer os.Remove(tmp)
	if e = writeExclusive(tmp, sealed); e != nil {
		return e
	}
	return os.Rename(tmp, m.file())
}
func validMoonSecret(s string) bool {
	if len(s) < 8 || len(s) > 4096 {
		return false
	}
	for _, b := range s {
		if b < 33 || b > 126 {
			return false
		}
	}
	return true
}
func (m *moonService) status() GarlicStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lockedStatus()
}
func (m *moonService) lockedStatus() GarlicStatus {
	if m.pending != nil && time.Now().Unix() >= m.pending.ExpiresAt {
		m.pending = nil
	}
	if m.account.Token != "" && m.account.ExpiresAt > 0 && time.Now().Unix() >= m.account.ExpiresAt {
		m.expireLocked()
	}
	return GarlicStatus{Provider: "moon", SignedIn: m.account.Token != "", Username: m.account.Name, Waiting: m.pending != nil, Error: m.lastError, Remembered: m.account.Remember, ExpiresAt: m.account.ExpiresAt}
}

const moonExpiredMessage = "SaveNexus(CN) 授权已到期或被撤销，请在设置中重新连接 SaveNexus(CN)"

func (m *moonService) expireLocked() {
	m.account = moonAccount{}
	m.lastError = moonExpiredMessage
	_ = os.Remove(m.file())
}

func moonAuthorizationFailed(path string, status int, data []byte) bool {
	if status == http.StatusUnauthorized {
		return true
	}
	var reply struct{ Error, Detail string }
	_ = json.Unmarshal(data, &reply)
	code := strings.ToLower(reply.Error)
	if code == "" {
		code = strings.ToLower(reply.Detail)
	}
	return code == "authorize_device" || code == "invalid_token" || code == "token_expired" || code == "token_revoked" || (path == "/renew" && code == "expired")
}
func (m *moonService) auth(ctx context.Context, path string, payload any, token string, out any) error {
	method := "POST"
	var body io.Reader
	if payload == nil {
		method = "GET"
	} else {
		b, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, m.base+path, body)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, e := m.logs.request("SaveNexus(CN)", m.http, req)
	if e != nil {
		return errors.New("SaveNexus(CN) 连接失败，请检查网络")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		if token != "" && moonAuthorizationFailed(path, res.StatusCode, data) {
			return errGarlicSignedOut
		}
		return fmt.Errorf("SaveNexus(CN) 请求失败（HTTP %d）", res.StatusCode)
	}
	if out != nil && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out) != nil {
		return errors.New("SaveNexus(CN) 授权响应无效")
	}
	return nil
}
func (m *moonService) start(ctx context.Context, c *garlicClient, remember bool) (GarlicAuthStart, error) {
	m.mu.Lock()
	if m.pending != nil && m.pending.ExpiresAt > time.Now().Unix() {
		info := pendingAuthInfo(m.pending)
		m.mu.Unlock()
		return info, nil
	}
	m.mu.Unlock()
	var f struct {
		Code     string `json:"user_code"`
		Private  string `json:"device_code"`
		Timeout  int    `json:"expires_in"`
		Interval int
	}
	platform := runtime.GOOS
	switch platform {
	case "windows":
		platform = "Windows"
	case "darwin":
		platform = "macOS"
	}
	if e := m.auth(ctx, "/device/start", map[string]any{"app": "xcsaveps5", "device": "xcsave " + betaVersion + " · " + platform + " PS5 存档服务", "remember": remember}, "", &f); e != nil {
		return GarlicAuthStart{}, e
	}
	if !moonCode.MatchString(f.Code) || !validMoonSecret(f.Private) || f.Timeout <= 0 {
		return GarlicAuthStart{}, errors.New("SaveNexus(CN) 授权码无效")
	}
	url := moonOrigin + "/device#user_code=" + f.Code
	m.mu.Lock()
	now := time.Now().Unix()
	m.pending = &garlicPending{VerificationURL: url, UserCode: f.Code, DeviceCode: f.Private, ExpiresAt: now + int64(min(f.Timeout, 600)), Interval: min(600, max(3, f.Interval))}
	m.pendingRemember = remember
	m.lastError = ""
	m.next = now + int64(m.pending.Interval)
	info := pendingAuthInfo(m.pending)
	m.mu.Unlock()
	info.BrowserOpened = tryAuthBrowser(c.openBrowser, url)
	if !info.BrowserOpened {
		m.logs.add("warn", "app", "SaveNexus(CN) · authorization.browser.unconfirmed", "Manual authorization link is available")
	}
	return info, nil
}

type moonToken struct {
	State, Token string
	Username     string `json:"username"`
	Interval     int
	Expires      int `json:"expires_in"`
}

func (m *moonService) poll(ctx context.Context) (GarlicAuthPoll, error) {
	m.mu.Lock()
	p := m.pending
	status := m.lockedStatus()
	if !status.Waiting {
		m.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: "授权已过期或取消", Account: status}, nil
	}
	pending := GarlicAuthPoll{Status: "pending", Interval: p.Interval, Account: status}
	if time.Now().Unix() < m.next {
		m.mu.Unlock()
		return pending, nil
	}
	m.next = time.Now().Unix() + int64(p.Interval)
	m.mu.Unlock()
	var t moonToken
	e := m.auth(ctx, "/device/token", map[string]string{"device_code": p.DeviceCode}, "", &t)
	m.mu.Lock()
	defer m.mu.Unlock()
	if p != m.pending {
		return GarlicAuthPoll{Status: "error", Message: "已取消", Account: m.lockedStatus()}, nil
	}
	if e != nil {
		return GarlicAuthPoll{}, e
	}
	if t.State == "pending" || t.State == "slow_down" {
		if t.State == "slow_down" {
			p.Interval += 3
		}
		p.Interval = min(600, max(p.Interval, t.Interval))
		m.next = time.Now().Unix() + int64(p.Interval)
		pending.Interval = p.Interval
		return pending, nil
	}
	m.pending = nil
	if t.State != "approved" || !validMoonSecret(t.Token) {
		return GarlicAuthPoll{Status: "error", Message: "授权已被拒绝或已过期", Account: m.lockedStatus()}, nil
	}
	name := t.Username
	if name == "" {
		// Older servers omit the username. A temporary profile outage must
		// not discard the grant after its one-time code has been consumed.
		var me struct{ User any }
		e = m.auth(ctx, "/me", nil, t.Token, &me)
		if errors.Is(e, errGarlicSignedOut) {
			return GarlicAuthPoll{}, errors.New(moonExpiredMessage)
		}
		if e == nil {
			name, _ = me.User.(string)
			if v, ok := me.User.(map[string]any); ok {
				name, _ = v["username"].(string)
				if name == "" {
					name, _ = v["login"].(string)
				}
			}
		}
	}
	if name == "" {
		name = "SaveNexus(CN) 用户"
	}
	m.account = moonAccount{Token: t.Token, Name: sanitizeGarlicUsername(name), Remember: m.pendingRemember}
	m.lastError = ""
	m.installDeadline(t.Expires)
	if e = m.persist(); e != nil {
		m.account = moonAccount{}
		return GarlicAuthPoll{}, errors.New("无法保存 SaveNexus(CN) 授权")
	}
	return GarlicAuthPoll{Status: "authorized", Account: m.lockedStatus()}, nil
}
func (m *moonService) installDeadline(ttl int) {
	if ttl <= 0 {
		ttl = 3600
	}
	ttl = min(ttl, 7*24*3600)
	m.account.ExpiresAt = time.Now().Unix() + int64(ttl)
	m.account.RenewAt = renewMoonAt(ttl)
	// Remembered grants have a fixed server deadline; rotating them early
	// would replace a seven-day grant with a short session.
	if m.account.Remember && ttl > 3600 {
		m.account.RenewAt = m.account.ExpiresAt
	}
}
func renewMoonAt(ttl int) int64 {
	if ttl <= 0 {
		ttl = 3600
	}
	return time.Now().Unix() + int64(min(2400, max(1, ttl*2/3)))
}
func (m *moonService) clear(logout bool) GarlicStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pending = nil
	if logout {
		m.account = moonAccount{}
		m.lastError = ""
		_ = os.Remove(m.file())
	}
	return m.lockedStatus()
}
func (m *moonService) logout() GarlicStatus {
	m.mu.Lock()
	token := m.account.Token
	m.mu.Unlock()
	if token != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = m.auth(ctx, "/logout", struct{}{}, token, nil)
	}
	return m.clear(true)
}
func (m *moonService) token(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lockedStatus()
	if m.account.Token == "" {
		if m.lastError != "" {
			return "", errors.New(m.lastError)
		}
		return "", errors.New("请先连接 SaveNexus(CN)")
	}
	if m.account.RenewAt > 0 && time.Now().Unix() >= m.account.RenewAt {
		var t moonToken
		e := m.auth(ctx, "/renew", struct{}{}, m.account.Token, &t)
		if errors.Is(e, errGarlicSignedOut) {
			m.expireLocked()
			return "", errors.New(moonExpiredMessage)
		}
		if e != nil {
			return "", e
		}
		if !validMoonSecret(t.Token) {
			return "", errors.New("SaveNexus(CN) 续期响应无效")
		}
		m.account.Token = t.Token
		m.installDeadline(t.Expires)
		if e = m.persist(); e != nil {
			return "", e
		}
	}
	return m.account.Token, nil
}

func (d *Desktop) SelectSaveProvider(provider string) (GarlicStatus, error) {
	if provider != "garlic" && provider != "moon" {
		return GarlicStatus{}, errors.New("服务无效")
	}
	c := d.garlic
	c.providerMu.Lock()
	defer c.providerMu.Unlock()
	d.ps5pair.mu.Lock()
	defer d.ps5pair.mu.Unlock()
	t := d.ps5transfer
	t.mu.Lock()
	defer t.mu.Unlock()
	if d.ps5pair.run != nil || t.run != nil || t.uploadRun != nil || c.status().Waiting {
		return c.status(), errors.New("请先结束授权、配对或传输任务")
	}
	if e := os.MkdirAll(c.dataDir, 0700); e != nil {
		return c.status(), e
	}
	if e := os.WriteFile(filepath.Join(c.dataDir, "save-provider"), []byte(provider), 0600); e != nil {
		return c.status(), e
	}
	t.uploadPreview = nil
	c.moonEnabled.Store(provider == "moon")
	return c.status(), nil
}
