// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
)

// opener opens one tunnel stream to the far end (nox.Server.Open or
// velox.Client.Open). The SOCKS5 and forward servers run over it.
type opener func() (net.Conn, error)

// serveSOCKS runs a minimal SOCKS5 server on addr: every CONNECT is carried
// over a fresh tunnel stream, which the far end connects to the requested
// host. No authentication (it listens on loopback for local apps). The first
// line printed is the address, so a caller can read it.
func serveSOCKS(addr string, open opener) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("socks5 listening on %s\n", ln.Addr())
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go socksHandle(c, open)
	}
}

func socksHandle(c net.Conn, open opener) {
	defer c.Close()
	host, err := socksHandshake(c)
	if err != nil {
		return
	}
	stream, err := open()
	if err != nil {
		// 0x01 general failure
		c.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer stream.Close()
	// Tell the far end where to connect: a one-line host:port, newline-ended.
	if _, err := stream.Write([]byte(host + "\n")); err != nil {
		c.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	// Success reply (bound address is ignored by clients).
	c.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	pipe(c, stream)
}

// socksHandshake does the SOCKS5 greeting and reads the CONNECT target.
func socksHandshake(c net.Conn) (string, error) {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(c, hdr); err != nil {
		return "", err
	}
	if hdr[0] != 0x05 {
		return "", fmt.Errorf("not socks5")
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return "", err
	}
	if _, err := c.Write([]byte{0x05, 0x00}); err != nil { // no auth
		return "", err
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil {
		return "", err
	}
	if req[1] != 0x01 { // only CONNECT
		c.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return "", fmt.Errorf("only CONNECT is supported")
	}
	var host string
	switch req[3] {
	case 0x01: // IPv4
		b := make([]byte, 4)
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		host = net.IP(b).String()
	case 0x03: // domain
		l := make([]byte, 1)
		if _, err := io.ReadFull(c, l); err != nil {
			return "", err
		}
		b := make([]byte, l[0])
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		host = string(b)
	case 0x04: // IPv6
		b := make([]byte, 16)
		if _, err := io.ReadFull(c, b); err != nil {
			return "", err
		}
		host = net.IP(b).String()
	default:
		return "", fmt.Errorf("bad address type")
	}
	pb := make([]byte, 2)
	if _, err := io.ReadFull(c, pb); err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(pb)))), nil
}

// serveForward carries every connection to addr over a tunnel stream aimed at a
// fixed target. Useful for a single service without a SOCKS-aware client.
func serveForward(addr, target string, open opener) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("forward %s → %s\n", ln.Addr(), target)
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			stream, err := open()
			if err != nil {
				return
			}
			defer stream.Close()
			if _, err := stream.Write([]byte(target + "\n")); err != nil {
				return
			}
			pipe(c, stream)
		}()
	}
}

func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() { io.Copy(a, b); done <- struct{}{} }()
	go func() { io.Copy(b, a); done <- struct{}{} }()
	<-done
}
