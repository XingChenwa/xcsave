package xcengine

import (
	"regexp"
	"strings"
	"unicode"
)

var caseMarker = regexp.MustCompile(`~case_(?:lower|end)~`)

type zhPattern struct {
	re     *regexp.Regexp
	format func(groups []string, nested func(string) string) string
}

var zhPatterns = []zhPattern{
	{mustRe(`^(\d+)-Star Wanted Level Failures$`), func(g []string, n func(string) string) string {
		return g[1] + " 星通缉逃脱失败次数"
	}},
	{mustRe(`^(\d+)-Star Wanted Levels Evaded$`), func(g []string, n func(string) string) string {
		return "摆脱 " + g[1] + " 星通缉次数"
	}},
	{mustRe(`^Hole (\d+)(?: - (.+))?$`), func(g []string, n func(string) string) string {
		if g[2] == "" {
			return "第 " + g[1] + " 洞"
		}
		return "第 " + g[1] + " 洞 · " + n(g[2])
	}},
	{mustRe(`^Spent on (.+)$`), func(g []string, n func(string) string) string { return n(g[1]) + "支出" }},
	{mustRe(`^Total Spent on (.+)$`), func(g []string, n func(string) string) string { return n(g[1]) + "累计支出" }},
	{mustRe(`^Deaths by (.+)$`), func(g []string, n func(string) string) string { return n(g[1]) + "死亡次数" }},
	{mustRe(`^Wanted Evaded (?:in |on )(.+)$`), func(g []string, n func(string) string) string {
		return "使用" + n(g[1]) + "摆脱通缉次数"
	}},
	{mustRe(`^(.+) Killed$`), func(g []string, n func(string) string) string { return "击杀" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Incapacitated$`), func(g []string, n func(string) string) string { return "击倒" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Destroyed$`), func(g []string, n func(string) string) string { return "已摧毁" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Stolen$`), func(g []string, n func(string) string) string { return "已窃取" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Sold$`), func(g []string, n func(string) string) string { return "已出售" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Fenced$`), func(g []string, n func(string) string) string { return "已销赃" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Found$`), func(g []string, n func(string) string) string { return "已找到" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Scanned$`), func(g []string, n func(string) string) string { return "已扫描" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Read$`), func(g []string, n func(string) string) string { return "已阅读" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Discovered$`), func(g []string, n func(string) string) string { return "已发现" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Completed$`), func(g []string, n func(string) string) string { return "已完成" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Robbed$`), func(g []string, n func(string) string) string { return "已抢劫" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Opened$`), func(g []string, n func(string) string) string { return "已打开" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Owned$`), func(g []string, n func(string) string) string { return "持有" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Purchased$`), func(g []string, n func(string) string) string { return "已购买" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Cleared$`), func(g []string, n func(string) string) string { return "已清除" + n(g[1]) + "数量" }},
	{mustRe(`^(.+) Recharged$`), func(g []string, n func(string) string) string { return n(g[1]) + "充电次数" }},
	{mustRe(`^(.+) Refueled$`), func(g []string, n func(string) string) string { return n(g[1]) + "加油次数" }},
	{mustRe(`^(.+) Rented$`), func(g []string, n func(string) string) string { return n(g[1]) + "租用次数" }},
	{mustRe(`^(.+) Impounded$`), func(g []string, n func(string) string) string { return n(g[1]) + "扣押次数" }},
	{mustRe(`^(.+) Cloned$`), func(g []string, n func(string) string) string { return n(g[1]) + "复制次数" }},
	{mustRe(`^(.+) Cut$`), func(g []string, n func(string) string) string { return n(g[1]) + "剪断次数" }},
	{mustRe(`^(Stat|Item|Scope|Outfit|Character) (\d+)$`), func(g []string, n func(string) string) string {
		return n(g[1]) + " " + g[2]
	}},
	{mustRe(`^(\d+) bytes$`), func(g []string, n func(string) string) string { return g[1] + " 字节" }},
	{mustRe(`^(.+) County$`), func(g []string, n func(string) string) string { return n(g[1]) + " 郡" }},
}

func mustRe(pattern string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)` + pattern)
}

func (d *Data) TextZh(text string) string {
	if text == "" {
		return text
	}
	if d.cache == nil {
		d.cache = map[string]string{}
	}
	if cached, ok := d.cache[text]; ok {
		return cached
	}
	translated := d.translate(text, 0)
	if len(text) <= 2048 && len(d.cache) < 4096 {
		d.cache[text] = translated
	}
	return translated
}

func (d *Data) translate(text string, depth int) string {
	if text == "" || depth > 5 {
		return text
	}
	normalized := caseMarker.ReplaceAllString(text, "")
	if normalized != text {
		return d.translate(normalized, depth+1)
	}
	if exact, ok := d.Zh[strings.ToLower(text)]; ok {
		return exact
	}
	for _, sep := range []string{" › ", " · ", "\n", ", "} {
		if strings.Contains(text, sep) {
			parts := strings.Split(text, sep)
			for i, part := range parts {
				parts[i] = d.translate(part, depth+1)
			}
			return strings.Join(parts, sep)
		}
	}
	nested := func(value string) string { return d.translate(value, depth+1) }
	for _, pattern := range zhPatterns {
		if m := pattern.re.FindStringSubmatch(text); m != nil {
			return pattern.format(m, nested)
		}
	}
	if strings.Contains(text, ": ") {
		parts := strings.Split(text, ": ")
		for i, part := range parts {
			parts[i] = nested(part)
		}
		return strings.Join(parts, "：")
	}
	if isASCIILetters(text) {
		words := splitCamel(text)
		if zh, ok := d.Zh[strings.ToLower(words)]; ok {
			return zh
		}
		return text
	}
	return text
}

func isASCIILetters(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r > unicode.MaxASCII || !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
	}
	return true
}

func splitCamel(text string) string {
	var b strings.Builder
	runes := []rune(text)
	for i, r := range runes {
		if i > 0 && r >= 'A' && r <= 'Z' && runes[i-1] >= 'a' && runes[i-1] <= 'z' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// EditorLabel mirrors editorLabel: strings that have a zh translation become
// {"zh": …, "en": original}; everything else passes through unchanged.
func (d *Data) EditorLabel(value any) any {
	text, ok := value.(string)
	if !ok {
		return value
	}
	zh := d.TextZh(text)
	if zh == text {
		return value
	}
	return map[string]any{"zh": zh, "en": text}
}
