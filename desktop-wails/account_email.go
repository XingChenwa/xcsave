package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

type AccountEmailChallenge struct {
	ChallengeID string `json:"challengeId"`
	ExpiresAt   int64  `json:"expiresAt"`
	RetryAfter  int    `json:"retryAfter"`
}

func (d *Desktop) AccountEmailCode(email, purpose string) (AccountEmailChallenge, error) {
	var challenge AccountEmailChallenge
	if purpose != "login" && purpose != "register" && purpose != "delete" && purpose != "password-reset" {
		return challenge, fmt.Errorf("邮箱用途无效")
	}
	c := d.account
	c.mu.Lock()
	token := c.token
	c.mu.Unlock()
	if purpose == "delete" && token == "" {
		return challenge, fmt.Errorf("请先登录")
	}
	data, _, err := c.request(context.Background(), http.MethodPost, "/auth/email/code", map[string]string{"email": strings.TrimSpace(email), "purpose": purpose}, token)
	if err != nil {
		return challenge, err
	}
	if err = decodeAccountJSON(data, &challenge); err != nil {
		return challenge, err
	}
	if !accountTokenPattern.MatchString(challenge.ChallengeID) || challenge.ExpiresAt <= 0 || challenge.RetryAfter < 1 {
		return AccountEmailChallenge{}, fmt.Errorf("验证码响应无效")
	}
	return challenge, nil
}

func (d *Desktop) AccountEmailVerify(challengeID, code, purpose, name string, acceptedTerms bool) (AccountStatus, error) {
	c := d.account
	if purpose != "login" && purpose != "register" {
		return c.accountStatus(), fmt.Errorf("登录用途无效")
	}
	// Serialize account changes, including secure storage, across simultaneous
	// submissions. Passwords and bearer tokens are never returned to the UI.
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return c.statusLocked(), fmt.Errorf("请先退出当前账号")
	}
	if c.pending != nil {
		return c.statusLocked(), fmt.Errorf("请先取消正在进行的登录")
	}
	data, _, err := c.request(context.Background(), http.MethodPost, "/auth/email/verify", map[string]any{"challengeId": challengeID, "code": strings.TrimSpace(code), "purpose": purpose, "name": strings.TrimSpace(name), "acceptedTerms": acceptedTerms}, "")
	if err != nil {
		return c.statusLocked(), err
	}
	var response struct {
		Token       string       `json:"token"`
		User        *AccountUser `json:"user"`
		Permissions []string     `json:"permissions"`
	}
	if err = decodeAccountJSON(data, &response); err != nil {
		return c.statusLocked(), err
	}
	if !accountTokenPattern.MatchString(response.Token) {
		return c.statusLocked(), fmt.Errorf("登录会话无效")
	}
	user, err := validateAccountUser(response.User)
	if err != nil {
		return c.statusLocked(), err
	}
	c.token, c.user, c.permissions, c.lastError = response.Token, &user, normalizePermissions(response.Permissions), ""
	if err = c.saveSessionLocked(); err != nil {
		_, _, _ = c.request(context.Background(), http.MethodPost, "/auth/logout", nil, response.Token)
		c.clearSessionLocked()
		return c.statusLocked(), fmt.Errorf("无法安全保存登录状态，请重试")
	}
	return c.statusLocked(), nil
}

func (d *Desktop) AccountDelete(challengeID, code string) (AccountStatus, error) {
	c := d.account
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token == "" {
		return c.statusLocked(), fmt.Errorf("请先登录")
	}
	data, _, err := c.request(context.Background(), http.MethodDelete, "/auth/account", map[string]any{"challengeId": challengeID, "code": strings.TrimSpace(code), "confirm": true}, c.token)
	if err != nil {
		return c.statusLocked(), err
	}
	var result struct {
		Deleted bool `json:"deleted"`
	}
	if decodeAccountJSON(data, &result) != nil || !result.Deleted {
		return c.statusLocked(), fmt.Errorf("账号尚未删除，请重试")
	}
	c.clearSessionLocked()
	c.lastError = ""
	return c.statusLocked(), nil
}
