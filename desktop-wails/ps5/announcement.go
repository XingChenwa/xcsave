// SPDX-License-Identifier: GPL-3.0-only
// PS5 discovery announcements using the client network configuration.
package ps5

import (
	"context"
	"errors"
	"net"
	"sync"
	"syscall"
	"time"
)

const (
	announcementFirstPort     = 49152
	announcementLastPort      = 65535
	announcementInterval      = 2 * time.Second
	announcementKnownInterval = time.Second
	announcementKnownLifetime = 60 * time.Second
	announcementBatchSize     = 512
	announcementBatchPause    = 2 * time.Millisecond
	announcementWaitLimit     = 5 * time.Minute
)

type discoveryAnnouncer struct {
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	mu             sync.Mutex
	peer           *net.UDPAddr
	lastSearch     time.Time
	host           net.IP
	rememberSearch bool
	failure        error
	onError        func(error)
}

func isUDPConnectionReset(err error) bool { return errors.Is(err, syscall.ECONNRESET) }

type announcementWriter interface {
	WriteToUDP([]byte, *net.UDPAddr) (int, error)
}

// A pending Windows ICMP reset can belong to the preceding dynamic port.
// Retry this exact destination once, preserving the upstream narrow handling.
func sendDiscoveryAnnouncement(conn announcementWriter, reply []byte, peer *net.UDPAddr) error {
	_, err := conn.WriteToUDP(reply, peer)
	if isUDPConnectionReset(err) {
		_, err = conn.WriteToUDP(reply, peer)
	}
	return err
}

func validAnnouncementPeer(host net.IP) bool {
	return host.To4() != nil && !host.IsUnspecified() && !host.IsMulticast() && !host.Equal(net.IPv4bcast)
}

func startDiscoveryAnnouncements(ctx context.Context, conn *net.UDPConn, host net.IP, reply string, rememberSearch bool, onError ...func(error)) *discoveryAnnouncer {
	// This deadline only limits announcements while waiting for selection. It
	// does not cancel the owning transfer or truncate a connected file stream.
	ctx, cancel := context.WithTimeout(ctx, announcementWaitLimit)
	a := &discoveryAnnouncer{ctx: ctx, cancel: cancel, done: make(chan struct{}), host: append(net.IP(nil), host.To4()...), rememberSearch: rememberSearch}
	if len(onError) > 0 {
		a.onError = onError[0]
	}
	go func() {
		defer close(a.done)
		err := a.run(conn, []byte(reply))
		if err != nil && a.ctx.Err() == nil {
			a.mu.Lock()
			a.failure = err
			a.mu.Unlock()
			if a.onError != nil {
				a.onError(err)
			}
		}
	}()
	return a
}

func (a *discoveryAnnouncer) failed() error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.failure
}

func (a *discoveryAnnouncer) noteSearch(peer *net.UDPAddr) {
	if a == nil || !a.rememberSearch || peer == nil || !peer.IP.Equal(a.host) {
		return
	}
	a.mu.Lock()
	a.peer = &net.UDPAddr{IP: append(net.IP(nil), peer.IP...), Port: peer.Port, Zone: peer.Zone}
	a.lastSearch = time.Now()
	a.mu.Unlock()
}

func (a *discoveryAnnouncer) recentPeer() *net.UDPAddr {
	if !a.rememberSearch {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.peer == nil || time.Since(a.lastSearch) >= announcementKnownLifetime {
		return nil
	}
	return &net.UDPAddr{IP: append(net.IP(nil), a.peer.IP...), Port: a.peer.Port, Zone: a.peer.Zone}
}

// stopSending is nonblocking and stops the waiting/scan loop on connection.
// The owning listener closes conn before waiting for done during teardown.
func (a *discoveryAnnouncer) stopSending() {
	if a != nil {
		a.cancel()
	}
}
func (a *discoveryAnnouncer) waitStopped() {
	if a != nil {
		<-a.done
	}
}

func (a *discoveryAnnouncer) wait(delay time.Duration) bool {
	if delay <= 0 {
		return a.ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-a.ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (a *discoveryAnnouncer) run(conn *net.UDPConn, reply []byte) error {
	if !validAnnouncementPeer(a.host) {
		return nil
	}
	for a.ctx.Err() == nil {
		started := time.Now()
		if peer := a.recentPeer(); peer != nil {
			if err := sendDiscoveryAnnouncement(conn, reply, peer); err != nil && !isUDPConnectionReset(err) {
				return err
			}
			if !a.wait(announcementKnownInterval) {
				return nil
			}
			continue
		}
		for port := announcementFirstPort; port <= announcementLastPort; port++ {
			if a.ctx.Err() != nil {
				return nil
			}
			if a.recentPeer() != nil {
				break
			}
			if err := sendDiscoveryAnnouncement(conn, reply, &net.UDPAddr{IP: a.host, Port: port}); err != nil && !isUDPConnectionReset(err) {
				return err
			}
			if (port-announcementFirstPort+1)%announcementBatchSize == 0 && !a.wait(announcementBatchPause) {
				return nil
			}
		}
		if !a.wait(announcementInterval - time.Since(started)) {
			return nil
		}
	}
	return nil
}
