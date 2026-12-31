package ps5

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

func DiscoverWithDiagnostics(cfg DiscoveryConfig) ([]Console, DiscoveryDiagnostics, error) {
	return discoverConfigured(cfg, false)
}

func nativeDiscoveryRoutes(p NetworkProfile, target net.IP) ([]discoveryRoute, error) {
	routes := []discoveryRoute{}
	for _, item := range p.LocalAddresses {
		ip := net.ParseIP(item.Address).To4()
		if ip == nil {
			continue
		}
		if target != nil {
			routes = append(routes, discoveryRoute{bind: ip, broadcast: target})
			continue
		}
		if item.PrefixLength >= 31 {
			continue
		}
		mask := net.CIDRMask(item.PrefixLength, 32)
		broadcast := make(net.IP, 4)
		for i := range broadcast {
			broadcast[i] = ip[i] | ^mask[i]
		}
		routes = append(routes, discoveryRoute{bind: ip, broadcast: broadcast})
	}
	if len(routes) == 0 {
		return nil, fmt.Errorf("选定网络没有可用的 IPv4 发现路由")
	}
	return routes, nil
}

func discoverConfigured(cfg DiscoveryConfig, allowLoopback bool) (out []Console, diagnostics DiscoveryDiagnostics, failure error) {
	port := cfg.RemotePort
	if port == 0 {
		port = DefaultDiscoveryPort
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	r := newDiscoveryReport(strings.TrimSpace(cfg.Target), cfg.LocalPort, port, cfg.OnDiagnostics)
	defer func() { diagnostics = r.snapshot(); r.publish(true) }()
	if port < 1 || port > 65535 || cfg.LocalPort < 0 || cfg.LocalPort > 65535 {
		return nil, diagnostics, fmt.Errorf("发现端口无效")
	}
	profile, err := NormalizeNetwork(cfg.Network)
	if err != nil {
		r.failure("routes", "", "", err)
		return nil, diagnostics, err
	}
	ctx := cfg.Context
	if ctx == nil {
		ctx = context.Background()
	}
	var target net.IP
	if strings.TrimSpace(cfg.Target) != "" {
		target = net.ParseIP(strings.TrimSpace(cfg.Target)).To4()
		if target == nil || target.IsUnspecified() || target.IsMulticast() || target.Equal(net.IPv4bcast) {
			err = fmt.Errorf("请输入 PS5 的有效单播 IPv4 地址")
			r.failure("routes", "", cfg.Target, err)
			return nil, diagnostics, err
		}
	}
	var routes []discoveryRoute
	if profile.Configured() {
		routes, err = nativeDiscoveryRoutes(profile, target)
	} else if target != nil {
		routes = []discoveryRoute{{bind: net.IPv4zero, broadcast: target}}
	} else {
		if cfg.testRoutes != nil {
			routes, err = cfg.testRoutes()
		} else {
			routes, err = interfaceRoutesDetailed()
		}
		if err == nil && len(routes) == 0 {
			err = fmt.Errorf("未找到可用 IPv4 网卡，请检查选定网络")
		}
		// Wildcard fallback is useful when the platform can still deliver a
		// limited broadcast, but its route failure remains visible to the UI.
		if len(routes) == 0 {
			routes = []discoveryRoute{{bind: net.IPv4zero, broadcast: net.IPv4bcast}}
		}
	}
	if err != nil {
		r.failure("routes", "", "", err)
		if profile.Configured() {
			return nil, diagnostics, err
		}
	}
	// Group by source IP, not broadcast. Distinct interfaces can share a subnet
	// and a fixed port without losing their source binding. Never combine a
	// wildcard listener with those source-specific listeners on the same port.
	groups := map[string]*sendRoute{}
	ordered := []string{}
	for _, route := range routes {
		key := route.bind.String()
		if route.bind.IsUnspecified() {
			key = "0.0.0.0"
		}
		group := groups[key]
		if group == nil {
			conn, e := profile.listenUDP(ctx, &net.UDPAddr{IP: route.bind, Port: cfg.LocalPort})
			if e != nil {
				r.failure("bind", key, "", e)
				continue
			}
			_ = conn.SetReadDeadline(time.Now().Add(cfg.Timeout + 150*time.Millisecond))
			group = &sendRoute{conn: conn}
			groups[key] = group
			ordered = append(ordered, key)
		}
		duplicate := false
		for _, existing := range group.targets {
			if existing.IP.Equal(route.broadcast) && existing.Port == port {
				duplicate = true
				break
			}
		}
		if !duplicate {
			group.targets = append(group.targets, &net.UDPAddr{IP: route.broadcast, Port: port})
		}
	}
	sent := []sendRoute{}
	for _, key := range ordered {
		group := groups[key]
		sent = append(sent, *group)
		for _, destination := range group.targets {
			r.data.Routes = append(r.data.Routes, DiscoveryRouteDiagnostic{LocalAddress: key, BroadcastAddress: destination.IP.String(), LocalPort: group.conn.LocalAddr().(*net.UDPAddr).Port, RemotePort: port, InterfaceName: profile.InterfaceName})
		}
	}
	if len(sent) == 0 {
		err = fmt.Errorf("无法创建选定网络的 PS5 发现 socket")
		r.failure("bind", "", "", err)
		return nil, diagnostics, err
	}
	var closeOnce sync.Once
	closeAll := func() {
		closeOnce.Do(func() {
			for _, route := range sent {
				route.conn.Close()
			}
		})
	}
	defer closeAll()
	results := make(chan Console, 16)
	var readers sync.WaitGroup
	for _, route := range sent {
		readers.Add(1)
		go func(conn *net.UDPConn) {
			defer readers.Done()
			buffer := make([]byte, maxPacketSize)
			for {
				n, source, e := conn.ReadFromUDP(buffer)
				if e != nil {
					if errors.Is(e, net.ErrClosed) || ctx.Err() != nil {
						return
					}
					var networkError net.Error
					if errors.As(e, &networkError) && networkError.Timeout() {
						return
					}
					if isUDPConnectionReset(e) {
						r.failure("receive_reset", conn.LocalAddr().String(), "", e)
						continue
					}
					r.failure("receive", conn.LocalAddr().String(), "", e)
					return
				}
				reason := ""
				var console Console
				if target != nil && !source.IP.Equal(target) {
					reason = "unexpected_source"
				} else {
					console, reason = parseDiscoveryDetailed(buffer[:n], source.IP.String(), allowLoopback)
				}
				r.packet(source, buffer[:n], reason)
				if reason == "" {
					select {
					case results <- console:
					default:
					}
				}
			}
		}(route.conn)
	}
	send := func() {
		for _, route := range sent {
			for _, destination := range route.targets {
				var e error
				if cfg.testSend != nil {
					_, e = cfg.testSend(route.conn, []byte(discoveryProbe), destination)
				} else {
					_, e = route.conn.WriteToUDP([]byte(discoveryProbe), destination)
				}
				r.sent(e)
				if e != nil {
					r.failure("send", route.conn.LocalAddr().String(), destination.String(), e)
				}
			}
		}
		r.publish(true)
	}
	send()
	first := r.snapshot()
	if first.SendSuccess == 0 {
		closeAll()
		readers.Wait()
		return nil, diagnostics, fmt.Errorf("PS5 发现报文全部发送失败，请复制网络诊断检查原始错误")
	}
	ticker := time.NewTicker(sendInterval)
	defer ticker.Stop()
	timer := time.NewTimer(cfg.Timeout)
	defer timer.Stop()
	found := map[string]Console{}
loop:
	for {
		select {
		case <-ctx.Done():
			failure = ctx.Err()
			break loop
		case <-ticker.C:
			send()
		case value := <-results:
			found[strings.ToLower(value.HostID)] = value
		case <-timer.C:
			break loop
		}
	}
	closeAll()
	readers.Wait()
	for len(results) > 0 {
		value := <-results
		found[strings.ToLower(value.HostID)] = value
	}
	out = []Console{}
	for _, value := range found {
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].Host < out[j].Host
		}
		return out[i].Name < out[j].Name
	})
	r.Lock()
	incomplete := r.routeError || r.fatalRead
	r.Unlock()
	if failure == nil && len(out) == 0 && incomplete {
		failure = fmt.Errorf("PS5 发现没有完成有效的网络接收，请复制网络诊断")
	}
	return out, diagnostics, failure
}
