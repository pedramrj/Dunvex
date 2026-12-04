package cdn

// Cloudflare Tunnel and Workers, for the entry networks that put Cloudflare in
// front of the server (internal/server/entrycf.go): a tunnel that cloudflared
// keeps open from the server, and a Worker that relays to it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"strings"
)

// TunnelSuffix ends the name every tunnel answers at.
const TunnelSuffix = ".cfargotunnel.com"

// ZoneAccount is the account a zone belongs to.
func (c *Cloudflare) ZoneAccount(ctx context.Context, zone string) (string, error) {
	var z struct {
		Account struct {
			ID string `json:"id"`
		} `json:"account"`
	}
	if err := c.call(ctx, "GET", "/zones/"+zone, nil, &z); err != nil {
		return "", err
	}
	if z.Account.ID == "" {
		return "", errors.New("Cloudflare did not say which account the zone is in")
	}
	return z.Account.ID, nil
}

// FirstAccount is the first account the token can use (a workers.dev address
// needs no zone).
func (c *Cloudflare) FirstAccount(ctx context.Context) (string, error) {
	var as []struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, "GET", "/accounts?per_page=5", nil, &as); err != nil {
		return "", err
	}
	if len(as) == 0 {
		return "", errors.New("the token can see no Cloudflare account")
	}
	return as[0].ID, nil
}

// CreateTunnel makes a tunnel whose settings stay on the server (config_src
// local: its routes are cloudflared's own file) and returns its id. secret is
// the base64 of 32 random bytes; cloudflared proves the tunnel with it.
func (c *Cloudflare) CreateTunnel(ctx context.Context, account, name, secret string) (string, error) {
	var t struct {
		ID string `json:"id"`
	}
	err := c.call(ctx, "POST", "/accounts/"+account+"/cfd_tunnel", map[string]any{"name": name, "tunnel_secret": secret, "config_src": "local"}, &t)
	if err != nil {
		return "", err
	}
	if t.ID == "" {
		return "", errors.New("Cloudflare made no tunnel")
	}
	return t.ID, nil
}

// TunnelExists reports whether the tunnel is still in the account (an owner
// can delete it in Cloudflare's dashboard).
func (c *Cloudflare) TunnelExists(ctx context.Context, account, id string) (bool, error) {
	var t struct {
		ID        string  `json:"id"`
		DeletedAt *string `json:"deleted_at"`
	}
	err := c.call(ctx, "GET", "/accounts/"+account+"/cfd_tunnel/"+id, nil, &t)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == 404 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return t.ID != "" && t.DeletedAt == nil, nil
}

// PointTunnel makes name a proxied CNAME of the tunnel. A record that points
// at another tunnel is moved; one that points anywhere else stays, and the
// error says so (the tunnel wants a name of its own).
func (c *Cloudflare) PointTunnel(ctx context.Context, name, tunnel string) error {
	z, err := c.FindZone(ctx, name)
	if err != nil {
		return err
	}
	rs, err := c.Records(ctx, z.ID, name)
	if err != nil {
		return err
	}
	target := tunnel + TunnelSuffix
	for _, r := range rs {
		switch {
		case r.Type == "CNAME" && strings.EqualFold(r.Content, target):
			if r.Proxied {
				return nil
			}
			return c.call(ctx, "PATCH", "/zones/"+z.ID+"/dns_records/"+r.ID, map[string]any{"proxied": true}, nil)
		case r.Type == "CNAME" && strings.HasSuffix(strings.ToLower(r.Content), TunnelSuffix):
			return c.call(ctx, "PATCH", "/zones/"+z.ID+"/dns_records/"+r.ID, map[string]any{"content": target, "proxied": true}, nil)
		case r.Type == "A" || r.Type == "AAAA" || r.Type == "CNAME":
			return fmt.Errorf("%s already points elsewhere (%s %s): give the tunnel a name of its own, such as tunnel.%s", name, r.Type, r.Content, z.Name)
		}
	}
	return c.call(ctx, "POST", "/zones/"+z.ID+"/dns_records", Record{Type: "CNAME", Name: name, Content: target, Proxied: true, TTL: 1, Comment: "Dunvex tunnel"}, nil)
}

// PutWorker uploads a Worker script (an ES module) under name. Its
// compatibility date must stay 2024-09-02 or later: before that a Worker's
// fetch drops the port, and the relay reaches protocols on 2053 to 8443.
func (c *Cloudflare) PutWorker(ctx context.Context, account, name, script string) error {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	meta, _ := json.Marshal(map[string]any{"main_module": "worker.js", "compatibility_date": "2025-01-01"})
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="metadata"`)
	h.Set("Content-Type", "application/json")
	w, _ := mw.CreatePart(h)
	w.Write(meta)
	h = textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="worker.js"; filename="worker.js"`)
	h.Set("Content-Type", "application/javascript+module")
	w, _ = mw.CreatePart(h)
	io.WriteString(w, script)
	mw.Close()
	return c.send(ctx, "PUT", "/accounts/"+account+"/workers/scripts/"+name, mw.FormDataContentType(), &b, nil)
}

// WorkersDev turns on the script's workers.dev address and returns it.
func (c *Cloudflare) WorkersDev(ctx context.Context, account, name string) (string, error) {
	var sd struct {
		Subdomain string `json:"subdomain"`
	}
	if err := c.call(ctx, "GET", "/accounts/"+account+"/workers/subdomain", nil, &sd); err != nil || sd.Subdomain == "" {
		return "", errors.New("the Cloudflare account has no workers.dev name yet: open Workers & Pages in Cloudflare's dashboard once, or give the relay a domain of your own")
	}
	if err := c.call(ctx, "POST", "/accounts/"+account+"/workers/scripts/"+name+"/subdomain", map[string]any{"enabled": true, "previews_enabled": false}, nil); err != nil {
		return "", err
	}
	return name + "." + sd.Subdomain + ".workers.dev", nil
}

// WorkerDomain serves the script at host, a name in one of the account's
// zones (Cloudflare makes its record and certificate).
func (c *Cloudflare) WorkerDomain(ctx context.Context, account, zone, host, name string) error {
	return c.call(ctx, "PUT", "/accounts/"+account+"/workers/domains",
		map[string]any{"hostname": host, "service": name, "zone_id": zone, "environment": "production"}, nil)
}
