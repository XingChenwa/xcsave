package modulehub

import (
	"fmt"
	"regexp"
	"strings"
)

// ModuleFeatures describes how to present tools, not a grant of access.
type ModuleFeatures struct {
	Capabilities  []string          `json:"capabilities,omitempty"`
	WorkspaceMode string            `json:"workspaceMode,omitempty"`
	GameNames     map[string]string `json:"gameNames,omitempty"`
}

var PlatformID = regexp.MustCompile("^[a-z][a-z0-9_-]{0,23}$")
var GameID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")

func (f ModuleFeatures) Validate(platforms, ids []string) error {
	seen := map[string]bool{}
	ps5 := false
	for _, p := range platforms {
		if !PlatformID.MatchString(p) || p == "all" || seen[p] {
			return fmt.Errorf("平台标识无效或重复 %q", p)
		}
		seen[p] = true
		ps5 = ps5 || p == "ps5"
	}
	if len(platforms) == 0 || len(platforms) > 16 || len(ids) > 512 {
		return fmt.Errorf("请声明 1～16 个平台和至多 512 个游戏 ID")
	}
	allowed := map[string]bool{}
	for _, id := range ids {
		k := strings.ToUpper(id)
		if !GameID.MatchString(id) || allowed[k] {
			return fmt.Errorf("游戏 ID 无效或重复 %q", id)
		}
		allowed[k] = true
	}
	for id, name := range f.GameNames {
		if !allowed[strings.ToUpper(id)] || strings.TrimSpace(name) == "" || len(name) > 240 {
			return fmt.Errorf("gameNames 需对应 titleIds 中的游戏并提供名称")
		}
	}
	switch f.WorkspaceMode {
	case "", "none":
	case "optional", "required":
		if !ps5 && !(seen["pc"] && (len(ids) == 0 || allowed["GTA6"] || allowed["GTAVI"])) {
			return fmt.Errorf("存档工作区需声明 ps5 或支持的 PC 游戏")
		}
	default:
		return fmt.Errorf("workspaceMode 只支持 none、optional 或 required")
	}
	seen = map[string]bool{}
	for _, c := range f.Capabilities {
		switch c {
		case "edit", "inspect", "files", "convert", "verify", "utility", "device":
		default:
			return fmt.Errorf("未知模块能力 %q", c)
		}
		if seen[c] {
			return fmt.Errorf("模块能力重复 %q", c)
		}
		seen[c] = true
	}
	return nil
}

type GameProfile struct {
	Platform    string `json:"platform"`
	TitleID     string `json:"titleId"`
	Name        string `json:"name"`
	Cover       string `json:"cover"`
	Hero        string `json:"hero"`
	Icon        string `json:"icon,omitempty"`
	Alias       string `json:"alias"`
	Description string `json:"description"`
	SeriesKey   string `json:"seriesKey"`
	Region      string `json:"region"`
}
