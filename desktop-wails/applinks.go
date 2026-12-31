package main

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"xcsave/modulehub"
)

// AppLink contains only a catalog identifier. Web links never supply a package
// URL, local path, credentials or an instruction to install/run a module.
type AppLink struct {
	ID       int64  `json:"id"`
	ModuleID string `json:"moduleId"`
	SaveID   string `json:"saveId"`
}

type appLinkMailbox struct {
	mu      sync.Mutex
	next    int64
	current AppLink
}

var sharedSaveLinkID = regexp.MustCompile(`^[a-f0-9]{48}$`)

func parseAppDestination(raw string) (AppLink, error) {
	invalid := errors.New("客户端链接无效，请从官网重新打开")
	if len(raw) > 256 || strings.TrimSpace(raw) != raw {
		return AppLink{}, invalid
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "xcsave" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
		return AppLink{}, invalid
	}
	if u.Host == "open" && (u.Path == "" || u.Path == "/") {
		return AppLink{}, nil
	}
	id := strings.TrimPrefix(u.Path, "/")
	if strings.HasPrefix(u.Path, "/") {
		if u.Host == "modules" && modulehub.IDPattern.MatchString(id) {
			return AppLink{ModuleID: id}, nil
		}
		if u.Host == "saves" && sharedSaveLinkID.MatchString(id) {
			return AppLink{SaveID: id}, nil
		}
	}
	return AppLink{}, invalid
}

func parseAppLink(raw string) (string, error) {
	link, err := parseAppDestination(raw)
	return link.ModuleID, err
}

func (d *Desktop) acceptAppLink(args []string) (AppLink, error) {
	// Wails forwards argv including the executable; the first launch passes argv[1:].
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = args[1:]
	}
	if len(args) == 0 || (args[0] != "-open-url" && args[0] != "--open-url") {
		return AppLink{}, nil
	}
	if len(args) != 2 {
		return AppLink{}, errors.New("客户端链接参数无效")
	}
	link, err := parseAppDestination(args[1])
	if err != nil || link.ModuleID == "" && link.SaveID == "" {
		return AppLink{}, err
	}
	d.links.mu.Lock()
	defer d.links.mu.Unlock()
	d.links.next++
	link.ID = d.links.next
	d.links.current = link
	return d.links.current, nil
}

// Keep a launch request until the frontend acknowledges it. Startup events can
// precede the WebView, and React may subscribe twice during development.
func (d *Desktop) PendingAppLink() AppLink {
	d.links.mu.Lock()
	defer d.links.mu.Unlock()
	return d.links.current
}
func (d *Desktop) AcknowledgeAppLink(id int64) {
	d.links.mu.Lock()
	defer d.links.mu.Unlock()
	if d.links.current.ID == id {
		d.links.current = AppLink{}
	}
}
