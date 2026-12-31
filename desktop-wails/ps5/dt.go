package ps5

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	dtHeaderSize       = 24
	dtHandshakeSize    = 64
	dtMaxRecordSize    = 0x400000
	dtVersionPairing   = 0x130
	dtBodyChunkSize    = 0x200000
	dtMaxBodySize      = 64 * 1024 * 1024
	dtHandshakeTimeout = 30 * time.Second
)

var (
	errDTInvalidRecord = errors.New("dt invalid record")
	errDTAuth          = errors.New("dt authentication failed")
)

// DeriveKeys returns 40 bytes: key1 (16), key2 (16), nonce1 (4), nonce2 (4).
// The personal save service currently answers this via the ppr_derive job.
type DeriveKeys func(ctx context.Context, clientValue, serverValue []byte) ([]byte, error)

type dtRecordCodec struct {
	aead        cipher.AEAD
	noncePrefix [4]byte
}

func newDTRecordCodec(key, nonce []byte) (*dtRecordCodec, error) {
	if len(key) != 16 || len(nonce) != 4 {
		return nil, fmt.Errorf("dt invalid codec key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	codec := &dtRecordCodec{aead: aead}
	copy(codec.noncePrefix[:], nonce)
	return codec, nil
}

func (c *dtRecordCodec) nonce(sequence uint64) [12]byte {
	var nonce [12]byte
	copy(nonce[:4], c.noncePrefix[:])
	binary.LittleEndian.PutUint64(nonce[4:], sequence)
	return nonce
}

func (c *dtRecordCodec) encode(sequence uint64, plain []byte) ([]byte, error) {
	if len(plain)+16 > dtMaxRecordSize {
		return nil, errDTInvalidRecord
	}
	count := 16 - len(plain)%16
	padded := make([]byte, len(plain)+count)
	copy(padded, plain)
	padded[len(padded)-1] = byte(count)
	header := make([]byte, dtHeaderSize)
	binary.LittleEndian.PutUint64(header[0:8], 8)
	binary.LittleEndian.PutUint64(header[8:16], sequence)
	binary.LittleEndian.PutUint64(header[16:24], uint64(len(padded)))
	nonce := c.nonce(sequence)
	sealed := c.aead.Seal(nil, nonce[:], padded, header)
	out := make([]byte, 0, len(header)+len(sealed))
	out = append(out, header...)
	out = append(out, sealed...)
	return out, nil
}

func (c *dtRecordCodec) decode(sequence uint64, header, encrypted []byte) ([]byte, error) {
	if len(header) != dtHeaderSize {
		return nil, errDTInvalidRecord
	}
	length := binary.LittleEndian.Uint64(header[16:24])
	if binary.LittleEndian.Uint64(header[0:8]) != 8 ||
		binary.LittleEndian.Uint64(header[8:16]) != sequence ||
		length > dtMaxRecordSize || length < 16 || length%16 != 0 ||
		uint64(len(encrypted))-16 != length {
		return nil, errDTInvalidRecord
	}
	nonce := c.nonce(sequence)
	padded, err := c.aead.Open(nil, nonce[:], encrypted, header)
	if err != nil {
		return nil, errDTAuth
	}
	if len(padded) == 0 {
		return nil, errDTInvalidRecord
	}
	count := int(padded[len(padded)-1])
	if count < 1 || count > 16 || count > len(padded) {
		return nil, errDTInvalidRecord
	}
	for _, value := range padded[len(padded)-count : len(padded)-1] {
		if value != 0 {
			return nil, errDTInvalidRecord
		}
	}
	return padded[:len(padded)-count], nil
}

// DTChannel is the encrypted command channel used by PS5 data transfer. It is
// exported so the pairing flow and later save transfer can share the same
// framing and authentication implementation.
type DTChannel struct {
	conn            net.Conn
	sendCodec       *dtRecordCodec
	receiveCodec    *dtRecordCodec
	version         uint16
	sendSequence    uint64
	receiveSequence uint64
	sub             byte
	writeMu         sync.Mutex
	stopWatch       chan struct{}
	closeOnce       sync.Once
}

func newDTChannel(ctx context.Context, conn net.Conn, sendCodec, receiveCodec *dtRecordCodec, version uint16) *DTChannel {
	channel := &DTChannel{
		conn:         conn,
		sendCodec:    sendCodec,
		receiveCodec: receiveCodec,
		version:      version,
		sub:          1,
		stopWatch:    make(chan struct{}),
	}
	go func() {
		select {
		case <-ctx.Done():
			_ = channel.Close()
		case <-channel.stopWatch:
		}
	}()
	return channel
}

type DTMessage struct {
	Command byte
	Sub     byte
	Version uint16
	Result  uint32
	Body    []byte
}

// Next reads one command frame and its complete body, reassembling body records
// sent in 2 MiB chunks.
func (c *DTChannel) Next(ctx context.Context) (DTMessage, error) {
	header, err := c.Receive(ctx)
	if err != nil {
		return DTMessage{}, err
	}
	if len(header) != 16 {
		return DTMessage{}, errDTInvalidRecord
	}
	message := DTMessage{
		Command: header[0],
		Sub:     header[1],
		Result:  binary.LittleEndian.Uint32(header[4:8]),
		Version: binary.LittleEndian.Uint16(header[2:4]),
	}
	size := binary.LittleEndian.Uint64(header[8:16])
	if size > dtMaxBodySize {
		return DTMessage{}, errDTInvalidRecord
	}
	if size > 0 {
		message.Body = make([]byte, 0, int(size))
		for uint64(len(message.Body)) < size {
			part, err := c.Receive(ctx)
			if err != nil {
				return DTMessage{}, err
			}
			if len(part) == 0 || uint64(len(message.Body))+uint64(len(part)) > size {
				return DTMessage{}, errDTInvalidRecord
			}
			message.Body = append(message.Body, part...)
		}
	}
	return message, nil
}

// Respond sends a command frame with its body split into transfer records.
func (c *DTChannel) Respond(ctx context.Context, command, sub byte, version uint16, result uint32, body []byte) error {
	if len(body) > dtMaxBodySize {
		return errDTInvalidRecord
	}
	header := make([]byte, 16)
	header[0] = command
	header[1] = sub
	binary.LittleEndian.PutUint16(header[2:4], version)
	binary.LittleEndian.PutUint32(header[4:8], result)
	binary.LittleEndian.PutUint64(header[8:16], uint64(len(body)))
	if err := c.Send(ctx, header); err != nil {
		return err
	}
	for offset := 0; offset < len(body); offset += dtBodyChunkSize {
		end := offset + dtBodyChunkSize
		if end > len(body) {
			end = len(body)
		}
		if err := c.Send(ctx, body[offset:end]); err != nil {
			return err
		}
	}
	return nil
}

// Request sends a command and returns its identity byte for Response.
func (c *DTChannel) Request(ctx context.Context, command byte, body []byte) (byte, error) {
	identity := c.sub
	c.sub++
	if err := c.Respond(ctx, command, identity, c.version, 0, body); err != nil {
		return 0, err
	}
	return identity, nil
}

// Response reads the next command frame and requires the requested command and
// identity.
func (c *DTChannel) Response(ctx context.Context, command, identity byte) (DTMessage, error) {
	message, err := c.Next(ctx)
	if err != nil {
		return DTMessage{}, err
	}
	if message.Command != command || message.Sub != identity {
		return DTMessage{}, errDTInvalidRecord
	}
	return message, nil
}

func (c *DTChannel) Close() error {
	var err error
	c.closeOnce.Do(func() {
		close(c.stopWatch)
		err = c.conn.Close()
	})
	return err
}

func writeAll(conn net.Conn, data []byte) error {
	for len(data) > 0 {
		n, err := conn.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
		data = data[n:]
	}
	return nil
}

func (c *DTChannel) Send(ctx context.Context, plain []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	sequence := c.sendSequence
	record, err := c.sendCodec.encode(sequence, plain)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(deadline)
	}
	if err := writeAll(c.conn, record); err != nil {
		return err
	}
	c.sendSequence++
	return nil
}

func (c *DTChannel) Receive(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetReadDeadline(deadline)
	}
	header := make([]byte, dtHeaderSize)
	if _, err := io.ReadFull(c.conn, header); err != nil {
		return nil, err
	}
	length := binary.LittleEndian.Uint64(header[16:24])
	if binary.LittleEndian.Uint64(header[0:8]) != 8 ||
		binary.LittleEndian.Uint64(header[8:16]) != c.receiveSequence ||
		length < 16 || length > dtMaxRecordSize || length%16 != 0 {
		return nil, errDTInvalidRecord
	}
	encrypted := make([]byte, int(length)+16)
	if _, err := io.ReadFull(c.conn, encrypted); err != nil {
		return nil, err
	}
	plain, err := c.receiveCodec.decode(c.receiveSequence, header, encrypted)
	if err != nil {
		return nil, err
	}
	c.receiveSequence++
	return plain, nil
}

