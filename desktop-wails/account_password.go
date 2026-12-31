package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

func (d *Desktop) AccountPasswordLogin(email, password string) (AccountStatus, error) {
	return d.nativePasswordSignIn("/auth/password/login", map[string]any{"email": strings.TrimSpace(email), "password": password})
}

func (d *Desktop) AccountPasswordRegister(challengeID, code, name, password string, acceptedTerms bool) (AccountStatus, error) {
	return d.nativePasswordSignIn("/auth/password/register", map[string]any{"challengeId": challengeID, "code": strings.TrimSpace(code), "name": strings.TrimSpace(name), "password": password, "acceptedTerms": acceptedTerms})
}

func (d *Desktop) nativePasswordSignIn(path string, body map[string]any) (AccountStatus, error) {
	c := d.account
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" {
		return c.statusLocked(), fmt.Errorf("请先退出当前账号")
	}
	if c.pending != nil {
		return c.statusLocked(), fmt.Errorf("请先取消正在进行的登录")
	}
	data, status, err := c.request(context.Background(), http.MethodPost, path, body, "")
	if err != nil {
		if status == http.StatusUnauthorized {
			return c.statusLocked(), fmt.Errorf("邮箱或密码不正确；未设置密码请使用忘记密码")
		}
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

func (d *Desktop) AccountPasswordReset(challengeID, code, password string) error {
	data, _, err := d.account.request(context.Background(), http.MethodPost, "/auth/password/reset", map[string]any{"challengeId": challengeID, "code": strings.TrimSpace(code), "password": password}, "")
	if err != nil {
		return err
	}
	var result struct {
		Updated bool `json:"updated"`
	}
	if decodeAccountJSON(data, &result) != nil || !result.Updated {
		return fmt.Errorf("密码尚未更新，请重试")
	}
	return nil
}
