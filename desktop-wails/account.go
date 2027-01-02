package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
)

const (
	hubBaseURL               = modulehub.ServiceOrigin
	accountRequestTimeout    = 15 * time.Second
	accountMaxResponseBytes  = 64 << 10
	accountDefaultPollSecond = 3
)

var (
	accountTokenPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	accountUserIDPattern   = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	accountDeviceIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
	accountSitePattern     = regexp.MustCompile(`^/auth/browser/[A-Za-z0-9_-]{43}$`)
)

var (
	errAccountSession = errors.New("account_session_invalid")
	errAccountBanned  = errors.New("account_banned")
)

// AccountUser is the public profile for an email or OAuth app account. The
// app retains only the session token in secure storage, never a password.
type AccountUser struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Avatar string `json:"avatar,omitempty"`
}

// AccountStatus is what the frontend needs to render the login gate, topbar
// chip and account page. The bearer token never crosses the Wails boundary.
type AccountStatus struct {
	SignedIn    bool         `json:"signedIn"`
	User        *AccountUser `json:"user,omitempty"`
	Permissions []string     `json:"permissions"`
	Error       string       `json:"error,omitempty"`
	Waiting     bool         `json:"waiting"`
}

type AccountLoginStart struct {
	BrowserOpened bool   `json:"browserOpened"`
	BrowserURL    string `json:"browserUrl"`
	CompleteURL   string `json:"completeUrl,omitempty"`
	LoginID       string `json:"loginId"`
	Interval      int    `json:"interval"`
	ExpiresAt     int64  `json:"expiresAt"`
}

type AccountLoginPoll struct {
	Status  string        `json:"status"`
	Message string        `json:"message,omitempty"`
	Account AccountStatus `json:"account"`
}

type accountSessionFile struct {
	Token       string      `json:"token"`
	User        AccountUser `json:"user"`
	Permissions []string    `json:"permissions"`
}

type accountPending struct {
	BrowserOpened bool
	receiver      *loginReceiver
	LoginID       string
	PollToken     string
	BrowserURL    string
	CompleteURL   string
	ExpiresAt     int64
	Interval      int
}

type accountClient struct {
	loginMu     sync.Mutex
	mu          sync.Mutex
	httpClient  *http.Client
	baseURL     string
	dataDir     string
	openBrowser func(string) error
	version     string

	deviceID    string
	token       string
	user        *AccountUser
	permissions []string
	pending     *accountPending
	lastError   string
}

func newAccountClient() *accountClient {
	client := &accountClient{
		httpClient:  &http.Client{Transport: modulehub.ServiceTransport(nil), Timeout: accountRequestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		baseURL:     hubBaseURL,
		dataDir:     accountDataDir(),
		openBrowser: func(target string) error { return application.Get().Browser.OpenURL(target) },
		version:     betaVersion,
	}
	client.load()
	return client
}

func (c *accountClient) sessionPath() string {
	return filepath.Join(c.dataDir, "account-hub-v1.json")
}

func (c *accountClient) devicePath() string {
	return filepath.Join(c.dataDir, "device-id")
}

func (c *accountClient) load() {
	if err := os.MkdirAll(c.dataDir, 0o700); err != nil && c.lastError == "" {
		c.lastError = "无法创建账号数据目录"
	}
	c.loadDeviceID()
	raw, err := os.ReadFile(c.sessionPath())
	if err != nil {
		return
	}
	raw, err = unprotectAccountSecret(raw)
	if err != nil {
		c.lastError = "本地登录状态无法读取，请重新登录"
		return
	}
	var saved accountSessionFile
	if err := json.Unmarshal(raw, &saved); err != nil || !accountTokenPattern.MatchString(saved.Token) {
		c.lastError = "本地登录状态无效，请重新登录"
		return
	}
	user, err := validateAccountUser(&saved.User)
	if err != nil {
		c.lastError = "本地账号资料无效，请重新登录"
		return
	}
	c.token = saved.Token
	c.user = &user
	c.permissions = normalizePermissions(saved.Permissions)
}

func (c *accountClient) loadDeviceID() {
	if raw, err := os.ReadFile(c.devicePath()); err == nil {
		value := strings.TrimSpace(string(raw))
		if accountDeviceIDPattern.MatchString(value) {
			c.deviceID = value
			return
		}
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		c.lastError = "无法生成设备标识"
		return
	}
	c.deviceID = hex.EncodeToString(random)
	_ = os.WriteFile(c.devicePath(), []byte(c.deviceID), 0o600)
}

func (c *accountClient) statusLocked() AccountStatus {
	now := time.Now().Unix()
	if c.pending != nil && c.pending.ExpiresAt <= now {
		c.pending = nil
	}
	status := AccountStatus{
		SignedIn:    c.token != "" && c.user != nil,
		Permissions: append([]string{}, c.permissions...),
		Error:       c.lastError,
		Waiting:     c.pending != nil,
	}
	if status.Permissions == nil {
		status.Permissions = []string{}
	}
	if c.user != nil {
		user := *c.user
		status.User = &user
	}
	return status
}

func (c *accountClient) accountStatus() AccountStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusLocked()
}

