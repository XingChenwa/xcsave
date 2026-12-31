package ps5

import (
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

type DiscoveryRouteDiagnostic struct {
	LocalAddress     string `json:"localAddress"`
	BroadcastAddress string `json:"broadcastAddress"`
	LocalPort        int    `json:"localPort"`
	RemotePort       int    `json:"remotePort"`
	InterfaceName    string `json:"interfaceName,omitempty"`
}
type DiscoveryError struct {
	Stage        string `json:"stage"`
	LocalAddress string `json:"localAddress,omitempty"`
	Destination  string `json:"destination,omitempty"`
	Error        string `json:"error"`
	Errno        int    `json:"errno,omitempty"`
}
type DiscoveryPacket struct {
	Source   string `json:"source"`
	Bytes    int    `json:"bytes"`
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason,omitempty"`
	Payload  string `json:"payload"`
}
type DiscoveryDiagnostics struct {
	Target        string                     `json:"target"`
	LocalPort     int                        `json:"localPort"`
	RemotePort    int                        `json:"remotePort"`
	Routes        []DiscoveryRouteDiagnostic `json:"routes"`
	SendSuccess   int                        `json:"sendSuccess"`
	SendFailed    int                        `json:"sendFailed"`
	Received      int                        `json:"received"`
	Parsed        int                        `json:"parsed"`
	Rejected      int                        `json:"rejected"`
	Errors        []DiscoveryError           `json:"errors"`
	PacketSamples []DiscoveryPacket          `json:"packetSamples"`
}

func (d DiscoveryDiagnostics) Snapshot() DiscoveryDiagnostics {
	d.Routes = append([]DiscoveryRouteDiagnostic{}, d.Routes...)
	d.Errors = append([]DiscoveryError{}, d.Errors...)
	d.PacketSamples = append([]DiscoveryPacket{}, d.PacketSamples...)
	return d
}

type discoveryReport struct {
	sync.Mutex
	data          DiscoveryDiagnostics
	callback      func(DiscoveryDiagnostics)
	lastPublished time.Time
	fatalRead     bool
	routeError    bool
}

func boundedDiscoveryText(value string, limit int) string {
	value = strings.ToValidUTF8(value, "�")
	if len(value) > limit {
		value = value[:limit]
		for !utf8.ValidString(value) {
			value = value[:len(value)-1]
		}
	}
	return value
}

func newDiscoveryReport(target string, local, remote int, callback func(DiscoveryDiagnostics)) *discoveryReport {
	return &discoveryReport{data: DiscoveryDiagnostics{Target: target, LocalPort: local, RemotePort: remote, Routes: []DiscoveryRouteDiagnostic{}, Errors: []DiscoveryError{}, PacketSamples: []DiscoveryPacket{}}, callback: callback}
}
func (r *discoveryReport) snapshot() DiscoveryDiagnostics {
	r.Lock()
	defer r.Unlock()
	return r.data.Snapshot()
}
func (r *discoveryReport) publish(force bool) {
	r.Lock()
	if r.callback == nil || !force && time.Since(r.lastPublished) < 100*time.Millisecond {
		r.Unlock()
		return
	}
	r.lastPublished = time.Now()
	d := r.data.Snapshot()
	callback := r.callback
	r.Unlock()
	callback(d)
}
func (r *discoveryReport) failure(stage, local, destination string, err error) {
	if err == nil {
		return
	}
	var errno syscall.Errno
	_ = errors.As(err, &errno)
	message := boundedDiscoveryText(err.Error(), 384)
	r.Lock()
	if len(r.data.Errors) < 24 {
		r.data.Errors = append(r.data.Errors, DiscoveryError{Stage: stage, LocalAddress: local, Destination: destination, Error: message, Errno: int(errno)})
	}
	if stage == "routes" {
		r.routeError = true
	}
	if stage == "receive" {
		r.fatalRead = true
	}
	r.Unlock()
	r.publish(false)
}
func (r *discoveryReport) sent(err error) {
	r.Lock()
	if err == nil {
		r.data.SendSuccess++
	} else {
		r.data.SendFailed++
	}
	r.Unlock()
}
func (r *discoveryReport) packet(source *net.UDPAddr, payload []byte, reason string) {
	r.Lock()
	r.data.Received++
	if reason == "" {
		r.data.Parsed++
	} else {
		r.data.Rejected++
	}
	if len(r.data.PacketSamples) < 8 {
		r.data.PacketSamples = append(r.data.PacketSamples, DiscoveryPacket{Source: source.String(), Bytes: len(payload), Accepted: reason == "", Reason: reason, Payload: boundedDiscoveryText(string(payload), 512)})
	}
	r.Unlock()
	r.publish(false)
}
