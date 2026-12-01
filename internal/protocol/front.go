package protocol

// Shared TLS ports by path: the CDN protocols (WebSocket, HTTPUpgrade, XHTTP
// and gRPC over TLS) can share one port, the panel's included. The server
// takes the TLS on that port once, with its certificate, and sends each
// request on by its path (a gRPC request by its service name) to the protocol
// listening on a loopback port without TLS. Users' configs do not change.

import (
	"strings"

	"github.com/pedramrj/dunvex/internal/store"
)

// PathRouted reports whether a protocol can share a TLS port, told apart by
// its HTTP path.
func PathRouted(p *Preset) bool {
	if p == nil || p.Engine != "xray" || p.Network != "tcp" || p.Security != "tls" {
		return false
	}
	switch p.transport {
	case "ws", "httpupgrade", "xhttp", "grpc":
		return true
	}
	return false
}

// FrontPath is the path under which requests go to inbound in: its path
// ("/abc"), or "/<service name>" for gRPC (its calls are /<service>/Tun and
// /<service>/TunMulti). "" when it has none.
func FrontPath(p *Preset, in *store.Inbound) string {
	var v string
	if p.transport == "grpc" {
		v = in.Str("serviceName")
	} else {
		v = in.Str("path")
	}
	if i := strings.IndexAny(v, "?#"); i >= 0 {
		v = v[:i] // a WebSocket path may carry ?ed=2048 for early data
	}
	v = strings.Trim(strings.TrimSpace(v), "/")
	if v == "" {
		return ""
	}
	return "/" + v
}

// FrontH2 reports whether the protocol behind the front speaks HTTP/2 (gRPC
// and XHTTP, whose streams need it), else HTTP/1.1.
func FrontH2(p *Preset) bool { return p.transport == "grpc" || p.transport == "xhttp" }

// PathMatch reports whether a request path goes to the protocol under prefix.
func PathMatch(prefix, path string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// pathsOverlap reports whether two protocols' paths would catch each other's
// requests.
func pathsOverlap(a, b string) bool { return PathMatch(a, b) || PathMatch(b, a) }

// Fronted reports whether inbound in is reached through a shared front on its
// port: a path-routed protocol on the panel's port, or one that shares its port
// with another path-routed protocol of the same server.
func Fronted(list []*store.Inbound, in *store.Inbound, panelPort int) bool {
	p := Get(in.Preset)
	if !PathRouted(p) {
		return false
	}
	if panelPort > 0 && in.Port == panelPort {
		return true
	}
	for _, o := range list {
		if o.ID != in.ID && o.Enabled && o.NodeID == in.NodeID && o.Port == in.Port && PathRouted(Get(o.Preset)) {
			return true
		}
	}
	return false
}
