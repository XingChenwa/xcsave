package ps5mock

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"xcsavebeta/ps5"
)

// FixedKeys is taken from existing functional channel tests. It never leaves
// this test package and is not a production key derivation implementation.
func FixedKeys(_ context.Context, _, _ []byte) ([]byte, error) {
	out := make([]byte, 40)
	for i := range out {
		out[i] = byte(i)
	}
	return out, nil
}

type Host struct {
	IP                                   string
	PeerIP                               string
	ControlPort, DataPort, DiscoveryPort int
	PeerControlPort, PeerDataPort        int
	Fixture                              *Fixture
	Returned                             map[string][]byte
	mu                                   sync.Mutex
	Acknowledged                         bool
}

func NewHost(f *Fixture) (*Host, error) {
	h := &Host{IP: "127.0.0.1", Fixture: f, Returned: map[string][]byte{}}
	ports := []*int{&h.ControlPort, &h.DataPort, &h.DiscoveryPort}
	for i, target := range ports {
		if i == 2 {
			c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
			if e != nil {
				return nil, e
			}
			*target = c.LocalAddr().(*net.UDPAddr).Port
			c.Close()
		} else {
			l, e := net.Listen("tcp4", "127.0.0.1:0")
			if e != nil {
				return nil, e
			}
			*target = l.Addr().(*net.TCPAddr).Port
			l.Close()
		}
	}
	return h, nil
}

func (h *Host) Console() map[string]any {
	return map[string]any{"host": h.IP, "hostId": HostID, "firmware": Firmware, "name": "TEST ONLY PS5", "controlPort": h.ControlPort, "dataPort": h.DataPort, "discoveryPort": h.DiscoveryPort}
}

func (h *Host) Pair(ctx context.Context) error {
	channel, err := dial(ctx, h.peer(), h.peerControlPort())
	if err != nil {
		return err
	}
	defer channel.Close()
	body := h.powerBody()
	_, err = channel.Request(ctx, 0x91, body)
	// The existing pairing operation saves the prefix and closes the channel;
	// a response is not required by its established protocol implementation.
	return err
}

func (h *Host) peerControlPort() int {
	if h.PeerControlPort != 0 {
		return h.PeerControlPort
	}
	return h.ControlPort
}
func (h *Host) peerDataPort() int {
	if h.PeerDataPort != 0 {
		return h.PeerDataPort
	}
	return h.DataPort
}

type Announcement struct {
	ControlPort, SourcePort int
	Err                     error
}

// ObserveAnnouncement models the selected console's existing dynamic search
// socket. It does not send a fake SRCH to the client's configured high port.
// The mock learns the command port from the actual unsolicited response.
func (h *Host) ObserveAnnouncement(ctx context.Context) (<-chan Announcement, error) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(h.IP), Port: 49152})
	if err != nil {
		return nil, err
	}
	result := make(chan Announcement, 1)
	go func() {
		defer listener.Close()
		deadline := time.Now().Add(8 * time.Second)
		if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
			deadline = until
		}
		_ = listener.SetReadDeadline(deadline)
		buffer := make([]byte, 2048)
		n, source, err := listener.ReadFromUDP(buffer)
		if err != nil {
			result <- Announcement{Err: err}
			return
		}
		port := 0
		for _, line := range strings.Split(string(buffer[:n]), "\n") {
			if strings.HasPrefix(line, "host-request-port:") {
				port, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "host-request-port:")))
			}
		}
		if port < 1 || port > 65535 || !strings.HasPrefix(string(buffer[:n]), "HTTP/1.1 200") {
			result <- Announcement{Err: errors.New("invalid source announcement")}
			return
		}
		result <- Announcement{ControlPort: port, SourcePort: source.Port}
	}()
	return result, nil
}

func (h *Host) peer() string {
	if h.PeerIP != "" {
		return h.PeerIP
	}
	return h.IP
}

func (h *Host) discoveryResponse() []byte {
	return []byte("HTTP/1.1 200 Ok\nhost-id:" + HostID + "\nhost-name:Synthetic PS5 fixture\nhost-type:PS5\nsystem-version:" + Firmware + "\nhost-request-port:" + strconv.Itoa(h.ControlPort) + "\n")
}

func (h *Host) Advertise(ctx context.Context) (func(), error) {
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(h.IP), Port: h.DiscoveryPort})
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			buffer := make([]byte, 2048)
			n, remote, e := listener.ReadFromUDP(buffer)
			if e != nil || ctx.Err() != nil {
				return
			}
			if strings.HasPrefix(string(buffer[:n]), "SRCH ") {
				_, _ = listener.WriteToUDP(h.discoveryResponse(), remote)
			} else {
				_, _ = listener.WriteToUDP([]byte("HTTP/1.1 200 Ok\n"), remote)
			}
		}
	}()
	return func() { listener.Close() }, nil
}

