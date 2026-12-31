// Package lanaccess owns user-requested local network permission assistance.
// It never starts console protocols or changes global firewall settings.
package lanaccess

import (
	"fmt"
	"net"
	"runtime"
	"sync"
)

type Interface struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type Status struct {
	Platform   string      `json:"platform"`
	Supported  bool        `json:"supported"`
	State      string      `json:"state"`
	Temporary  bool        `json:"temporary"`
	Interfaces []Interface `json:"interfaces"`
}

type session interface {
	active() bool
	state() string
	close() error
}

type Manager struct {
	mu         sync.Mutex
	requesting bool
	last       string
	session    session
}

func (m *Manager) statusLocked() Status {
	state := m.last
	if state == "" {
		state = "idle"
	}
	if m.requesting {
		state = "requesting"
	} else if m.session != nil {
		state = m.session.state()
	}
	return Status{Platform: runtime.GOOS, Supported: supported(), State: state, Temporary: runtime.GOOS == "windows", Interfaces: interfaces()}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *Manager) Request() (Status, error) {
	m.mu.Lock()
	if m.requesting || (m.session != nil && m.session.active()) {
		result := m.statusLocked()
		m.mu.Unlock()
		return result, nil
	}
	if !supported() {
		result := m.statusLocked()
		m.mu.Unlock()
		return result, fmt.Errorf("此系统暂不提供局域网授权助手")
	}
	if m.session != nil {
		_ = m.session.close()
		m.session = nil
	}
	m.requesting = true
	m.mu.Unlock()
	current, err := request()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requesting = false
	if err != nil {
		m.last = "error"
		return m.statusLocked(), err
	}
	m.session = current
	m.last = "requested"
	return m.statusLocked(), nil
}

func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == nil {
		m.last = "idle"
		return nil
	}
	err := m.session.close()
	if err == nil {
		m.session = nil
		m.last = "idle"
	}
	return err
}

func OpenSettings() error         { return openSettings() }
func OpenFirewallSettings() error { return openFirewallSettings() }

func interfaces() []Interface {
	result := []Interface{}
	nics, err := net.Interfaces()
	if err != nil {
		return result
	}
	for _, nic := range nics {
		if nic.Flags&net.FlagUp == 0 || nic.Flags&net.FlagLoopback != 0 || nic.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addresses, err := nic.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err != nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsLoopback() {
				continue
			}
			result = append(result, Interface{Name: nic.Name, Address: ip.String()})
		}
	}
	return result
}
