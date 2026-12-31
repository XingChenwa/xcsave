package main

import (
	"fmt"
	"runtime"
	"xcsavebeta/internal/lanaccess"
)

// LANAccessStatus describes this helper's work, not end-to-end connectivity.
func (d *Desktop) LANAccessStatus() lanaccess.Status { return d.lan.Status() }

func (d *Desktop) RequestLANAccess() (lanaccess.Status, error) {
	if d.logs != nil {
		d.logs.info("network", "开始配置局域网访问", runtime.GOOS)
	}
	status, err := d.lan.Request()
	if err != nil && d.logs != nil {
		d.logs.failure("network", "请求局域网访问", err)
	}
	if err == nil && d.logs != nil {
		d.logs.info("network", "局域网访问配置完成", fmt.Sprintf("%s · %s", status.Platform, status.State))
	}
	return status, err
}

func (d *Desktop) ReleaseLANAccess() (lanaccess.Status, error) {
	err := d.lan.Close()
	if err != nil && d.logs != nil {
		d.logs.failure("network", "清理临时防火墙规则", err)
	}
	return d.lan.Status(), err
}

func (d *Desktop) OpenLANSettings() error         { return lanaccess.OpenSettings() }
func (d *Desktop) OpenLANFirewallSettings() error { return lanaccess.OpenFirewallSettings() }
