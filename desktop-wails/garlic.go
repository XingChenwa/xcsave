package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	defaultGarlicBaseURL     = "https://garlicsaves.com"
	garlicRequestTimeout     = 30 * time.Second
	garlicFileRequestTimeout = 10 * time.Minute
	garlicResultIdleTimeout  = 2 * time.Minute
	garlicMaxResponse        = 4 << 20
)

var (
	garlicWorkerKeyPattern    = regexp.MustCompile(`^[\x21-\x7e]{16,512}$`)
	garlicInstallationPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	garlicUserCodePattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 -]{0,31}$`)
	errGarlicSignedOut        = errors.New("garlic_not_signed_in")
)

// GarlicStatus is the public personal-save-service state. The worker key stays
// in the Go process and is never serialized to the frontend.
type GarlicStatus struct {
	Provider   string `json:"provider"`
	SignedIn   bool   `json:"signedIn"`
	Username   string `json:"username"`
	Error      string `json:"error,omitempty"`
	Waiting    bool   `json:"waiting"`
	Remembered bool   `json:"remembered,omitempty"`
	ExpiresAt  int64  `json:"expiresAt,omitempty"`
}

type GarlicAuthStart struct {
	BrowserOpened   bool   `json:"browserOpened"`
	VerificationURL string `json:"verificationUrl"`
	UserCode        string `json:"userCode"`
	Interval        int    `json:"interval"`
	ExpiresAt       int64  `json:"expiresAt"`
}

type GarlicAuthPoll struct {
	Status   string       `json:"status"`
	Message  string       `json:"message,omitempty"`
	Interval int          `json:"interval"`
	Account  GarlicStatus `json:"account"`
}

type garlicCredentials struct {
	WorkerKey      string `json:"workerKey"`
	InstallationID string `json:"installationId"`
	Username       string `json:"username"`
	SavedAt        int64  `json:"savedAt"`
}

type garlicPending struct {
	VerificationURL, UserCode string
	DeviceCode                string
	Interval                  int
	ExpiresAt                 int64
}

type garlicClient struct {
	serviceJobsMu sync.Mutex
	serviceJobs   map[string][]SaveServiceJob
	logs          *clientLog
	moon          *moonService
	moonEnabled   atomic.Bool
	providerMu    sync.Mutex
	mu            sync.Mutex
	httpClient    *http.Client
	baseURL       string
	dataDir       string
	openBrowser   func(string) error
	version       string

	workerKey      string
	installationID string
	username       string
	pending        *garlicPending
	lastError      string
}

func newGarlicClient() *garlicClient {
	base := strings.TrimSpace(os.Getenv("XCSAVE_GARLIC_BASE_URL"))
	if base == "" {
		base = defaultGarlicBaseURL
	}
	client := &garlicClient{
		httpClient:  &http.Client{Timeout: garlicRequestTimeout},
		baseURL:     strings.TrimRight(base, "/"),
		dataDir:     accountDataDir(),
		openBrowser: func(target string) error { return application.Get().Browser.OpenURL(target) },
		version:     betaVersion,
	}
	client.moon = newMoonService(client.dataDir)
	selected, _ := os.ReadFile(filepath.Join(client.dataDir, "save-provider"))
	client.moonEnabled.Store(strings.TrimSpace(string(selected)) != "garlic")
	client.load()
	return client
}

func (c *garlicClient) credentialsPath() string {
	return filepath.Join(c.dataDir, "garlic.json")
}

func (c *garlicClient) load() {
	raw, err := os.ReadFile(c.credentialsPath())
	if err != nil {
		return
	}
	raw, err = unprotectAccountSecret(raw)
	if err != nil {
		c.lastError = "本地存档服务授权无法读取，请重新连接"
		return
	}
	var stored garlicCredentials
	if err := json.Unmarshal(raw, &stored); err != nil ||
		!garlicWorkerKeyPattern.MatchString(stored.WorkerKey) ||
		!garlicInstallationPattern.MatchString(stored.InstallationID) {
		c.lastError = "本地存档服务授权无效，请重新连接"
		return
	}
	c.workerKey = stored.WorkerKey
	c.installationID = stored.InstallationID
	c.username = stored.Username
}

func (c *garlicClient) statusLocked() GarlicStatus {
	now := time.Now().Unix()
	if c.pending != nil && c.pending.ExpiresAt <= now {
		c.pending = nil
	}
	return GarlicStatus{
		Provider: "garlic",
		SignedIn: c.workerKey != "" && c.installationID != "",
		Username: c.username,
		Error:    c.lastError,
		Waiting:  c.pending != nil,
	}
}

func (c *garlicClient) status() GarlicStatus {
	if c.moonEnabled.Load() {
		return c.moon.status()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusLocked()
}

func (c *garlicClient) credentials() (string, string, bool) {
	if c.moonEnabled.Load() {
		return "", "", c.moon.status().SignedIn
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.workerKey, c.installationID, c.workerKey != "" && c.installationID != ""
}

func (c *garlicClient) endpoint(path string) (string, error) {
	base, err := url.Parse(c.baseURL)
	if err != nil || base.Host == "" {
		return "", fmt.Errorf("存档服务地址无效")
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && (base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1")) {
		return "", fmt.Errorf("存档服务地址必须使用 HTTPS")
	}
	return strings.TrimRight(c.baseURL, "/") + path, nil
}

func (c *garlicClient) request(ctx context.Context, method, path string, body []byte, contentType string, workerAuth bool) (int, []byte, http.Header, error) {
	return c.requestWithClient(ctx, c.httpClient, method, path, body, contentType, workerAuth)
}

func (c *garlicClient) requestWithClient(ctx context.Context, client *http.Client, method, path string, body []byte, contentType string, workerAuth bool) (int, []byte, http.Header, error) {
	var reader io.Reader
	length := int64(-1)
	if body != nil {
		reader = bytes.NewReader(body)
		length = int64(len(body))
	}
	return c.requestStreamWithClient(ctx, client, method, path, reader, length, contentType, workerAuth)
}

type garlicUploadProgressReader struct {
	reader io.Reader
	onRead func(int64)
}

func (r *garlicUploadProgressReader) Read(buffer []byte) (int, error) {
	count, err := r.reader.Read(buffer)
	if count > 0 && r.onRead != nil {
		r.onRead(int64(count))
	}
	return count, err
}

func (c *garlicClient) requestStreamWithClient(ctx context.Context, client *http.Client, method, path string,
	reader io.Reader, bodyLength int64, contentType string, workerAuth bool) (int, []byte, http.Header, error) {
	if workerAuth && c.moonEnabled.Load() {
		if !strings.HasPrefix(path, "/api/v1/jobs") {
			return 0, nil, nil, fmt.Errorf("不支持的 SaveNexus(CN) 请求")
		}
		return c.moon.call(ctx, method, "/slot"+path, reader, contentType)
	}
	endpoint, err := c.endpoint(path)
	if err != nil {
		return 0, nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, nil, err
	}
	if bodyLength >= 0 {
		req.ContentLength = bodyLength
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "xcsaveps5/"+c.version)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if workerAuth {
		c.mu.Lock()
		workerKey, installationID := c.workerKey, c.installationID
		c.mu.Unlock()
		if workerKey == "" || installationID == "" {
			return 0, nil, nil, errGarlicSignedOut
		}
		req.Header.Set("X-Worker-Key", workerKey)
		req.Header.Set("X-Installation-Id", installationID)
	}
	resp, err := c.logs.request("GarlicSaves", client, req)
	if err != nil {
		return 0, nil, nil, garlicNetworkError(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, garlicMaxResponse+1))
	if err != nil {
		return resp.StatusCode, nil, resp.Header, fmt.Errorf("GarlicSaves 响应读取失败，请稍后重试")
	}
	if len(data) > garlicMaxResponse {
		return resp.StatusCode, nil, resp.Header, fmt.Errorf("GarlicSaves 响应过大")
	}
	return resp.StatusCode, data, resp.Header, nil
}

// fileHTTPClient clones the configured client with a much longer timeout for
// save uploads and decrypted result downloads. The normal 30-second client
// timeout is appropriate for sign-in and polling, but large containers can
// legitimately take minutes on slower connections.
func (c *garlicClient) fileHTTPClient() *http.Client {
	if c.httpClient == nil {
		return &http.Client{Timeout: garlicFileRequestTimeout}
	}
	client := *c.httpClient
	client.Timeout = garlicFileRequestTimeout
	return &client
}

// resultHTTPClient has no overall deadline: a large decrypt result can take
// much longer than an upload request on a slow link. downloadGarlicResult
// enforces an inactivity timeout while streaming the body.
func (c *garlicClient) resultHTTPClient() *http.Client {
	client := *c.fileHTTPClient()
	client.Timeout = 0
	return &client
}

func garlicNetworkError(err error) error {
	reason := "网络连接中断"
	var networkError net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		reason = "请求超时"
	case errors.As(err, &networkError) && networkError.Timeout():
		reason = "请求超时"
	case errors.Is(err, context.Canceled):
		reason = "请求已取消"
	default:
		text := strings.ToLower(err.Error())
		switch {
		case strings.Contains(text, "connection reset"):
			reason = "连接被重置"
		case strings.Contains(text, "broken pipe"):
			reason = "连接被中断"
		case strings.Contains(text, "eof"):
			reason = "连接被断开"
		case strings.Contains(text, "refused"):
			reason = "连接被拒绝"
		}
	}
	return fmt.Errorf("无法连接 GarlicSaves，请检查网络后重试（%s）", reason)
}

func garlicJSON(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil || value == nil {
		return nil, fmt.Errorf("GarlicSaves 返回了无效数据")
	}
	return value, nil
}

func garlicNumber(value any, fallback float64) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case string:
		number, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return number, err == nil
	default:
		return fallback, false
	}
}

func garlicErrorText(status int, data []byte, fallback string) string {
	if payload, err := garlicJSON(data); err == nil {
		for _, key := range []string{"message", "error", "detail"} {
			if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
				text := strings.TrimSpace(value)
				if len(text) > 300 {
					text = text[:300]
				}
				return text
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	switch status {
	case http.StatusForbidden:
		return "GarlicSaves 拒绝了请求"
	case http.StatusTooManyRequests:
		return "GarlicSaves 请求过于频繁，请稍后重试"
	default:
		return fmt.Sprintf("GarlicSaves 返回错误（HTTP %d）", status)
	}
}

func validGarlicURL(raw string) bool {
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n") {
		return false
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil
}

func sanitizeGarlicUsername(value string) string {
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value)
	runes := []rune(value)
	if len(runes) > 64 {
		runes = runes[:64]
	}
	return string(runes)
}

func (c *garlicClient) startAuth(ctx context.Context) (GarlicAuthStart, error) {
	c.mu.Lock()
	if c.pending != nil && c.pending.ExpiresAt > time.Now().Unix() {
		info := pendingAuthInfo(c.pending)
		c.mu.Unlock()
		return info, nil
	}
	c.mu.Unlock()

	payload, _ := json.Marshal(map[string]string{"name": "xcsaveps5"})
	status, data, _, err := c.request(ctx, http.MethodPost, "/api/v1/device/code", payload, "application/json", false)
	if err != nil {
		return GarlicAuthStart{}, err
	}
	if status < 200 || status >= 300 {
		return GarlicAuthStart{}, fmt.Errorf("%s", garlicErrorText(status, data, ""))
	}
	body, err := garlicJSON(data)
	if err != nil {
		return GarlicAuthStart{}, err
	}
	deviceCode, _ := body["device_code"].(string)
	userCode, _ := body["user_code"].(string)
	verificationURL, _ := body["verification_uri_complete"].(string)
	if verificationURL == "" {
		verificationURL, _ = body["verification_uri"].(string)
	}
	expiresIn, _ := garlicNumber(body["expires_in"], 600)
	interval, _ := garlicNumber(body["interval"], 3)
	if deviceCode == "" || len(deviceCode) > 512 ||
		!garlicUserCodePattern.MatchString(userCode) ||
		!validGarlicURL(verificationURL) ||
		expiresIn < 1 || expiresIn > 86400 ||
		interval < 0 || interval > 600 {
		return GarlicAuthStart{}, fmt.Errorf("GarlicSaves 返回了无效的登录参数")
	}
	if expiresIn > 600 {
		expiresIn = 600
	}
	if interval < 3 {
		interval = 3
	}
	pending := &garlicPending{
		VerificationURL: verificationURL, UserCode: userCode,
		DeviceCode: deviceCode,
		Interval:   int(interval),
		ExpiresAt:  time.Now().Add(time.Duration(expiresIn) * time.Second).Unix(),
	}
	c.mu.Lock()
	c.pending = pending
	c.lastError = ""
	open := c.openBrowser
	c.mu.Unlock()
	if open == nil {
		open = func(target string) error { return application.Get().Browser.OpenURL(target) }
	}
	opened := tryAuthBrowser(open, verificationURL)
	if !opened {
		c.logs.add("warn", "app", "GarlicSaves · authorization.browser.unconfirmed", "Manual authorization link is available")
	}
	return GarlicAuthStart{
		BrowserOpened:   opened,
		VerificationURL: verificationURL,
		UserCode:        userCode,
		Interval:        int(interval),
		ExpiresAt:       pending.ExpiresAt,
	}, nil
}

func (c *garlicClient) pollAuth(ctx context.Context) (GarlicAuthPoll, error) {
	c.mu.Lock()
	pending := c.pending
	c.mu.Unlock()
	if pending == nil {
		return GarlicAuthPoll{}, fmt.Errorf("没有进行中的存档服务登录")
	}
	if time.Now().Unix() >= pending.ExpiresAt {
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = "GarlicSaves 登录已过期，请重试"
		}
		status := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: status.Error, Account: status}, nil
	}
	payload, _ := json.Marshal(map[string]string{"device_code": pending.DeviceCode})
	status, data, headers, err := c.request(ctx, http.MethodPost, "/api/v1/device/token", payload, "application/json", false)
	if err != nil {
		return GarlicAuthPoll{}, err
	}

	c.mu.Lock()
	if c.pending != pending {
		c.mu.Unlock()
		return GarlicAuthPoll{}, fmt.Errorf("登录已取消")
	}
	c.mu.Unlock()

	body, bodyErr := garlicJSON(data)
	word := ""
	if bodyErr == nil {
		for _, key := range []string{"status", "error"} {
			if value, ok := body[key].(string); ok && value != "" {
				word = strings.ToLower(value)
				break
			}
		}
	}
	if status == http.StatusTooManyRequests || word == "slow_down" {
		retry := 0
		if raw := headers.Get("Retry-After"); raw != "" {
			if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
				retry = parsed
			}
		}
		c.mu.Lock()
		interval := pending.Interval
		if c.pending == pending {
			pending.Interval += 5
			if retry > pending.Interval {
				pending.Interval = retry
			}
			if pending.Interval > 600 {
				pending.Interval = 600
			}
			interval = pending.Interval
		}
		account := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "pending", Interval: interval, Account: account}, nil
	}
	if word == "authorization_pending" || word == "pending" {
		c.mu.Lock()
		account := c.statusLocked()
		interval := pending.Interval
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "pending", Interval: interval, Account: account}, nil
	}
	if status == http.StatusGone || word == "expired_token" || word == "expired" || word == "code_expired" {
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = "GarlicSaves 登录已过期，请重试"
		}
		account := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: account.Error, Account: account}, nil
	}
	if status == http.StatusForbidden || word == "denied" || word == "access_denied" {
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = "GarlicSaves 登录被拒绝或暂时不可用"
		}
		account := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: account.Error, Account: account}, nil
	}
	if status < 200 || status >= 300 || word != "authorized" || bodyErr != nil {
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = garlicErrorText(status, data, "GarlicSaves 返回了无效的授权结果")
		}
		account := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: account.Error, Account: account}, nil
	}
	workerKey, _ := body["worker_key"].(string)
	username := sanitizeGarlicUsername(stringValue(body["username"]))
	installation := ""
	switch raw := body["installation_id"].(type) {
	case string:
		installation = raw
	case json.Number:
		installation = raw.String()
	case float64:
		installation = strconv.FormatInt(int64(raw), 10)
	}
	if !garlicWorkerKeyPattern.MatchString(workerKey) || !garlicInstallationPattern.MatchString(installation) {
		c.mu.Lock()
		if c.pending == pending {
			c.pending = nil
			c.lastError = "GarlicSaves 返回了无效的授权结果"
		}
		account := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: account.Error, Account: account}, nil
	}
	c.mu.Lock()
	interval := pending.Interval
	c.pending = nil
	c.workerKey = workerKey
	c.installationID = installation
	c.username = username
	c.lastError = ""
	if err := c.saveCredentialsLocked(); err != nil {
		c.workerKey = ""
		c.installationID = ""
		c.username = ""
		c.lastError = "无法保存存档服务授权，请重试"
		account := c.statusLocked()
		c.mu.Unlock()
		return GarlicAuthPoll{Status: "error", Message: account.Error, Account: account}, nil
	}
	account := c.statusLocked()
	c.mu.Unlock()
	return GarlicAuthPoll{Status: "authorized", Interval: interval, Account: account}, nil
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func (c *garlicClient) saveCredentialsLocked() error {
	if c.workerKey == "" || c.installationID == "" {
		return fmt.Errorf("没有可保存的存档服务授权")
	}
	if err := os.MkdirAll(c.dataDir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(garlicCredentials{
		WorkerKey:      c.workerKey,
		InstallationID: c.installationID,
		Username:       c.username,
		SavedAt:        time.Now().Unix(),
	})
	if err != nil {
		return err
	}
	sealed, err := protectAccountSecret(raw)
	if err != nil {
		return err
	}
	return os.WriteFile(c.credentialsPath(), sealed, 0o600)
}

func (c *garlicClient) cancelAuth() GarlicStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = nil
	c.lastError = ""
	return c.statusLocked()
}

func (c *garlicClient) logout() GarlicStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = nil
	c.workerKey = ""
	c.installationID = ""
	c.username = ""
	c.lastError = ""
	_ = os.Remove(c.credentialsPath())
	return c.statusLocked()
}

/* ---------- Wails service methods ---------- */

func (d *Desktop) GarlicStatus() GarlicStatus {
	return d.garlic.status()
}

func (d *Desktop) GarlicAuthStart(remember bool) (GarlicAuthStart, error) {
	if !d.garlic.providerMu.TryLock() {
		return GarlicAuthStart{}, fmt.Errorf("存档服务有操作正在进行，请稍后重试")
	}
	defer d.garlic.providerMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if d.garlic.moonEnabled.Load() {
		return d.garlic.moon.start(ctx, d.garlic, remember)
	}
	return d.garlic.startAuth(ctx)
}

func (d *Desktop) GarlicAuthPoll() (GarlicAuthPoll, error) {
	if d.garlic.moonEnabled.Load() {
		return d.garlic.moon.poll(context.Background())
	}
	return d.garlic.pollAuth(context.Background())
}

func (d *Desktop) GarlicAuthCancel() GarlicStatus {
	if d.garlic.moonEnabled.Load() {
		return d.garlic.moon.clear(false)
	}
	return d.garlic.cancelAuth()
}

func (d *Desktop) GarlicLogout() (GarlicStatus, error) {
	d.garlic.providerMu.Lock()
	defer d.garlic.providerMu.Unlock()
	d.ps5pair.mu.Lock()
	pairing := d.ps5pair.run != nil
	d.ps5pair.mu.Unlock()
	d.ps5transfer.mu.Lock()
	active := d.ps5transfer.run != nil || d.ps5transfer.uploadRun != nil
	if !active {
		d.ps5transfer.uploadPreview = nil
	}
	d.ps5transfer.mu.Unlock()
	if active || pairing {
		return d.garlic.status(), fmt.Errorf("请先结束配对或传输任务，再退出存档服务")
	}
	if d.garlic.moonEnabled.Load() {
		return d.garlic.moon.logout(), nil
	}
	return d.garlic.logout(), nil
}