func (h *Host) powerBody() []byte {
	body := make([]byte, 88)
	copy(body[:32], bytes.Repeat([]byte{0x5a}, 32))
	id, _ := hex.DecodeString(HostID)
	copy(body[32:38], id)
	binary.LittleEndian.PutUint32(body[44:48], 3)
	binary.LittleEndian.PutUint32(body[48:52], 0x284)
	binary.LittleEndian.PutUint32(body[76:80], 0x14220000)
	binary.LittleEndian.PutUint32(body[84:88], 0x14220000)
	return body
}

func dial(ctx context.Context, host string, port int) (*ps5.DTChannel, error) {
	for {
		d := net.Dialer{Timeout: 100 * time.Millisecond}
		conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			return ps5.ConnectDT(ctx, conn, FixedKeys, 0x140)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// StartDownload starts the synthetic console's ordinary transfer service. It
// closes all listeners after the actual client's 0x94, freeing the ports for
// the client's reverse transfer source later in the same integration test.
func (h *Host) StartDownload(ctx context.Context) (<-chan error, error) {
	control, err := net.Listen("tcp4", net.JoinHostPort(h.IP, strconv.Itoa(h.ControlPort)))
	if err != nil {
		return nil, err
	}
	data, err := net.Listen("tcp4", net.JoinHostPort(h.IP, strconv.Itoa(h.DataPort)))
	if err != nil {
		control.Close()
		return nil, err
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(h.IP), Port: h.DiscoveryPort})
	if err != nil {
		control.Close()
		data.Close()
		return nil, err
	}
	done := make(chan error, 1)
	channels := make(chan error, 2)
	cleanup := func() { control.Close(); data.Close(); udp.Close() }
	go func() {
		for {
			b := make([]byte, 2048)
			_, remote, e := udp.ReadFromUDP(b)
			if e != nil {
				return
			}
			_, _ = udp.WriteToUDP(h.discoveryResponse(), remote)
		}
	}()
	go func() {
		conn, e := control.Accept()
		if e != nil {
			channels <- e
			return
		}
		c, e := ps5.AcceptDT(ctx, conn, FixedKeys, true)
		if e != nil {
			channels <- e
			return
		}
		defer c.Close()
		m, e := c.Next(ctx)
		if e == nil && (m.Command != 0x91 || len(m.Body) != 88) {
			e = errors.New("invalid power request")
		}
		if e == nil {
			e = c.Respond(ctx, m.Command, m.Sub, 0x140, 0, nil)
		}
		if e == nil {
			m, e = c.Next(ctx)
		}
		if e == nil && (m.Command != 0x94 || !bytes.Equal(m.Body, make([]byte, 8))) {
			e = errors.New("download finish was not sent after files")
		}
		if e == nil {
			e = c.Respond(ctx, m.Command, m.Sub, 0x140, 0, nil)
		}
		channels <- e
	}()
	go func() {
		conn, e := data.Accept()
		if e != nil {
			channels <- e
			return
		}
		c, e := ps5.AcceptDT(ctx, conn, FixedKeys, true)
		if e != nil {
			channels <- e
			return
		}
		defer c.Close()
		e = h.serveFiles(ctx, c)
		channels <- e
	}()
	go func() {
		defer cleanup()
		for count := 0; count < 2; count++ {
			select {
			case e := <-channels:
				if e != nil {
					done <- e
					return
				}
			case <-ctx.Done():
				done <- ctx.Err()
				return
			}
		}
		done <- nil
	}()
	return done, nil
}

func (h *Host) serveFiles(ctx context.Context, c *ps5.DTChannel) error {
	m, err := c.Next(ctx)
	if err != nil {
		return err
	}
	if m.Command != 0xa0 || len(m.Body) != 8 || binary.LittleEndian.Uint64(m.Body) != 11 {
		return errors.New("invalid initialization")
	}
	if err = c.Respond(ctx, m.Command, m.Sub, 0x140, 0, nil); err != nil {
		return err
	}
	m, err = c.Next(ctx)
	if err != nil {
		return err
	}
	if m.Command != 0xb2 || len(m.Body) != 8 || binary.LittleEndian.Uint32(m.Body) != 1 {
		return errors.New("invalid catalogue request")
	}
	if err = c.Respond(ctx, m.Command, m.Sub, 0x140, 0, h.Fixture.Metadata); err != nil {
		return err
	}
	m, err = c.Next(ctx)
	if err != nil {
		return err
	}
	if m.Command != 0xb5 || len(m.Body) != 24 {
		return errors.New("invalid registry request")
	}
	if err = c.Respond(ctx, m.Command, m.Sub, 0x140, 1, nil); err != nil {
		return err
	} // optional registry unavailable
	m, err = c.Next(ctx)
	if err != nil {
		return err
	}
	if m.Command != 0xb2 || len(m.Body) != 8 || binary.LittleEndian.Uint32(m.Body) != 2 || binary.LittleEndian.Uint32(m.Body[4:]) != EntryID {
		return errors.New("invalid entry request")
	}
	if err = c.Respond(ctx, m.Command, m.Sub, 0x140, 0, nil); err != nil {
		return err
	}
	for _, file := range []struct {
		name string
		data []byte
	}{{"sce_sys/param.sfo", h.Fixture.Files["sce_sys/param.sfo"]}, {h.Fixture.Leaf, h.Fixture.OpaqueImage}} {
		if err = c.Send(ctx, fileHeader(false, h.Fixture.RemotePath()+file.name, int64(len(file.data)))); err != nil {
			return err
		}
		if err = c.Send(ctx, file.data); err != nil {
			return err
		}
	}
	return c.Send(ctx, fileHeader(true, "", 0))
}

func request(ctx context.Context, c *ps5.DTChannel, command byte, body []byte) (ps5.DTMessage, error) {
	identity, e := c.Request(ctx, command, body)
	if e != nil {
		return ps5.DTMessage{}, e
	}
	return c.Response(ctx, command, identity)
}

// ReceiveReturn drives the established reverse transfer as the synthetic PS5.
// Acknowledged changes only after all exact file lengths, final descriptor,
// data 0xb3 and command 0x94 have succeeded.
func (h *Host) ReceiveReturn(ctx context.Context) error {
	command, e := dial(ctx, h.peer(), h.peerControlPort())
	if e != nil {
		return e
	}
	defer command.Close()
	id, e := command.Request(ctx, 0x91, h.powerBody())
	if e != nil {
		return e
	}
	m, e := command.Response(ctx, 0x91, id)
	if e != nil || m.Result != 33 {
		return fmt.Errorf("power interim: result=%d err=%v", m.Result, e)
	}
	m, e = command.Response(ctx, 0x91, id)
	if e != nil || m.Result != 0 || len(m.Body) < 72 {
		return fmt.Errorf("power response: result=%d err=%v", m.Result, e)
	}
	data, e := dial(ctx, h.peer(), h.peerDataPort())
	if e != nil {
		return e
	}
	defer data.Close()
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, 11)
	initializeID, e := data.Request(ctx, 0xa0, b)
	if e != nil {
		return fmt.Errorf("initialize return request: %w", e)
	}
	for attempt := 0; attempt < 7; attempt++ {
		m, e = data.Response(ctx, 0xa0, initializeID)
		if e != nil {
			return e
		}
		if m.Result == 0 {
			break
		}
		if m.Result != 0x23 {
			return fmt.Errorf("initialize return: %d", m.Result)
		}
		if attempt == 6 {
			return errors.New("return not ready")
		}
	}
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body, 1)
	m, e = request(ctx, data, 0xb2, body)
	if e != nil || m.Result != 0 || len(m.Body) < 100 {
		return fmt.Errorf("return catalogue: %v", e)
	}
	binary.LittleEndian.PutUint32(body, 2)
	binary.LittleEndian.PutUint32(body[4:], EntryID)
	m, e = request(ctx, data, 0xb2, body)
	if e != nil || m.Result != 0 {
		return fmt.Errorf("return entry: %v", e)
	}
	returned := map[string][]byte{}
	for {
		header, err := data.Receive(ctx)
		if err != nil {
			return err
		}
		if len(header) != 1304 || binary.LittleEndian.Uint32(header) != 0x35504647 {
			return errors.New("invalid returned descriptor")
		}
		if header[274] == 1 {
			break
		}
		size := binary.LittleEndian.Uint64(header[240:248])
		if size > 16<<20 {
			return errors.New("test result too large")
		}
		name := string(bytes.SplitN(header[276:1300], []byte{0}, 2)[0])
		if !strings.HasPrefix(name, h.Fixture.RemotePath()) {
			return errors.New("return escaped selected slot")
		}
		var content []byte
		for uint64(len(content)) < size {
			part, err := data.Receive(ctx)
			if err != nil {
				return err
			}
			if len(part) == 0 || uint64(len(content)+len(part)) > size {
				return errors.New("returned content length mismatch")
			}
			content = append(content, part...)
		}
		returned[name] = content
	}
	if len(returned) != 2 {
		return errors.New("return omitted an original companion file")
	}
	if !bytes.Equal(returned[h.Fixture.RemotePath()+"sce_sys/param.sfo"], h.Fixture.Files["sce_sys/param.sfo"]) {
		return errors.New("return changed original companion SFO")
	}
	if _, err := unwrapOpaque(returned[h.Fixture.RemotePath()+h.Fixture.Leaf]); err != nil {
		return err
	}
	m, e = request(ctx, data, 0xb3, nil)
	if e != nil || m.Result != 0 {
		return fmt.Errorf("data completion failed: %v", e)
	}
	// Set this immediately before the last acknowledgement so a racing service
	// receipt can only follow a peer that actually consumed every transferred byte.
	h.mu.Lock()
	h.Returned = returned
	h.Acknowledged = true
	h.mu.Unlock()
	m, e = request(ctx, command, 0x94, nil)
	if e != nil || m.Result != 0 {
		return fmt.Errorf("console completion failed: %v", e)
	}
	return nil
}

func (h *Host) WasAcknowledged() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.Acknowledged }
