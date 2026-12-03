// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// vtls is the TCP carrier that looks like TLS 1.3. After the hello exchange,
// each dvx frame is one TLS application-data record: a 5-byte record header
// and a body of a 2-byte masked length, then the frame. The length is masked
// with a keystream from the session so the real frame sizes are not a pattern
// on the wire; the record length in the TLS header is the true wire length, as
// a real record's is.
//
// vtls implements dvx.Carrier. One TCP connection carries one dvx session's
// frames; the dialler opens a fresh connection per session, the listener makes
// one per authenticated peer.

// vtlsConn wraps a TCP connection as a dvx carrier.
type vtlsConn struct {
	name string
	raw  net.Conn
	mask maskPair

	recvMu sync.Mutex
	recv   func(frame []byte, src any)
	src    any

	closed chan struct{}
	once   sync.Once
	up     atomic.Bool
}

func newVTLSConn(name string, raw net.Conn, mask maskPair, src any) *vtlsConn {
	c := &vtlsConn{name: name, raw: raw, mask: mask, src: src, closed: make(chan struct{})}
	c.up.Store(true)
	return c
}

func (c *vtlsConn) Name() string { return c.name }

func (c *vtlsConn) Start(recv func(frame []byte, src any)) error {
	c.recvMu.Lock()
	c.recv = recv
	c.recvMu.Unlock()
	go c.readLoop()
	return nil
}

func (c *vtlsConn) Send(frame []byte) error {
	select {
	case <-c.closed:
		return net.ErrClosed
	default:
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(frame)))
	c.mask.send.apply(hdr[:]) // mask only the length; the frame body is already AEAD ciphertext
	rec := record(recAppData, tls13, append(hdr[:], frame...))
	_, err := c.raw.Write(rec)
	if err != nil {
		c.Close()
	}
	return err
}

func (c *vtlsConn) readLoop() {
	defer c.Close()
	br := newRecordReader(c.raw)
	for {
		payload, ok := br.next()
		if !ok {
			return
		}
		if len(payload) < 2 {
			continue // keep-alive or warning-sized record; ignore
		}
		hdr := []byte{payload[0], payload[1]}
		c.mask.recv.apply(hdr)
		n := int(binary.BigEndian.Uint16(hdr))
		if 2+n > len(payload) {
			return // length does not fit the record: a corrupt or foreign peer
		}
		c.recvMu.Lock()
		recv := c.recv
		c.recvMu.Unlock()
		if recv != nil {
			recv(append([]byte{}, payload[2:2+n]...), c.src)
		}
	}
}

func (c *vtlsConn) SetPeer(any) {}

func (c *vtlsConn) Up() bool {
	select {
	case <-c.closed:
		return false
	default:
		return c.up.Load()
	}
}

func (c *vtlsConn) Close() error {
	c.once.Do(func() {
		c.up.Store(false)
		close(c.closed)
		c.raw.Close()
	})
	return nil
}

// recordReader reads whole TLS records off a stream.
type recordReader struct {
	r   io.Reader
	buf []byte
}

func newRecordReader(r io.Reader) *recordReader { return &recordReader{r: r} }

func (rr *recordReader) next() ([]byte, bool) {
	var hdr [5]byte
	if _, err := io.ReadFull(rr.r, hdr[:]); err != nil {
		return nil, false
	}
	n := int(hdr[3])<<8 | int(hdr[4])
	if n > maxRecord {
		return nil, false
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(rr.r, body); err != nil {
		return nil, false
	}
	return body, true
}

// ---------------------------------------------------------------- dialler

// vtlsParams is what a dialler needs for the hello.
type vtlsParams struct {
	serverName string
	serverPub  [32]byte
	keyTag     [3]byte
	psk        []byte
}

// vtlsDialer is the relay-side vtls carrier. It implements dvx.Carrier: Start
// returns at once and a background goroutine keeps a vtls connection up,
// redialling with back-off, so a slow or refused server never blocks the dvx
// handshake. Up reports whether a connection is live.
type vtlsDialer struct {
	name string
	addr string
	p    vtlsParams

	recvMu sync.Mutex
	recv   func(frame []byte, src any)

	conn   atomic.Pointer[vtlsConn]
	closed chan struct{}
	once   sync.Once
}

func newVTLSDialer(name, addr string, p vtlsParams) *vtlsDialer {
	return &vtlsDialer{name: name, addr: addr, p: p, closed: make(chan struct{})}
}

func (d *vtlsDialer) Name() string { return d.name }

func (d *vtlsDialer) Start(recv func(frame []byte, src any)) error {
	d.recvMu.Lock()
	d.recv = recv
	d.recvMu.Unlock()
	go d.loop()
	return nil
}

func (d *vtlsDialer) loop() {
	wait := time.Second
	for {
		select {
		case <-d.closed:
			return
		default:
		}
		conn, err := d.dialOnce()
		if err != nil {
			select {
			case <-d.closed:
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, 30*time.Second)
			continue
		}
		wait = time.Second
		d.conn.Store(conn)
		<-conn.closed
		d.conn.Store(nil)
		select {
		case <-d.closed:
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// dialOnce opens one vtls connection and does the hello exchange.
func (d *vtlsDialer) dialOnce() (*vtlsConn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var dl net.Dialer
	raw, err := dl.DialContext(ctx, "tcp", d.addr)
	if err != nil {
		return nil, err
	}
	hello, ck, err := buildClientHello(d.p.serverName, d.p.serverPub, d.p.keyTag, d.p.psk, time.Now())
	if err != nil {
		raw.Close()
		return nil, err
	}
	raw.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := raw.Write(hello); err != nil {
		raw.Close()
		return nil, err
	}
	// Read and drop the server's TLS flight (ServerHello, CCS, one record):
	// it carries no data, only the look.
	rr := newRecordReader(raw)
	for i := 0; i < 3; i++ {
		if _, ok := rr.next(); !ok {
			raw.Close()
			return nil, io.ErrUnexpectedEOF
		}
	}
	raw.SetDeadline(time.Time{})
	shared, err := x25519Shared(ck.x25519, d.p.serverPub)
	if err != nil {
		raw.Close()
		return nil, err
	}
	d.recvMu.Lock()
	recv := d.recv
	d.recvMu.Unlock()
	conn := newVTLSConn(d.name, raw, newMaskPair(shared, d.p.psk, true), nil)
	conn.Start(recv)
	return conn, nil
}

func (d *vtlsDialer) Send(frame []byte) error {
	conn := d.conn.Load()
	if conn == nil {
		return net.ErrClosed
	}
	return conn.Send(frame)
}

func (d *vtlsDialer) SetPeer(any) {}

func (d *vtlsDialer) Up() bool {
	select {
	case <-d.closed:
		return false
	default:
	}
	c := d.conn.Load()
	return c != nil && c.Up()
}

func (d *vtlsDialer) Close() error {
	d.once.Do(func() { close(d.closed) })
	if c := d.conn.Load(); c != nil {
		c.Close()
	}
	return nil
}