func (c *accountClient) endpoint(path string) (string, error) {
	base, err := url.Parse(c.baseURL)
	if err != nil || base.Host == "" {
		return "", fmt.Errorf("账号服务地址无效")
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && (base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1")) {
		return "", fmt.Errorf("账号服务地址必须使用 HTTPS")
	}
	return modulehub.APIBase(c.baseURL) + path, nil
}

func (c *accountClient) request(ctx context.Context, method, path string, body any, auth string) ([]byte, int, error) {
	endpoint, err := c.endpoint(path)
	if err != nil {
		return nil, 0, err
	}
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "xcsaveps5/"+c.version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		var network *modulehub.ServiceNetworkError
		if errors.As(err, &network) {
			return nil, 0, network
		}
		return nil, 0, fmt.Errorf("无法连接账号中心，请检查网络后重试")
	}
	defer resp.Body.Close()
	limit := accountMaxResponseBytes
	if path == "/inbox" {
		limit = 4 << 20
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit+1)))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("账号中心响应读取失败，请稍后重试")
	}
	if len(data) > limit {
		return nil, resp.StatusCode, fmt.Errorf("账号中心响应过大")
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return data, resp.StatusCode, errAccountSession
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound && strings.HasPrefix(path, "/auth/") {
			return data, resp.StatusCode, fmt.Errorf("服务器尚未启用此登录方式，请联系管理员更新账号服务")
		}
		var failure struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &failure)
		message := strings.TrimSpace(failure.Error)
		if message == "" {
			message = strings.TrimSpace(failure.Message)
		}
		if message == "" {
			message = fmt.Sprintf("账号中心返回错误（HTTP %d）", resp.StatusCode)
		}
		if strings.Contains(message, "封禁") {
			return data, resp.StatusCode, errAccountBanned
		}
		return data, resp.StatusCode, errors.New(message)
	}
	return data, resp.StatusCode, nil
}

func decodeAccountJSON(data []byte, target any) error {
	if len(data) == 0 {
		return fmt.Errorf("账号中心返回了空响应")
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("账号中心返回了无效数据")
	}
	return nil
}

