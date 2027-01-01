package main

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

//go:embed frontend/src/en.json
var logTranslationsJSON []byte

//go:embed log-actions.json
var logActionsJSON []byte
var logTranslations = func() map[string]string {
	var values map[string]string
	_ = json.Unmarshal(logTranslationsJSON, &values)
	var actions map[string]string
	_ = json.Unmarshal(logActionsJSON, &actions)
	for k, v := range actions {
		values[k] = v
	}
	return values
}()
var logHan = regexp.MustCompile(`[\p{Han}]+`)
var logEnglishTerms = strings.NewReplacer(
	"单个存档槽", "scope=slot", "单个游戏", "scope=game", "全部存档", "scope=all", "所选范围", "scope=selected",
	"服务返回了无效 JSON", "Invalid service JSON", "请求超时", "Request timed out", "网络连接异常", "Network connection failed", "安全连接失败", "TLS connection failed", "需要登录", "Sign-in required", "授权不可用", "Authorization unavailable", "存档服务未连接", "Save service not connected", "已有任务运行中", "Another task is running", "前置任务未完成", "Prerequisite incomplete", "没有访问权限", "Permission denied", "文件或目录不存在", "File or directory missing", "数据不完整", "Incomplete data", "数据无效", "Invalid data", "数据已变化", "Data changed", "数据不一致", "Data mismatch", "数据不匹配", "Data mismatch", "校验失败", "Integrity check failed", "磁盘空间不足", "Insufficient disk space", "格式不受支持", "Unsupported format", "压缩包异常", "Invalid archive", "存档元数据异常", "Invalid save metadata", "存档镜像异常", "Invalid save image", "配对信息不可用", "Pairing unavailable", "版本不符合要求", "Unsupported version", "未找到所需数据", "Required data not found", "缺少所需数据", "Required data missing", "请求被拒绝", "Request rejected", "操作未完成", "Operation incomplete", "已取消", "Cancelled", "退出码", "exit code", "个镜像", "images", "个文件", "files", "次", "attempts")

func englishLogText(raw string) string {
	raw = strings.TrimSpace(raw)
	switch raw {
	case "单个存档槽":
		return "scope=slot"
	case "单个游戏":
		return "scope=game"
	case "全部存档":
		return "scope=all"
	case "所选范围":
		return "scope=selected"
	}
	if v, ok := logTranslations[raw]; ok {
		return v
	}
	for _, suffix := range []struct{ zh, en string }{{"失败", " failed"}, {"完成", " completed"}, {"已取消", " cancelled"}, {"发生异常", " crashed"}} {
		if strings.HasSuffix(raw, suffix.zh) {
			base := strings.TrimSuffix(raw, suffix.zh)
			if translated, ok := logTranslations[base]; ok {
				return translated + suffix.en
			}
		}
	}
	for _, prefix := range []string{"SaveNexus(CN) CDN · ", "SaveNexus(CN) · ", "GarlicSaves · "} {
		if strings.HasPrefix(raw, prefix) {
			return prefix + englishLogText(strings.TrimPrefix(raw, prefix))
		}
	}
	if parts := strings.SplitN(raw, " · ", 2); len(parts) == 2 {
		a, b := englishLogText(parts[0]), englishLogText(parts[1])
		if a == "" {
			return b
		}
		if b == "" {
			return a
		}
		return a + " · " + b
	}
	raw = logEnglishTerms.Replace(raw)
	if strings.IndexFunc(raw, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
		raw = logHan.ReplaceAllString(raw, " ")
	}
	return strings.Join(strings.Fields(raw), " ")
}
func quietClientLog(level, source, message string) bool {
	if level != "info" {
		return false
	}
	if source == "app" {
		return true
	}
	if source == "update" {
		lower := strings.ToLower(message)
		if strings.Contains(message, "检查软件更新") || strings.HasPrefix(lower, "check software update") || message == "发现新版本" || message == "当前已是最新版本" || message == "Update available" || message == "No update available" {
			return true
		}
	}
	switch message {
	case "客户端启动", "客户端界面已就绪", "客户端正常退出", "Client started", "Client UI ready", "Client stopped":
		return true
	}
	return false
}
func logCategory(source string) string {
	switch source {
	case "service":
		return "save-service"
	case "app", "network", "update":
		return "client"
	case "pair", "download", "decrypt", "return":
		return "transfer"
	default:
		return "workspace"
	}
}

func sanitizeLogDetail(raw string) string {
	raw = logSensitiveField.ReplaceAllString(raw, "[redacted]")
	raw = logPrivatePath.ReplaceAllString(raw, " [redacted]")
	cleaned := strings.TrimSpace(logRedact.ReplaceAllString(raw, "[redacted]"))
	runes := []rune(cleaned)
	if len(runes) > 1024 {
		cleaned = string(runes[:1024]) + "…"
	}
	return cleaned
}
