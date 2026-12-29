package server

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// What a CDN sees, with real Xray at both ends and a CDN of this test between
// them: it ends the TLS, as Cloudflare does, passes everything on and keeps
// what it could read. The ordinary line shows it the site; the sealed one not.
func TestWhatTheCDNSeesInRealCores(t *testing.T) {
	if os.Getenv("DUNVEX_TEST_BIN") == "" {
		t.Skip("needs DUNVEX_TEST_BIN")
	}
	const site = "secret-site.example"
	for id, reads := range map[string]bool{"vless-xhttp-tls": true, sealedLine: false} {
		t.Run(id, func(t *testing.T) {
			p := protocol.Get(id)
			if p == nil {
				t.Fatal("no such protocol")
			}
			u := &store.User{ID: 1, Name: "sara", UUID: util.UUID(), Password: "sara-pass", Enabled: true}
			cert, key, err := util.SelfSignedCert(filepath.Join(t.TempDir(), "certs"), "example.com")
			if err != nil {
				t.Fatal(err)
			}
			in := &store.Inbound{ID: 1, Preset: id, Port: testPort(t), Enabled: true, Params: protocol.Defaults(p, map[string]any{"mode": "packet-up"}, "example.com")}
			ib, err := protocol.XrayInbound(p, in, []*store.User{u}, protocol.Env{Host: "127.0.0.1", Domain: "example.com", CertFile: cert, KeyFile: key, SelfSigned: true, Listen: "127.0.0.1"})
			if err != nil {
				t.Fatal(err)
			}
			out := newExit(t)
			openWithCore(t, "xray", map[string]any{"log": map[string]any{"loglevel": "info"}, "inbounds": []any{ib},
				"outbounds": []any{map[string]any{"protocol": "socks", "settings": map[string]any{"servers": []any{map[string]any{"address": "127.0.0.1", "port": out.port}}}}}}, in.Port)

			var mu sync.Mutex
			var seen bytes.Buffer
			keep := writerFunc(func(b []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return seen.Write(b) })
			to, _ := url.Parse("https://127.0.0.1:" + strconv.Itoa(in.Port))
			cdn := httptest.NewUnstartedServer(&httputil.ReverseProxy{
				FlushInterval: -1,
				Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true},
				Rewrite: func(r *httputil.ProxyRequest) {
					r.SetURL(to)
					r.Out.Host = r.In.Host
					if r.In.Body != nil {
						r.Out.Body = struct {
							io.Reader
							io.Closer
						}{io.TeeReader(r.In.Body, keep), r.In.Body}
					}
				},
			})
			cdn.EnableHTTP2 = true
			cdn.StartTLS()
			t.Cleanup(cdn.Close)
			pin := sha256.Sum256(cdn.Certificate().Raw)
			through := *in
			at, _ := url.Parse(cdn.URL)
			through.Port, _ = strconv.Atoi(at.Port())
			link := protocol.Link(p, &through, u, protocol.Env{Host: "127.0.0.1", Domain: "example.com", CertFile: cert, KeyFile: key, SelfSigned: true, CertSHA256: hex.EncodeToString(pin[:])}, "x")
			ob, err := protocol.XrayOutbound(link, "proxy")
			if err != nil {
				t.Fatal(err)
			}
			port := testPort(t)
			openWithCore(t, "xray", map[string]any{"log": map[string]any{"loglevel": "info"}, "outbounds": []any{ob},
				"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": map[string]any{"udp": false}}}}, port)
			sendThrough(t, port, "tcp", site+":80", []byte("GET /private HTTP/1.1\r\nHost: "+site+"\r\n\r\n"))
			for i := 0; i < 60 && !slices.Contains(out.since(0), "tcp "+site+":80"); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			if got := out.since(0); !slices.Contains(got, "tcp "+site+":80") {
				t.Fatalf("the line does not carry: %v", got)
			}
			mu.Lock()
			defer mu.Unlock()
			if seen.Len() == 0 {
				t.Fatal("nothing went through the CDN")
			}
			if got := bytes.Contains(seen.Bytes(), []byte(site)); got != reads {
				t.Errorf("the CDN reads the site: %v, want %v (%d bytes)", got, reads, seen.Len())
			}
		})
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
