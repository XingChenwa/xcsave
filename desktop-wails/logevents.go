package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
)

// Map untrusted errors to a closed set of labels, including wrapped service,
// OS and transport errors. Never interpolate the original text.
func logReason(err error) string {
	if err == nil {
		return ""
	}
	var failure *portableFailure
	if errors.As(err, &failure) {
		return fmt.Sprintf("WASM · %s · 退出码 %d", failure.code, failure.exit)
	}
	var responseErr *clientHTTPError
	if errors.As(err, &responseErr) {
		return fmt.Sprintf("HTTP %d", responseErr.status)
	}
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return "服务返回了无效 JSON"
	}
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "已取消"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "请求超时"
	case errors.Is(err, os.ErrNotExist):
		return "文件或目录不存在"
	case errors.Is(err, os.ErrPermission):
		return "没有访问权限"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "数据不完整"
	case netErr != nil:
		return "网络连接异常"
	}
	if m := logHTTPStatus.FindStringSubmatch(err.Error()); m != nil {
		return "HTTP " + m[1]
	}
	s := strings.ToLower(err.Error())
	for _, item := range [][2]string{
		{"登录", "需要登录"}, {"授权", "授权不可用"}, {"连接存档服务", "存档服务未连接"}, {"连接个人账号", "存档服务未连接"},
		{"正在进行", "已有任务运行中"}, {"尚未完成", "前置任务未完成"}, {"取消", "已取消"}, {"超时", "请求超时"},
		{"配对", "配对信息不可用"}, {"磁盘空间", "磁盘空间不足"}, {"space left", "磁盘空间不足"},
		{"校验", "校验失败"}, {"已变化", "数据已变化"}, {"不一致", "数据不一致"}, {"不匹配", "数据不匹配"},
		{"param.sfo", "存档元数据异常"}, {"格式", "格式不受支持"}, {"zip", "压缩包异常"}, {"镜像", "存档镜像异常"},
		{"无效", "数据无效"}, {"版本", "版本不符合要求"}, {"未找到", "未找到所需数据"}, {"不存在", "缺少所需数据"},
		{"timeout", "请求超时"}, {"tls", "安全连接失败"}, {"拒绝", "请求被拒绝"}, {"网络", "网络连接异常"},
	} {
		if strings.Contains(s, item[0]) {
			return item[1]
		}
	}
	return "操作未完成"
}

var logRedact = regexp.MustCompile(`(?i)(bearer\s+\S+|auth-token\S*|[A-Za-z]:[\\/]\S+|(?:/|\\)(?:users|home|tmp)\S*|https?://\S+|\b[\w.+-]+@[\w.-]+\.[a-z]{2,}\b|\b(?:\d{1,3}\.){3}\d{1,3}\b|\b[0-9a-f]{16,}\b|key=[^\s&]+)`)

func sanitizeLogText(raw string) string {
	cleaned := strings.TrimSpace(logRedact.ReplaceAllString(raw, ""))
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	cleaned = strings.Trim(cleaned, "·,;:：，。 ")
	runes := []rune(cleaned)
	if len(runes) > 96 {
		cleaned = string(runes[:96]) + "…"
	}
	return cleaned
}

func logDetail(err error) string {
	var network *modulehub.ServiceNetworkError
	if errors.As(err, &network) {
		return "Official API network failure: " + network.Reason
	}
	if err == nil {
		return ""
	}
	reason := logReason(err)
	cleaned := sanitizeLogText(err.Error())
	if cleaned == "" || strings.EqualFold(cleaned, reason) {
		return reason
	}
	if reason == "操作未完成" || strings.Contains(cleaned, reason) {
		return cleaned
	}
	return reason + " · " + cleaned
}

func (l *clientLog) info(source, message string, detail ...string) {
	l.add("info", source, message, strings.Join(detail, " · "))
}

func (l *clientLog) failure(source, action string, err error, contextInfo ...string) {
	if err == nil {
		return
	}
	reason := logDetail(err)
	extra := strings.Join(contextInfo, " · ")
	if errors.Is(err, context.Canceled) || reason == "已取消" {
		l.add("warn", source, action+"已取消", extra)
		return
	}
	detail := reason
	if extra != "" {
		detail = extra + " · " + reason
	}
	l.add("error", source, action+"失败", detail)
}

// defer logs.operation(... )(&err) measures the actual task, not the UI action.
func (l *clientLog) operation(source, action string, detail ...string) func(*error) {
	started := time.Now()
	return func(err *error) {
		if p := recover(); p != nil {
			l.crash(action, debug.Stack())
			panic(p)
		}
		if *err != nil {
			l.failure(source, action, *err, append(detail, fmt.Sprintf("elapsed_ms=%d", time.Since(started).Milliseconds()))...)
			return
		}
		l.info(source, action+"完成", fmt.Sprintf("%d ms", time.Since(started).Milliseconds()))
	}
}

func logScope(scope string) string {
	switch scope {
	case decryptAll:
		return "全部存档"
	case decryptGame:
		return "单个游戏"
	case decryptSlot:
		return "单个存档槽"
	default:
		return "所选范围"
	}
}

