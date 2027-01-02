package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"xcsave/modulehub"
)

const (
	serviceNodePreferenceName = "service-node-v1.json"
	serviceNodeProbeTimeout   = 12 * time.Second
)

// ServiceNodeOption is the UI-facing description of a selectable API node.
type ServiceNodeOption struct {
	ID          string `json:"id"`
	BaseURL     string `json:"baseUrl"`
	FallbackURL string `json:"fallbackUrl,omitempty"`
}

// ServiceNodeProbe is one credential-free latency and health result.
type ServiceNodeProbe struct {
	ID          string   `json:"id"`
	Available   bool     `json:"available"`
	LatencyMS   int64    `json:"latencyMs"`
	Endpoint    string   `json:"endpoint,omitempty"`
	IP          string   `json:"ip,omitempty"`
	IPs         []string `json:"ips,omitempty"`
	ViaFallback bool     `json:"viaFallback,omitempty"`
	Error       string   `json:"error,omitempty"`
	StatusCode  int      `json:"statusCode,omitempty"`
}

// ServiceNodeReport is the startup speed test shown before online features use
// the network. Fastest is empty when neither node answers.
type ServiceNodeReport struct {
	Nodes    []ServiceNodeProbe `json:"nodes"`
	Selected string             `json:"selected"`
	Fastest  string             `json:"fastest"`
	ProbedAt int64              `json:"probedAt"`
}

type serviceNodePreference struct {
	Selected string `json:"selected"`
}

func validServiceNode(id string) bool {
	switch id {
	case modulehub.ServiceNodeAuto, modulehub.ServiceNodeOfficial, modulehub.ServiceNodeEdgeOne:
		return true
	default:
		return false
	}
}

func serviceNodePreferencePath() string {
	return filepath.Join(accountDataDir(), serviceNodePreferenceName)
}

func loadServiceNodePreference() string {
	raw, err := os.ReadFile(serviceNodePreferencePath())
	if err != nil {
		return ""
	}
	var saved serviceNodePreference
	if json.Unmarshal(raw, &saved) != nil || !validServiceNode(saved.Selected) {
		return ""
	}
	return saved.Selected
}

func applyServiceNodePreference() {
	selected := loadServiceNodePreference()
	if selected == "" {
		selected = modulehub.ServiceNodeAuto
	}
	_ = modulehub.SetServiceNode(selected)
}

func writeServiceNodePreference(id string) error {
	if !validServiceNode(id) {
		return fmt.Errorf("服务节点无效")
	}
	if err := os.MkdirAll(accountDataDir(), 0o700); err != nil {
		return err
	}
	return writeStoreJSON(serviceNodePreferencePath(), serviceNodePreference{Selected: id})
}

func serviceNodeOptions() []ServiceNodeOption {
	options := modulehub.ServiceNodeOptions()
	out := make([]ServiceNodeOption, 0, len(options))
	for _, option := range options {
		out = append(out, ServiceNodeOption{ID: option.ID, BaseURL: option.BaseURL, FallbackURL: option.FallbackURL})
	}
	return out
}

func serviceNodeProbeFromModule(probe modulehub.ServiceNodeProbe) ServiceNodeProbe {
	ips := append([]string(nil), probe.IPs...)
	if ips == nil {
		ips = []string{}
	}
	return ServiceNodeProbe{
		ID:          probe.ID,
		Available:   probe.Available,
		LatencyMS:   probe.LatencyMS,
		Endpoint:    probe.Endpoint,
		IP:          probe.IP,
		IPs:         ips,
		ViaFallback: probe.ViaFallback,
		Error:       probe.Error,
		StatusCode:  probe.StatusCode,
	}
}

// ServiceNodeOptions returns the fixed node table. Node 2 is API only.
func (d *Desktop) ServiceNodeOptions() []ServiceNodeOption {
	return serviceNodeOptions()
}

// ProbeServiceNodes performs the startup speed test without account headers or
// cookies. It returns per-node errors instead of failing the whole UI call so
// the user can still choose a reachable node or continue locally.
func (d *Desktop) ProbeServiceNodes() ServiceNodeReport {
	ctx, cancel := context.WithTimeout(context.Background(), serviceNodeProbeTimeout)
	defer cancel()
	report := modulehub.ProbeServiceNodes(ctx)
	out := ServiceNodeReport{
		Nodes:    make([]ServiceNodeProbe, 0, len(report.Nodes)),
		Selected: report.Selected,
		Fastest:  report.Fastest,
		ProbedAt: report.ProbedAt,
	}
	for _, node := range report.Nodes {
		out.Nodes = append(out.Nodes, serviceNodeProbeFromModule(node))
	}
	if d.logs != nil {
		detail := fmt.Sprintf("selected=%s fastest=%s", out.Selected, out.Fastest)
		for _, node := range out.Nodes {
			detail += fmt.Sprintf(" %s=%t/%dms", node.ID, node.Available, node.LatencyMS)
		}
		d.logs.info("network", "Service node probe completed", detail)
	}
	return out
}

// SelectServiceNode persists the user's choice and immediately changes route
// preference. The original node and website fallback remain as recovery paths.
func (d *Desktop) SelectServiceNode(id string) error {
	if !validServiceNode(id) {
		return fmt.Errorf("服务节点无效")
	}
	if err := writeServiceNodePreference(id); err != nil {
		return fmt.Errorf("无法保存服务节点选择")
	}
	if err := modulehub.SetServiceNode(id); err != nil {
		return err
	}
	if d.logs != nil {
		d.logs.info("network", "Service node selected", id)
	}
	return nil
}