func randomHandshakeNonce() ([]byte, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return nil, err
	}
	return value, nil
}

func handshakePrefix(value []byte) []byte {
	packet := make([]byte, dtHandshakeSize)
	copy(packet, value)
	return packet
}

func dtCodecs(keys []byte, server bool) (send, receive *dtRecordCodec, err error) {
	if len(keys) != 40 {
		return nil, nil, fmt.Errorf("dt invalid derived key length")
	}
	first, err := newDTRecordCodec(keys[0:16], keys[32:36])
	if err != nil {
		return nil, nil, err
	}
	second, err := newDTRecordCodec(keys[16:32], keys[36:40])
	if err != nil {
		return nil, nil, err
	}
	if server {
		return second, first, nil
	}
	return first, second, nil
}

// ProtocolVersion derives the negotiation byte used in PS5 command headers
// from the discovery firmware (for example 14220000 -> 0x140).
func ProtocolVersion(firmware string) (uint16, error) {
	firmware = strings.TrimSpace(strings.ToLower(firmware))
	if !firmwarePattern.MatchString(firmware) {
		return 0, fmt.Errorf("dt invalid firmware")
	}
	value, err := strconv.ParseUint(firmware[:2]+"0", 16, 16)
	if err != nil {
		return 0, fmt.Errorf("dt invalid firmware")
	}
	return uint16(value), nil
}

