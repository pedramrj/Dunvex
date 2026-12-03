// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package velox

import (
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pedramrj/dunvex/core"
	"github.com/pedramrj/dunvex/core/dvx"
)

// vtlsListener is the server abroad's side of the vtls carrier. It accepts TCP,
// reads the first record, and either hands an authenticated peer to dvx as a
// carrier or splices a stranger byte-for-byte to a real website, so a prober,
// scanner or replay sees that site's own certificate and never a tell.
//
// It is itself a dvx.Carrier and a dvx.PeerSender: dvx's responder binds it
// once and sends to whichever peer last authenticated, exactly like the
// Bridge's shared UDP socket.
type vtlsListener struct {
	name   string
	ln     net.Listener
	static [32]byte
	keyTag [3]byte
	psk    []byte
	dest   string // host:port of the real website strangers are spliced to
	replay *memReplay
	readDL time.Duration

	recvMu sync.Mutex
	recv   func(frame []byte, src any)

	mu     sync.Mutex
	peers  map[*vtlsPeer]struct{}
	closed chan struct{}
	once   sync.Once
	up     atomic.Bool
}

var errNoPeer = errors.New("velox: no such vtls peer")

// vtlsPeer is one authenticated vtls connection, a source handle for dvx.
type vtlsPeer struct {
	conn *vtlsConn
}

func (p *vtlsPeer) PeerIP() net.IP {
	if a, ok := p.conn.raw.RemoteAddr().(*net.TCPAddr); ok {
		return a.IP
	}
	return nil
}

func listenVTLS(name, bind string, static [32]byte, psk []byte, dest string) (*vtlsListener, error) {
	ln, err := net.Listen("tcp", bind)
	if err != nil {
		return nil, err
	}
	pub, err := dvx.PubFromPriv(static)
	if err != nil {
		ln.Close()
		return nil, err
	}
	l := &vtlsListener{
		name: name, ln: ln, static: static, keyTag: KeyTag(pub), psk: psk, dest: dest,
		replay: newReplay(0), readDL: 8 * time.Second, peers: map[*vtlsPeer]struct{}{}, closed: make(chan struct{}),
	}
	l.up.Store(true)
	return l, nil
}

func (l *vtlsListener) Name() string { return l.name }

func (l *vtlsListener) Start(recv func(frame []byte, src any)) error {
	l.recvMu.Lock()
	l.recv = recv
	l.recvMu.Unlock()
	go l.accept()
	return nil
}

func (l *vtlsListener) accept() {
	for {
		raw, err := l.ln.Accept()
		if err != nil {
			select {
			case <-l.closed:
				return
			default:
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go l.handle(raw)
	}
}

func (l *vtlsListener) handle(raw net.Conn) {
	raw.SetReadDeadline(time.Now().Add(l.readDL))
	first, res, done := l.readHello(raw)
	raw.SetReadDeadline(time.Time{})
	if !done {
		raw.Close()
		return
	}
	if !res.ok {
		l.splice(raw, first)
		return
	}
	// Authenticated: answer with the TLS flight, then run as a dvx carrier.
	if _, err := raw.Write(buildServerHello(res.hello.sessionID)); err != nil {
		raw.Close()
		return
	}
	shared, err := x25519ServerShared(l.static, res.hello.xShare)
	if err != nil {
		raw.Close()
		return
	}
	peer := &vtlsPeer{}
	conn := newVTLSConn(l.name, raw, newMaskPair(shared, l.psk, false), peer)
	peer.conn = conn
	l.mu.Lock()
	l.peers[peer] = struct{}{}
	l.mu.Unlock()
	l.recvMu.Lock()
	recv := l.recv
	l.recvMu.Unlock()
	conn.Start(func(frame []byte, _ any) {
		if recv != nil {
			recv(frame, peer)
		}
	})
	core.Logf("velox: a vtls peer authenticated from %s", raw.RemoteAddr())
	go func() {
		<-conn.closed
		l.mu.Lock()
		delete(l.peers, peer)
		l.mu.Unlock()
	}()
}

// readHello reads TLS records until a whole ClientHello is in hand, then
// authenticates it. first is every byte read so far (for the splice).
func (l *vtlsListener) readHello(raw net.Conn) (first []byte, res authResult, done bool) {
	buf := make([]byte, 0, 2048)
	tmp := make([]byte, 2048)
	for len(buf) < 16384 {
		res, ready := authenticate(buf, l.static, l.keyTag, l.psk, time.Now(), l.replay)
		if ready {
			return buf, res, true
		}
		n, err := raw.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
		}
		if err != nil {
			return buf, authResult{}, false
		}
	}
	return buf, authResult{ok: false}, true
}

// splice connects a stranger to the real website, replaying the bytes already
// read, so the connection is a genuine TLS session to that site.
func (l *vtlsListener) splice(raw net.Conn, first []byte) {
	defer raw.Close()
	if l.dest == "" {
		return // no decoy configured: just drop
	}
	up, err := net.DialTimeout("tcp", l.dest, 8*time.Second)
	if err != nil {
		return
	}
	defer up.Close()
	if len(first) > 0 {
		if _, err := up.Write(first); err != nil {
			return
		}
	}
	done := make(chan struct{}, 2)
	go func() { io.Copy(up, raw); done <- struct{}{} }()
	go func() { io.Copy(raw, up); done <- struct{}{} }()
	<-done
}

func (l *vtlsListener) Send(frame []byte) error { return net.ErrClosed } // peers are addressed via SendTo

// SendTo sends a frame to one authenticated peer.
func (l *vtlsListener) SendTo(frame []byte, dst any) error {
	p, ok := dst.(*vtlsPeer)
	if !ok || p == nil || p.conn == nil {
		return errNoPeer
	}
	return p.conn.Send(frame)
}

func (l *vtlsListener) SetPeer(any) {}

func (l *vtlsListener) Up() bool {
	select {
	case <-l.closed:
		return false
	default:
		return l.up.Load()
	}
}

func (l *vtlsListener) Close() error {
	l.once.Do(func() {
		l.up.Store(false)
		close(l.closed)
		l.ln.Close()
		l.mu.Lock()
		for p := range l.peers {
			p.conn.Close()
		}
		l.mu.Unlock()
	})
	return nil
}
