package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	garlicJobInitialPoll = 1500 * time.Millisecond
	garlicJobMaxPoll     = 5 * time.Second
)

var garlicJobIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// deriveKeys asks GarlicSaves for the four DT session values. The returned
// 40 bytes are key1 || key2 || nonce1 || nonce2, matching the layout expected
// by the pair/transfer protocol.
func (c *garlicClient) deriveKeys(ctx context.Context, clientValue, serverValue []byte) ([]byte, error) {
	if len(clientValue) == 0 || len(serverValue) == 0 {
		return nil, fmt.Errorf("DT 握手参数为空")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := [][2]string{
		{"operation", "ppr_derive"},
		{"platform", "ps5"},
		{"client_value", hex.EncodeToString(clientValue)},
		{"server_value", hex.EncodeToString(serverValue)},
	}
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return nil, fmt.Errorf("无法生成存档服务请求")
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("无法生成存档服务请求")
	}

	status, data, _, err := c.request(ctx, http.MethodPost, "/api/v1/jobs", body.Bytes(), writer.FormDataContentType(), true)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		c.markAuthLost()
		return nil, fmt.Errorf("存档服务授权已失效，请重新连接")
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("%s", garlicErrorText(status, data, ""))
	}
	created, err := garlicJSON(data)
	if err != nil {
		return nil, err
	}
	jobID, _ := created["job_id"].(string)
	if !garlicJobIDPattern.MatchString(jobID) {
		return nil, fmt.Errorf("存档服务返回了无效的任务信息")
	}

	delay := garlicJobInitialPoll
	for {
		if err := waitGarlicContext(ctx, delay); err != nil {
			return nil, err
		}
		status, data, _, err := c.request(ctx, http.MethodGet, "/api/v1/jobs/"+jobID, nil, "", true)
		if err != nil {
			return nil, err
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			c.markAuthLost()
			return nil, fmt.Errorf("存档服务授权已失效，请重新连接")
		}
		if status == http.StatusTooManyRequests {
			delay = garlicRetryAfter(data, delay)
			continue
		}
		if status >= 500 {
			if delay < garlicJobMaxPoll {
				delay += 500 * time.Millisecond
			}
			continue
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("%s", garlicErrorText(status, data, ""))
		}
		state, err := garlicJSON(data)
		if err != nil {
			return nil, err
		}
		jobStatus, _ := state["status"].(string)
		switch strings.ToLower(jobStatus) {
		case "done":
			return c.fetchDeriveResult(ctx, jobID)
		case "failed", "error", "cancelled":
			message := garlicErrorText(status, data, "存档服务密钥任务失败")
			return nil, fmt.Errorf("%s", message)
		default:
			if c.moonEnabled.Load() {
				delay = garlicRetryAfter(data, min(delay, 3*time.Second))
				continue
			}
			if delay < garlicJobMaxPoll {
				delay += 500 * time.Millisecond
			}
		}
	}
}

func (c *garlicClient) fetchDeriveResult(ctx context.Context, jobID string) ([]byte, error) {
	status, data, _, err := c.request(ctx, http.MethodGet, "/api/v1/jobs/"+jobID+"/result", nil, "", true)
	for err == nil && status == http.StatusAccepted && c.moonEnabled.Load() {
		if err = waitGarlicContext(ctx, garlicRetryAfter(data, time.Second)); err != nil {
			return nil, err
		}
		status, data, _, err = c.request(ctx, http.MethodGet, "/api/v1/jobs/"+jobID+"/result", nil, "", true)
	}
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		c.markAuthLost()
		return nil, fmt.Errorf("存档服务授权已失效，请重新连接")
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("%s", garlicErrorText(status, data, ""))
	}
	var result struct {
		Key1   string `json:"key1"`
		Key2   string `json:"key2"`
		Nonce1 string `json:"nonce1"`
		Nonce2 string `json:"nonce2"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("存档服务返回了无效的密钥派生结果")
	}
	parts := []struct {
		name string
		hex  string
		size int
	}{
		{"key1", result.Key1, 16},
		{"key2", result.Key2, 16},
		{"nonce1", result.Nonce1, 4},
		{"nonce2", result.Nonce2, 4},
	}
	out := make([]byte, 0, 40)
	for _, part := range parts {
		decoded, err := hex.DecodeString(part.hex)
		if err != nil || len(decoded) != part.size {
			return nil, fmt.Errorf("存档服务返回了无效的密钥派生结果")
		}
		out = append(out, decoded...)
	}
	return out, nil
}

func (c *garlicClient) markAuthLost() {
	if c.moonEnabled.Load() {
		c.moon.clear(true)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.workerKey = ""
	c.installationID = ""
	c.username = ""
	c.pending = nil
	c.lastError = "存档服务授权已失效，请重新连接"
	_ = os.Remove(c.credentialsPath())
}

func garlicRetryAfter(data []byte, fallback time.Duration) time.Duration {
	if payload, err := garlicJSON(data); err == nil {
		if raw, ok := payload["retry_after_seconds"]; ok {
			if value, ok := garlicNumber(raw, 0); ok && value > 0 {
				return min(15*time.Second, time.Duration(value*float64(time.Second)))
			}
		}
		if raw, ok := payload["retry_after"]; ok {
			if value, ok := garlicNumber(raw, 0); ok && value > 0 && value <= 3600 {
				return time.Duration(value * float64(time.Second))
			}
		}
	}
	return fallback * 2
}

func waitGarlicContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