func validateAccountUser(input *AccountUser) (AccountUser, error) {
	if input == nil {
		return AccountUser{}, fmt.Errorf("账号资料为空")
	}
	if !accountUserIDPattern.MatchString(input.ID) {
		return AccountUser{}, fmt.Errorf("账号 ID 无效")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len([]rune(name)) > 200 {
		return AccountUser{}, fmt.Errorf("账号昵称无效")
	}
	email := strings.TrimSpace(input.Email)
	if len(email) > 254 {
		return AccountUser{}, fmt.Errorf("账号邮箱无效")
	}
	avatar := strings.TrimSpace(input.Avatar)
	if avatar != "" {
		parsed, err := url.Parse(avatar)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || len(avatar) > 512 {
			avatar = ""
		}
	}
	return AccountUser{ID: input.ID, Name: name, Email: email, Avatar: avatar}, nil
}

func normalizePermissions(raw []string) []string {
	allowed := map[string]bool{
		"experimental_progress": true,
		"experimental_import":   true,
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, value := range raw {
		if !allowed[value] || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func accountErrorMessage(err error) string {
	if errors.Is(err, errAccountSession) {
		return "登录已过期，请重新登录"
	}
	if errors.Is(err, errAccountBanned) {
		return "账号已被封禁"
	}
	return err.Error()
}

func (c *accountClient) saveSessionLocked() error {
	if c.token == "" || c.user == nil {
		return fmt.Errorf("没有可保存的登录状态")
	}
	if err := os.MkdirAll(c.dataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(accountSessionFile{
		Token:       c.token,
		User:        *c.user,
		Permissions: append([]string{}, c.permissions...),
	})
	if err != nil {
		return err
	}
	sealed, err := protectAccountSecret(raw)
	if err != nil {
		return err
	}
	return os.WriteFile(c.sessionPath(), sealed, 0o600)
}

func (c *accountClient) clearSessionLocked() {
	c.token = ""
	c.user = nil
	c.permissions = []string{}
	c.pending = nil
	_ = os.Remove(c.sessionPath())
}

func (c *accountClient) setAuthFailure(err error) {
	switch {
	case errors.Is(err, errAccountBanned):
		c.mu.Lock()
		c.clearSessionLocked()
		c.lastError = "账号已被封禁"
		c.mu.Unlock()
	case errors.Is(err, errAccountSession):
		c.mu.Lock()
		c.clearSessionLocked()
		c.lastError = "登录已过期，请重新登录"
		c.mu.Unlock()
	}
}

func (c *accountClient) fetchProfile(ctx context.Context, token string) (AccountUser, []string, error) {
	data, _, err := c.request(ctx, http.MethodGet, "/auth/me", nil, token)
	if err != nil {
		return AccountUser{}, nil, err
	}
	var response struct {
		User        *AccountUser `json:"user"`
		Permissions []string     `json:"permissions"`
	}
	if err := decodeAccountJSON(data, &response); err != nil {
		return AccountUser{}, nil, err
	}
	user, err := validateAccountUser(response.User)
	if err != nil {
		return AccountUser{}, nil, err
	}
	return user, normalizePermissions(response.Permissions), nil
}

func pendingAccountLoginInfo(p *accountPending) AccountLoginStart {
	return AccountLoginStart{BrowserURL: p.BrowserURL, CompleteURL: p.CompleteURL, LoginID: p.LoginID, Interval: p.Interval, ExpiresAt: p.ExpiresAt, BrowserOpened: p.BrowserOpened}
}

func (c *accountClient) startLogin(ctx context.Context) (AccountLoginStart, error) {
	if !c.loginMu.TryLock() {
		return AccountLoginStart{}, fmt.Errorf("正在获取登录链接，请稍候")
	}
	defer c.loginMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, accountRequestTimeout)
	defer cancel()
	c.mu.Lock()
	if c.pending != nil && c.pending.ExpiresAt > time.Now().Unix() {
		info := pendingAccountLoginInfo(c.pending)
		c.mu.Unlock()
		return info, nil
	}
	expired := c.pending
	c.pending = nil
	deviceID := c.deviceID
	c.mu.Unlock()
	if expired != nil && expired.receiver != nil {
		expired.receiver.close()
	}
	if deviceID == "" {
		return AccountLoginStart{}, fmt.Errorf("设备标识无效，无法开始登录")
	}
	receiver, err := newLoginReceiver()
	if err != nil {
		return AccountLoginStart{}, fmt.Errorf("无法在本机接收登录结果，请检查本机网络设置")
	}
	started := false
	defer func() {
		if !started {
			receiver.close()
		}
	}()
	// Ask for a sign-in link on the website; the API still handles the login.
	data, _, err := c.request(ctx, http.MethodPost, "/auth/start", map[string]any{"deviceId": deviceID, "loopbackPort": receiver.port, "website": true}, "")
	if err != nil {
		var network *modulehub.ServiceNetworkError
		if errors.As(err, &network) {
			return AccountLoginStart{}, network
		}
		return AccountLoginStart{}, errors.New(accountErrorMessage(err))
	}
	var raw struct {
		LoginID     string `json:"loginId"`
		PollToken   string `json:"pollToken"`
		BrowserURL  string `json:"browserUrl"`
		CompleteURL string `json:"completeUrl"`
		ExpiresAt   int64  `json:"expiresAt"`
		Interval    int    `json:"interval"`
	}
	if err := decodeAccountJSON(data, &raw); err != nil {
		return AccountLoginStart{}, err
	}
	complete := validCompleteURL(c.baseURL, raw.CompleteURL)
	node2Auth := strings.HasPrefix(raw.BrowserURL, modulehub.Node2Origin+modulehub.Node2APIPath+"/auth/browser/")
	if !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(raw.LoginID) ||
		!accountTokenPattern.MatchString(raw.PollToken) ||
		!validBrowserURL(c.baseURL, raw.BrowserURL) ||
		complete == "" ||
		(node2Auth && complete != modulehub.Node2Origin+modulehub.Node2APIPath+"/auth/complete") ||
		raw.ExpiresAt <= time.Now().Unix() {
		return AccountLoginStart{}, fmt.Errorf("登录链接无效，请稍后重试")
	}
	interval := raw.Interval
	if interval < 1 || interval > 60 {
		interval = accountDefaultPollSecond
	}
	receiver.serve(raw.LoginID, c.baseURL, complete)
	pending := &accountPending{
		receiver:    receiver,
		LoginID:     raw.LoginID,
		PollToken:   raw.PollToken,
		BrowserURL:  raw.BrowserURL,
		CompleteURL: complete,
		ExpiresAt:   raw.ExpiresAt,
		Interval:    interval,
	}
	c.mu.Lock()
	c.pending = pending
	c.lastError = ""
	open := c.openBrowser
	c.mu.Unlock()

	if open == nil {
		open = func(target string) error { return application.Get().Browser.OpenURL(target) }
	}
	// Keep the pending session and loopback receiver available even when the
	// operating system cannot launch a browser. The user can copy BrowserURL.
	started = true
	opened := tryAuthBrowser(open, raw.BrowserURL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending != pending {
		return AccountLoginStart{}, fmt.Errorf("登录已取消")
	}
	pending.BrowserOpened = opened
	return pendingAccountLoginInfo(pending), nil

}

// The sign-in link must sit under the sign-in address of this account service,
// either on the original website or on node 2's /v3 authorization namespace.
func validBrowserURL(base, candidate string) bool {
	site, err := url.Parse(modulehub.SignInBase(base))
	if err != nil || site.Host == "" {
		return false
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.RawPath != "" {
		return false
	}
	if parsed.Scheme == "https" && parsed.Host == modulehub.Node2Host {
		path, ok := strings.CutPrefix(parsed.Path, modulehub.Node2APIPath)
		return ok && accountSitePattern.MatchString(path)
	}
	if parsed.Scheme != site.Scheme || parsed.Host != site.Host {
		return false
	}
	path, ok := strings.CutPrefix(parsed.Path, site.Path)
	return ok && accountSitePattern.MatchString(path)
}

// The browser is returned to a fixed first-party completion page after the
// local proof is received: the website page for node 1, or node 2's
// self-contained /v3 page when the authorization started through node 2.
func validCompleteURL(base, candidate string) string {
	site, err := url.Parse(modulehub.SignInBase(base))
	if err != nil || site.Host == "" {
		return ""
	}
	if candidate == "" {
		return modulehub.SignInBase(base) + "/auth/complete"
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.RawPath != "" {
		return ""
	}
	node2 := modulehub.Node2Origin + modulehub.Node2APIPath + "/auth/complete"
	if parsed.Scheme == "https" && parsed.String() == node2 {
		return node2
	}
	if parsed.Scheme == site.Scheme && parsed.Host == site.Host && parsed.Path == site.Path+"/auth/complete" {
		return parsed.String()
	}
	return ""
}

func (c *accountClient) pollLogin(ctx context.Context) (AccountLoginPoll, error) {
	c.mu.Lock()
	pending := c.pending
	c.mu.Unlock()
	if pending == nil {
		return AccountLoginPoll{}, fmt.Errorf("没有进行中的登录")
	}
	defer func() {
		c.mu.Lock()
		done := c.pending != pending
		c.mu.Unlock()
		if done {
			pending.receiver.close()
		}
	}()
	data, _, err := c.request(ctx, http.MethodPost, "/auth/poll/"+pending.LoginID, map[string]string{"proof": pending.receiver.value()}, pending.PollToken)
	if err != nil {
		if errors.Is(err, errAccountSession) {
			c.mu.Lock()
			if c.pending == pending {
				c.pending = nil
				c.lastError = "登录已取消或过期，请重新登录"
			}
			status := c.statusLocked()
			c.mu.Unlock()
			return AccountLoginPoll{Status: "error", Message: status.Error, Account: status}, nil
		}
		return AccountLoginPoll{}, err
	}
	var response struct {
		Status  string       `json:"status"`
		Message string       `json:"message"`
		Token   string       `json:"token"`
		User    *AccountUser `json:"user"`
	}
	if err := decodeAccountJSON(data, &response); err != nil {
		return AccountLoginPoll{}, err
	}
	switch response.Status {
	case "pending":
		c.mu.Lock()
		if c.pending != pending {
			c.mu.Unlock()
			return AccountLoginPoll{}, fmt.Errorf("登录已取消")
		}
		status := c.statusLocked()
		c.mu.Unlock()
		return AccountLoginPoll{Status: "pending", Account: status}, nil
	case "error":
		message := strings.TrimSpace(response.Message)
		if message == "" {
			message = "授权未完成，请重新登录"
		}
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = message
		}
		status := c.statusLocked()
		c.mu.Unlock()
		return AccountLoginPoll{Status: "error", Message: message, Account: status}, nil
	case "complete":
		if !accountTokenPattern.MatchString(response.Token) {
			return AccountLoginPoll{}, fmt.Errorf("登录会话无效，请重新登录")
		}
		user, err := validateAccountUser(response.User)
		if err != nil {
			return AccountLoginPoll{}, err
		}
		permissions := []string{}
		if profile, perms, profileErr := c.fetchProfile(ctx, response.Token); profileErr == nil {
			user, permissions = profile, perms
		} else if errors.Is(profileErr, errAccountSession) || errors.Is(profileErr, errAccountBanned) {
			c.mu.Lock()
			if c.pending == pending {
				c.pending = nil
			}
			c.mu.Unlock()
			c.setAuthFailure(profileErr)
			status := c.accountStatus()
			return AccountLoginPoll{Status: "error", Message: status.Error, Account: status}, nil
		}
		c.mu.Lock()
		if c.pending != pending {
			c.mu.Unlock()
			return AccountLoginPoll{}, fmt.Errorf("登录已取消")
		}
		c.pending = nil
		c.token = response.Token
		c.user = &user
		c.permissions = permissions
		c.lastError = ""
		if err := c.saveSessionLocked(); err != nil {
			c.clearSessionLocked()
			c.lastError = "无法保存登录状态，请重试"
			status := c.statusLocked()
			c.mu.Unlock()
			return AccountLoginPoll{Status: "error", Message: c.lastError, Account: status}, nil
		}
		status := c.statusLocked()
		c.mu.Unlock()
		return AccountLoginPoll{Status: "complete", Account: status}, nil
	default:
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = "登录服务返回了未知状态"
		}
		status := c.statusLocked()
		c.mu.Unlock()
		return AccountLoginPoll{Status: "error", Message: "登录服务返回了未知状态", Account: status}, nil
	}
}

func (c *accountClient) cancelLogin(ctx context.Context) AccountStatus {
	c.mu.Lock()
	pending := c.pending
	c.pending = nil
	c.lastError = ""
	status := c.statusLocked()
	c.mu.Unlock()
	if pending != nil {
		pending.receiver.close()
		_, _, _ = c.request(ctx, http.MethodDelete, "/auth/poll/"+pending.LoginID, nil, pending.PollToken)
	}
	return status
}

func (c *accountClient) refreshAccount(ctx context.Context) AccountStatus {
	c.mu.Lock()
	token := c.token
	c.mu.Unlock()
	if token == "" {
		return c.accountStatus()
	}
	user, permissions, err := c.fetchProfile(ctx, token)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != token {
		return c.statusLocked()
	}
	if err != nil {
		if errors.Is(err, errAccountSession) || errors.Is(err, errAccountBanned) {
			c.clearSessionLocked()
		}
		c.lastError = accountErrorMessage(err)
		return c.statusLocked()
	}
	c.user = &user
	c.permissions = permissions
	c.lastError = ""
	_ = c.saveSessionLocked()
	return c.statusLocked()
}

func (c *accountClient) logout(ctx context.Context) AccountStatus {
	c.mu.Lock()
	token := c.token
	c.mu.Unlock()
	if token != "" {
		_, _, _ = c.request(ctx, http.MethodPost, "/auth/logout", nil, token)
	}
	c.mu.Lock()
	c.clearSessionLocked()
	c.lastError = ""
	status := c.statusLocked()
	c.mu.Unlock()
	return status
}

/* ---------- Wails service methods ---------- */

func (d *Desktop) AccountStatus() AccountStatus {
	return d.account.accountStatus()
}

func (d *Desktop) AccountLoginStart() (AccountLoginStart, error) {
	if isMobileHost() {
		return AccountLoginStart{}, fmt.Errorf("手机版请使用邮箱登录或注册")
	}
	return d.account.startLogin(context.Background())
}

func (d *Desktop) AccountLoginPoll() (AccountLoginPoll, error) {
	result, err := d.account.pollLogin(context.Background())
	if err == nil && result.Status == "complete" && result.Account.SignedIn {
		showDesktopWindow()
	}
	return result, err
}

func (d *Desktop) AccountLoginCancel() AccountStatus {
	return d.account.cancelLogin(context.Background())
}

func (d *Desktop) AccountLogout() AccountStatus {
	return d.account.logout(context.Background())
}

func (d *Desktop) AccountRefresh() AccountStatus {
	return d.account.refreshAccount(context.Background())
}

// Ignore late 401 responses for a session that has since changed.
func (d *Desktop) expireAuthorization(auth string) {
	c := d.account
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.token == "" || auth != "Bearer "+c.token {
		c.mu.Unlock()
		return
	}
	c.clearSessionLocked()
	c.lastError = "登录已过期，请重新登录"
	c.mu.Unlock()
	if app := application.Get(); app != nil {
		app.Event.Emit("account:expired")
	}
}

// Only native host services can access the session credential.
func (d *Desktop) accountAuthorization() string {
	if d.account == nil {
		return ""
	}
	d.account.mu.Lock()
	defer d.account.mu.Unlock()
	if d.account.token == "" {
		return ""
	}
	return "Bearer " + d.account.token
}

func (d *Desktop) OpenAvatarSettings() error {
	return application.Get().Browser.OpenURL("https://account.uuze.cn/user-center/profile")
}