// Only include build source basenames and lines. Never persist the panic value,
// stack arguments or full paths.
var logHTTPStatus = regexp.MustCompile("HTTP ([1-5][0-9]{2})")

var logLocation = regexp.MustCompile(`[/\\]([A-Za-z0-9_-]+\.go:[0-9]+)`)

func (l *clientLog) crash(action string, stack []byte) {
	var frames []string
	for _, part := range logLocation.FindAllSubmatch(stack, -1) {
		name := string(part[1])
		if strings.HasPrefix(name, "logevents.go:") || strings.HasPrefix(name, "stack.go:") || strings.HasPrefix(name, "panic.go:") {
			continue
		}
		frames = append(frames, name)
		if len(frames) == 4 {
			break
		}
	}
	l.add("error", "app", action+"发生异常", strings.Join(frames, " → "))
}

func (l *clientLog) handleHostError(err error) {
	if strings.HasPrefix(err.Error(), "panic in bound method ") {
		l.crash("客户端接口", []byte(err.Error()))
		return
	}
	var fatal *application.FatalError
	if errors.As(err, &fatal) {
		l.crash("桌面运行时", debug.Stack())
		return
	}
	l.failure("app", "桌面运行时调用", err)
}

func (d *Desktop) ReportClientEvent(code, detail string) {
	note := sanitizeLogText(detail)
	switch code {
	case "ready":
		return
	case "error":
		d.logs.add("error", "app", "界面脚本发生异常", note)
	case "promise":
		d.logs.add("error", "app", "界面异步任务异常", note)
	case "render":
		d.logs.add("error", "app", "界面渲染失败", note)
	}
}

func requestStage(req *http.Request) string {
	path := req.URL.Path
	switch {
	case strings.Contains(path, "/device/"), strings.HasSuffix(path, "/renew"), strings.HasSuffix(path, "/me"), strings.HasSuffix(path, "/logout"):
		return "账号授权"
	case strings.HasSuffix(path, "/result"):
		return "获取结果"
	case strings.HasSuffix(path, "/init"):
		return "初始化上传"
	case strings.Contains(path, "/chunk/"):
		return "上传分片"
	case strings.HasSuffix(path, "/complete"):
		return "合并分片"
	case strings.HasSuffix(path, "/jobs"):
		return "提交任务"
	case strings.Contains(path, "/jobs/"):
		return "查询任务"
	default:
		return "服务请求"
	}
}

// Time to response headers only. Body and archive errors are logged by the
// enclosing operation. The URL can contain upload IDs, so never log it.
func (l *clientLog) request(provider string, client *http.Client, req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := client.Do(req)
	if cause := context.Cause(req.Context()); errors.Is(err, context.Canceled) && cause != nil && !errors.Is(cause, context.Canceled) {
		err = cause
	}
	if l != nil {
		action := provider + " · " + requestStage(req)
		elapsed := time.Since(start).Milliseconds()
		if err != nil {
			l.failure("service", action, err, fmt.Sprintf("elapsed_ms=%d", elapsed))
		} else {
			level := "info"
			if resp.StatusCode >= 500 {
				level = "error"
			} else if resp.StatusCode >= 400 {
				level = "warn"
			}
			if !(level == "info" && (requestStage(req) == "查询任务" || strings.Contains(req.URL.Path, "/device/token"))) {
				l.add(level, "service", action, fmt.Sprintf("HTTP %d · elapsed_ms=%d", resp.StatusCode, elapsed))
			}
		}
	}
	return resp, err
}

func (l *clientLog) stage(source, state string) {
	label := map[string]string{
		"preparing": "准备配对", "waiting": "等待主机确认", "reading": "交换配对信息", "paired": "配对完成",
		"cancelling": "正在取消", "cancelled": "已取消", "failed": "操作失败",
		"checking_console": "检查主机", "need_power": "等待主机开机", "connecting": "连接主机", "reading_list": "读取存档目录",
		"ready": "存档目录已读取", "download_preparing": "准备下载", "download_checking_console": "下载前检查主机",
		"download_connecting": "建立下载连接", "download_need_power": "下载等待主机开机", "downloading": "下载文件",
		"downloaded": "下载完成", "choose_decrypt": "等待选择存档槽", "decrypting": "解密镜像", "importing": "导入工作区", "imported": "工作区已就绪",
		"upload_ready": "传回检查完成", "upload_preparing": "准备传回文件", "upload_encrypting": "重新加密镜像",
		"upload_verifying": "校验重新加密结果", "upload_waiting_console": "等待主机接收",
		"upload_transferring": "传回文件", "upload_waiting_receipts": "等待主机回执", "upload_complete": "传回完成",
		"installing": "安装模块", "verifying": "校验下载文件", "complete": "任务完成",
	}[state]
	if label != "" {
		l.info(source, "stage="+state)
	}
}

func (l *clientLog) observePanic(action string) {
	if p := recover(); p != nil {
		l.crash(action, debug.Stack())
		panic(p)
	}
}

type clientHTTPError struct {
	status int
	err    error
}

func (e *clientHTTPError) Error() string { return e.err.Error() }
func (e *clientHTTPError) Unwrap() error { return e.err }
