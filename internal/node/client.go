package node

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/pedramrj/dunvex/internal/coremgr"
	"github.com/pedramrj/dunvex/internal/release"
)

func hostPort(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

// Client is the panel's connection to one node.
type Client struct {
	Addr        string // host:port of the agent
	Fingerprint string // pinned agent certificate
	hc          *http.Client
}

// NewClient prepares a client that presents the panel's certificate and accepts
// only the node certificate with the pinned fingerprint.
func NewClient(addr, fingerprint string, panel tls.Certificate) *Client {
	return NewClientVia(addr, fingerprint, panel, nil)
}

// NewClientVia is NewClient with its own way to open a connection to the
// node (through the node's link to the panel, when it has one); nil dials addr.
func NewClientVia(addr, fingerprint string, panel tls.Certificate, dial func(ctx context.Context, network, addr string) (net.Conn, error)) *Client {
	cfg := &tls.Config{
		Certificates:       []tls.Certificate{panel},
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // replaced by the pin below: nodes have self-signed certificates
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 || Fingerprint(raw[0]) != fingerprint {
				return errors.New("the node's certificate does not match its token")
			}
			return nil
		},
	}
	return &Client{Addr: addr, Fingerprint: fingerprint, hc: &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: cfg, ForceAttemptHTTP2: true, MaxIdleConns: 4, IdleConnTimeout: 90 * time.Second, DialContext: dial},
	}}
}

// CloseIdle drops the connections kept for reuse (after the node's link came
// or went, so the next call takes the way that works now).
func (c *Client) CloseIdle() { c.hc.CloseIdleConnections() }

// Join asks a joining node for its one-time code and its address.
func (c *Client) Join(ctx context.Context) (JoinReply, error) {
	var out JoinReply
	err := c.call(ctx, http.MethodGet, "/join", nil, nil, &out)
	return out, err
}

func (c *Client) call(ctx context.Context, method, path string, body any, header map[string]string, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+c.Addr+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s", e.Error)
		}
		return fmt.Errorf("node answered %s", res.Status)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Pair hands the node the one-time secret; the node then answers only us.
func (c *Client) Pair(ctx context.Context, secret string) error {
	return c.call(ctx, http.MethodPost, "/pair", nil, map[string]string{"X-Dunvex-Secret": secret}, nil)
}

// Status asks for the node's health.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	err := c.call(ctx, http.MethodGet, "/status", nil, nil, &s)
	return s, err
}

// Push sends the node everything it should serve.
func (c *Client) Push(ctx context.Context, s State) (Status, error) {
	var st Status
	err := c.call(ctx, http.MethodPut, "/state", s, nil, &st)
	return st, err
}

// An update that broke off on the way. ErrNotSent: the node never got it, and
// runs what it ran. ErrLost: it had all it needs, and only its answer did not
// arrive, so it may run the new version by now.
var (
	ErrNotSent = errors.New("the program did not arrive")
	ErrLost    = errors.New("the answer did not arrive")
)

// whole is a body that knows whether all of it went out.
type whole struct {
	io.Reader
	sent atomic.Bool
}

func (b *whole) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err == io.EOF {
		b.sent.Store(true)
	}
	return n, err
}

func (b *whole) Close() error { return nil }

// Update sends the node a Dunvex binary (bin, with its SHA-256) or, with bin
// nil, the release version it downloads itself. The signed list of the release
// goes along: the node looks at the signature itself. It restarts afterwards.
func (c *Client) Update(ctx context.Context, bin []byte, sum, version string, l *release.List) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+c.Addr+"/update", nil)
	if err != nil {
		return "", err
	}
	var body *whole
	if bin != nil {
		body = &whole{Reader: bytes.NewReader(bin)}
		req.ContentLength = int64(len(bin))
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Dunvex-SHA256", sum)
		req.Header.Set("X-Dunvex-Version", version)
		if l != nil {
			list, sig := l.Raw()
			req.Header.Set("X-Dunvex-List", base64.StdEncoding.EncodeToString(list))
			req.Header.Set("X-Dunvex-Signature", base64.StdEncoding.EncodeToString(sig))
		}
	} else {
		b, _ := json.Marshal(map[string]string{"version": version})
		body = &whole{Reader: bytes.NewReader(b)}
		req.ContentLength = int64(len(b))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Body = body
	// a large upload to a slow server, which then fetches the new version's
	// cores: much longer than the usual calls. The server has to be done while
	// somebody still listens, and before the night is over.
	hc := &http.Client{Transport: c.hc.Transport, Timeout: 45 * time.Minute}
	within := hc.Timeout
	if end, ok := ctx.Deadline(); ok {
		within = min(within, time.Until(end))
	}
	req.Header.Set("X-Dunvex-Within", strconv.Itoa(int((within - time.Minute).Seconds())))
	res, err := hc.Do(req)
	switch {
	case err != nil && body.sent.Load():
		return "", fmt.Errorf("%w: %w", ErrLost, err)
	case err != nil:
		return "", fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	defer res.Body.Close()
	var out struct {
		Version string `json:"version"`
		Error   string `json:"error"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	if res.StatusCode != http.StatusOK {
		switch out.Error {
		case "":
			return "", fmt.Errorf("node answered %s", res.Status)
		case ErrLate.Error():
			return "", ErrLate
		}
		return "", errors.New(out.Error)
	}
	return out.Version, nil
}

// Back has the node put the version from before its update in place again.
func (c *Client) Back(ctx context.Context, why string) error {
	return c.call(ctx, http.MethodPost, "/back", map[string]string{"why": why}, nil, nil)
}

// Cores has the node fetch the cores again that it could not get before. It
// puts them into use only within the time given.
func (c *Client) Cores(ctx context.Context, within time.Duration) error {
	return c.call(ctx, http.MethodPost, "/cores", nil, map[string]string{"X-Dunvex-Within": strconv.Itoa(int(within / time.Second))}, nil)
}

// Fetch has the node fetch something from GitHub and pass it on. The answer is
// GitHub's.
func (c *Client) Fetch(ctx context.Context, what string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+c.Addr+"/fetch?url="+url.QueryEscape(what), nil)
	if err != nil {
		return nil, err
	}
	res, err := (&http.Client{Transport: c.hc.Transport}).Do(req) // as long as it takes: ctx ends it
	if err != nil {
		return nil, err
	}
	return coremgr.Passed(res)
}

// Release tells the node it no longer belongs to this panel.
func (c *Client) Release(ctx context.Context) error {
	return c.call(ctx, http.MethodPost, "/release", nil, nil, nil)
}

// Stats acknowledges batch ack and fetches the next one.
func (c *Client) Stats(ctx context.Context, ack int64) (Batch, error) {
	var b Batch
	err := c.call(ctx, http.MethodPost, "/stats", map[string]int64{"ack": ack}, nil, &b)
	return b, err
}
