package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
)

const supportAuthorURL = "https://support.q2.hk/"

// PublicContributor is one visible credit shown from the support-author page.
type PublicContributor struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Note string `json:"note"`
	Link string `json:"link"`
}

func (d *Desktop) OpenSupportAuthor() error {
	return application.Get().Browser.OpenURL(supportAuthorURL)
}

// OpenHTTPS opens a contributor link in the system browser.
func (d *Desktop) OpenHTTPS(raw string) error {
	link := httpsLink(raw)
	if link == "" {
		return errors.New("只能打开 https 链接")
	}
	return application.Get().Browser.OpenURL(link)
}

// Contributors reads the public credit list maintained in the admin console.
func (d *Desktop) Contributors() ([]PublicContributor, error) {
	var payload struct {
		Contributors []PublicContributor `json:"contributors"`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := storeJSON(ctx, d.ModuleStoreSettings().URL, "/contributors", &payload); err != nil {
		return nil, err
	}
	out := make([]PublicContributor, 0, len(payload.Contributors))
	for _, item := range payload.Contributors {
		item.Name = strings.TrimSpace(item.Name)
		item.Role = strings.TrimSpace(item.Role)
		item.Note = strings.TrimSpace(item.Note)
		item.Link = httpsLink(item.Link)
		if item.Name == "" || utf8.RuneCountInString(item.Name) > 24 || strings.IndexFunc(item.Name, func(r rune) bool { return r < 32 }) >= 0 {
			continue
		}
		item.Role = trimRunes(item.Role, 16)
		item.Note = trimRunes(item.Note, 80)
		out = append(out, item)
	}
	return out, nil
}

func httpsLink(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || len(parsed.String()) > 200 {
		return ""
	}
	return parsed.String()
}

func trimRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func (d *Desktop) ModuleCommunity(id, cursor string) (modulehub.ModuleCommunity, error) {
	var out modulehub.ModuleCommunity
	if !modulehub.IDPattern.MatchString(id) || len(cursor) > 80 {
		return out, errors.New("模块或分页编号无效")
	}
	path := "modules/" + id + "/community"
	if cursor != "" {
		path += "?cursor=" + url.QueryEscape(cursor)
	}
	if d.accountAuthorization() != "" {
		err := d.profileRequest(path, nil, &out)
		return out, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := storeJSON(ctx, d.ModuleStoreSettings().URL, "/"+path, &out)
	return out, err
}

func (d *Desktop) SaveModuleReview(id, version string, rating int, body string) error {
	if !modulehub.IDPattern.MatchString(id) || rating < 1 || rating > 5 || utf8.RuneCountInString(body) > 1000 {
		return errors.New("请选择 1–5 星，评价限 1000 字")
	}
	if version != "" {
		if _, err := modulehub.ParseVersion(version); err != nil {
			return errors.New("模块版本无效")
		}
	}
	return d.profileRequest("modules/"+id+"/review", map[string]any{"version": version, "rating": rating, "body": body}, nil)
}

func (d *Desktop) DeleteModuleReview(id string) error {
	if !modulehub.IDPattern.MatchString(id) {
		return errors.New("模块 ID 无效")
	}
	return d.profileRequest("modules/"+id+"/review/delete", map[string]bool{}, nil)
}