func contextWatch(ctx context.Context, conn net.Conn) func() {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	return func() { close(done) }
}

// AcceptDT performs the server side of the DT handshake and returns a channel
// whose first (empty) client record has already been validated.
func AcceptDT(ctx context.Context, conn net.Conn, derive DeriveKeys, sendFirst bool) (*DTChannel, error) {
	if derive == nil {
		return nil, fmt.Errorf("dt derive callback is required")
	}
	stopHandshake := contextWatch(ctx, conn)
	handshakeDone := false
	defer func() {
		if !handshakeDone {
			_ = conn.Close()
		}
		stopHandshake()
	}()
	serverValue, err := randomHandshakeNonce()
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(dtHandshakeTimeout))
	if sendFirst {
		if err := writeAll(conn, handshakePrefix(serverValue)); err != nil {
			return nil, err
		}
	}
	clientPacket := make([]byte, dtHandshakeSize)
	if _, err := io.ReadFull(conn, clientPacket); err != nil {
		return nil, err
	}
	if !sendFirst {
		if err := writeAll(conn, handshakePrefix(serverValue)); err != nil {
			return nil, err
		}
	}
	keys, err := derive(ctx, clientPacket[:16], serverValue)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sendCodec, receiveCodec, err := dtCodecs(keys, true)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	channel := newDTChannel(ctx, conn, sendCodec, receiveCodec, dtVersionPairing)
	handshakeDone = true
	first, err := channel.Receive(ctx)
	if err != nil {
		_ = channel.Close()
		return nil, err
	}
	if len(first) != 0 {
		_ = channel.Close()
		return nil, errDTInvalidRecord
	}
	// The channel now owns the connection; keep the context watch installed by
	// newDTChannel rather than the temporary handshake watcher.
	// (The deferred stopHandshake has already been satisfied by handshakeDone.)
	return channel, nil
}

// DialDT connects a client-side encrypted channel. It is used by pairing tests
// now and by the later transfer implementation.
func DialDT(ctx context.Context, host string, port int, derive DeriveKeys) (*DTChannel, error) {
	return DialDTVersion(ctx, host, port, derive, dtVersionPairing)
}

// DialDTVersion connects a client-side encrypted channel with the PS5 command
// protocol version chosen by the caller.
func DialDTVersion(ctx context.Context, host string, port int, derive DeriveKeys, version uint16) (*DTChannel, error) {
	return DialDTVersionWithNetwork(ctx, host, port, derive, version, NetworkProfile{})
}

func DialDTVersionWithNetwork(ctx context.Context, host string, port int, derive DeriveKeys, version uint16, profile NetworkProfile) (*DTChannel, error) {
	if derive == nil {
		return nil, fmt.Errorf("dt derive callback is required")
	}
	conn, err := profile.dial(ctx, "tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	return ConnectDT(ctx, conn, derive, version)
}

// ConnectDT runs the client side of the DT handshake over an already connected
// socket. The socket becomes owned by the returned channel.
func ConnectDT(ctx context.Context, conn net.Conn, derive DeriveKeys, version uint16) (*DTChannel, error) {
	if derive == nil {
		_ = conn.Close()
		return nil, fmt.Errorf("dt derive callback is required")
	}
	stopHandshake := contextWatch(ctx, conn)
	handshakeDone := false
	defer func() {
		if !handshakeDone {
			_ = conn.Close()
		}
		stopHandshake()
	}()
	clientValue, err := randomHandshakeNonce()
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(dtHandshakeTimeout))
	if err := writeAll(conn, handshakePrefix(clientValue)); err != nil {
		return nil, err
	}
	serverPacket := make([]byte, dtHandshakeSize)
	if _, err := io.ReadFull(conn, serverPacket); err != nil {
		return nil, err
	}
	keys, err := derive(ctx, clientValue, serverPacket[:16])
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sendCodec, receiveCodec, err := dtCodecs(keys, false)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	channel := newDTChannel(ctx, conn, sendCodec, receiveCodec, version)
	handshakeDone = true
	if err := channel.Send(ctx, nil); err != nil {
		_ = channel.Close()
		return nil, err
	}
	return channel, nil
}
