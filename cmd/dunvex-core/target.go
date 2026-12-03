// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bufio"
	"net"
	"strings"
	"time"
)

// serveTarget is the far end of a tunnel stream: it reads the one-line
// host:port the client wrote, dials it, and splices the two. This is the
// "server dials targets" side of both engines.
func serveTarget(stream net.Conn) {
	defer stream.Close()
	stream.SetReadDeadline(time.Now().Add(15 * time.Second))
	br := bufio.NewReader(stream)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	stream.SetReadDeadline(time.Time{})
	target := strings.TrimSpace(line)
	if target == "" {
		return
	}
	up, err := net.DialTimeout("tcp", target, 15*time.Second)
	if err != nil {
		return
	}
	defer up.Close()
	// Any bytes the reader already buffered past the newline go first.
	if n := br.Buffered(); n > 0 {
		b := make([]byte, n)
		br.Read(b)
		up.Write(b)
	}
	pipe(stream, up)
}
