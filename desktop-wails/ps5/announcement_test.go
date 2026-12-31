package ps5

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAnnouncementReachesSelectedDynamicSocketAndStopsIndependently(t *testing.T) {
	peer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: announcementFirstPort})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := startDiscoveryAnnouncements(parent, listener, net.IPv4(127, 0, 0, 1), "HTTP/1.1 200 Ok\nhost-request-port:11004\n", false)
	defer func() { a.stopSending(); listener.Close(); a.waitStopped() }()
	deadline, ok := a.ctx.Deadline()
	if !ok || time.Until(deadline) > 5*time.Minute || time.Until(deadline) < 4*time.Minute {
		t.Fatal("announcement wait was not independently bounded to five minutes")
	}
	_ = peer.SetReadDeadline(time.Now().Add(2 * time.Second))
	buffer := make([]byte, 2048)
	n, source, err := peer.ReadFromUDP(buffer)
	if err != nil || !strings.Contains(string(buffer[:n]), "host-request-port:11004") || source.Port != listener.LocalAddr().(*net.UDPAddr).Port {
		t.Fatalf("selected dynamic socket did not receive source announcement: port=%v err=%v", source, err)
	}
	a.stopSending()
	select {
	case <-a.done:
	case <-time.After(time.Second):
		t.Fatal("announcement did not stop after selection/cancel")
	}
	if parent.Err() != nil {
		t.Fatal("stopping announcements cancelled the owning transfer")
	}
	if _, err = listener.WriteToUDP([]byte("listener-still-usable"), peer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal("stopping announcements closed the owning UDP socket", err)
	}
}

type scriptedAnnouncementWriter struct {
	errors  []error
	targets []net.UDPAddr
}

func (w *scriptedAnnouncementWriter) WriteToUDP(_ []byte, target *net.UDPAddr) (int, error) {
	w.targets = append(w.targets, *target)
	index := len(w.targets) - 1
	if index < len(w.errors) {
		return 0, w.errors[index]
	}
	return 1, nil
}

func TestAnnouncementRetriesOnlyResetAndPreservesExactDestination(t *testing.T) {
	peer := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 56321}
	w := &scriptedAnnouncementWriter{errors: []error{&net.OpError{Op: "write", Net: "udp", Err: syscall.ECONNRESET}, nil}}
	if err := sendDiscoveryAnnouncement(w, []byte("test"), peer); err != nil || len(w.targets) != 2 {
		t.Fatal("pending reset was not retried once", err, w.targets)
	}
	for _, target := range w.targets {
		if !target.IP.Equal(peer.IP) || target.Port != peer.Port {
			t.Fatal("reset retry skipped the real target", w.targets)
		}
	}
	other := errors.New("synthetic non-reset failure")
	w = &scriptedAnnouncementWriter{errors: []error{other}}
	if err := sendDiscoveryAnnouncement(w, []byte("test"), peer); !errors.Is(err, other) || len(w.targets) != 1 {
		t.Fatal("non-reset failure was retried or swallowed", err)
	}
	w = &scriptedAnnouncementWriter{errors: []error{syscall.ECONNRESET, syscall.ECONNRESET}}
	if err := sendDiscoveryAnnouncement(w, []byte("test"), peer); !isUDPConnectionReset(err) || len(w.targets) != 2 {
		t.Fatal("reset retry was unbounded", err)
	}
}

func TestAnnouncementUsesRecentRealSearchInsteadOfDynamicSweep(t *testing.T) {
	unused, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: announcementFirstPort})
	if err != nil {
		t.Fatal(err)
	}
	defer unused.Close()
	known, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer known.Close()
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(context.Background())
	a := &discoveryAnnouncer{ctx: ctx, cancel: cancel, done: make(chan struct{}), host: net.IPv4(127, 0, 0, 1).To4(), rememberSearch: true}
	a.noteSearch(known.LocalAddr().(*net.UDPAddr))
	go func() { defer close(a.done); a.run(listener, []byte("known-search-response")) }()
	defer func() { a.stopSending(); listener.Close(); a.waitStopped() }()
	_ = known.SetReadDeadline(time.Now().Add(time.Second))
	buffer := make([]byte, 128)
	n, _, err := known.ReadFromUDP(buffer)
	if err != nil || string(buffer[:n]) != "known-search-response" {
		t.Fatal("recent selected search did not receive an announcement", err)
	}
	_ = unused.SetReadDeadline(time.Now().Add(120 * time.Millisecond))
	if _, _, err = unused.ReadFromUDP(buffer); err == nil {
		t.Fatal("dynamic sweep continued despite a recent real search")
	}
}

func TestAnnouncementRejectsNonUnicastTargets(t *testing.T) {
	for _, host := range []string{"0.0.0.0", "255.255.255.255", "224.0.0.1", "ff02::1"} {
		if validAnnouncementPeer(net.ParseIP(host)) {
			t.Fatal("invalid announcement target accepted", host)
		}
	}
}
