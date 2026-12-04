package warp

import (
	"context"
	"strings"
)

// RegisterWireGuard registers a WARP device that stays on WireGuard: the
// device of one user's app, for an entry network in front of this server
// (Register goes on to MASQUE, which ends WireGuard for the device).
func (c *Client) RegisterWireGuard(ctx context.Context) (*Account, error) {
	return c.registerWireGuard(ctx)
}

// MasquePeerBase64 is Cloudflare's MASQUE public key as base64 DER, without
// the PEM lines: the form mihomo's masque proxy reads.
func (a *Account) MasquePeerBase64() string {
	var b strings.Builder
	for _, line := range strings.Split(a.MasquePeer, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "-----") {
			continue
		}
		b.WriteString(line)
	}
	return b.String()
}
