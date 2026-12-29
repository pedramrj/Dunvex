package server

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/dnstt"
	"github.com/pedramrj/dunvex/internal/engine"
	"github.com/pedramrj/dunvex/internal/protocol"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// sealedRelay is a panel with a relay in Tehran that has both emergency lines
// and leads to this server, and a user of it.
func sealedRelay(t *testing.T) (*Server, *store.Node, *store.User) {
	t.Helper()
	t.Setenv("DUNVEX_LISTEN", "127.0.0.1")
	srv, _, _, u := privacyPanel(t)
	p := protocol.Get("vless-reality-universal")
	if err := srv.St.CreateInbound(&store.Inbound{Preset: p.ID, Port: testPort(t), Enabled: true, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	n := bridgeRelay(t, srv, "Tehran", "203.0.113.9", func(bs *store.BridgeSettings) {
		bs.Shutdown.EmergencyDomain = "relay.example.ir"
		bs.Shutdown.EmergencyPort = 9443
		bs.Shutdown.EmergencyDNS = true
	})
	return srv, n, u
}

func sosNames(list []ConfigEntry) []string {
	var out []string
	for _, c := range list {
		if c.Via == "emergency" {
			out = append(out, strings.TrimPrefix(c.Name, EmergencyPrefix+"Tehran · "))
		}
	}
	return out
}

func slipFields(t *testing.T, link string) []string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "slipnet://"))
	if err != nil || !strings.HasPrefix(link, "slipnet://") {
		t.Fatalf("not a SlipNet profile: %s", link)
	}
	return strings.Split(string(raw), "|")
}

// A relay's emergency lines have a sealed one beside each: encrypted up to the
// server abroad, with a key the relay is never sent. The lines from before
// stay as they are, last, and are the only ones marked as readable. A sealed
// line is given only when the servers on its way know it.
func TestEmergencyLinesAreSealedUpToTheTarget(t *testing.T) {
	srv, n, u := sealedRelay(t)

	// this server ends the HTTPS one; the DNS one also needs the relay
	list := srv.emergencyConfigs(u)
	if got := sosNames(list); !slices.Equal(got, []string{"HTTPS 🔒", "HTTPS", "DNS"}) {
		t.Fatalf("before the relay says it can: %q", got)
	}
	srv.noteSeals(n.ID, true)
	list = srv.emergencyConfigs(u)
	if got := sosNames(list); !slices.Equal(got, []string{"HTTPS 🔒", "DNS 🔒", "HTTPS", "DNS"}) {
		t.Fatalf("lines %q", got)
	}
	for i, c := range list {
		if want := map[bool]string{true: "relay"}[i > 1]; c.Content != want {
			t.Errorf("%s: who else reads it: %q, want %q", c.Name, c.Content, want)
		}
	}
	keys := srv.shutdownKeys(n.ID)
	if again := srv.shutdownKeys(n.ID); again != keys || keys.Decryption == "" || keys.SealedDNS == "" || keys.SealedPath == keys.WSPath {
		t.Fatalf("the keys change or are missing: %+v", keys)
	}

	sealed, _ := url.Parse(list[0].Link)
	plain, _ := url.Parse(list[2].Link)
	sq, pq := sealed.Query(), plain.Query()
	if sealed.Host != plain.Host || sq.Get("sni") != pq.Get("sni") || sq.Get("type") != "ws" || sq.Get("security") != "tls" || sq.Get("path") != keys.SealedPath || sq.Get("encryption") != keys.Encryption {
		t.Errorf("sealed link %s", list[0].Link)
	}
	if pq.Get("encryption") != "none" || pq.Get("path") != keys.WSPath {
		t.Errorf("the link from before changed: %s", list[2].Link)
	}
	sf, pf := slipFields(t, list[1].Link), slipFields(t, list[3].Link)
	if sf[3] != "s.t.relay.example.ir" || sf[11] != dnstt.PublicKey(keys.SealedDNS) {
		t.Errorf("sealed DNS profile %v", sf[:14])
	}
	if pf[3] != "t.relay.example.ir" || pf[11] != dnstt.PublicKey(keys.DNSPriv) {
		t.Errorf("the DNS profile from before changed: %v", pf[:14])
	}

	// the relay learns where to pass the sealed queries, and no key of them
	nc := srv.netConfig(n)
	b, _ := json.Marshal(nc)
	if nc.Emergency.SealedZone != "s.t.relay.example.ir" || nc.Emergency.SealedPort != nc.Emergency.WSPort {
		t.Errorf("the relay's part %s", b)
	}
	for _, secret := range []string{keys.Decryption, keys.SealedDNS, keys.SealedPath} {
		if bytes.Contains(b, []byte(secret)) {
			t.Error("the relay is sent a key of the sealed lines")
		}
	}
	// the server abroad gets them
	in := srv.emergencyInbounds(0)
	if len(in) != 1 || in[0].Decryption != keys.Decryption || in[0].SealedPath != keys.SealedPath || in[0].SealedKey != keys.SealedDNS || in[0].SealedZone != "s.t.relay.example.ir" {
		t.Errorf("the server's part %+v", in)
	}

	// a server abroad that has not said it knows them: only the lines from before
	far := &store.Node{Name: "Frankfurt", Address: "198.51.100.7", AgentPort: 62050, Enabled: true}
	if err := srv.St.CreateNode(far); err != nil {
		t.Fatal(err)
	}
	p := protocol.Get("vless-reality-universal")
	if err := srv.St.CreateInbound(&store.Inbound{Preset: p.ID, Port: 443, Enabled: true, NodeID: far.ID, Params: protocol.Defaults(p, nil, "")}); err != nil {
		t.Fatal(err)
	}
	n.RelayTarget = far.ID
	if err := srv.St.UpdateNode(n); err != nil {
		t.Fatal(err)
	}
	if got := sosNames(srv.emergencyConfigs(u)); !slices.Equal(got, []string{"HTTPS", "DNS"}) {
		t.Errorf("a server from before: %q", got)
	}
	srv.noteSeals(far.ID, true)
	if got := sosNames(srv.emergencyConfigs(u)); len(got) != 4 {
		t.Errorf("a server that knows them: %q", got)
	}
	// it is remembered: a relay the shutdown cuts off from the panel keeps its lines
	if !(&Server{St: srv.St}).seals(far.ID) {
		t.Error("forgotten when the panel starts again")
	}
}

// Each app gets the emergency lines it opens: the sealed one those that know
// VLESS Encryption, all of them the one from before, last.
func TestSealedEmergencyLineByApp(t *testing.T) {
	srv, _, u := sealedRelay(t)
	for ua, want := range map[string]bool{"v2rayNG/1.10.30": true, "Happ/3.2.0": true, "Dunvex/1.0": true, "HiddifyNext/5.6.0 (android)": true,
		"HiddifyNext/4.0.5 (android)": false, "Streisand/1.6": false, "Shadowrocket/2615": false} {
		list := strings.Split(strings.TrimSpace(plainList(t, srv, u, ua)), "\n")
		sos := 0
		sealed := false
		for _, l := range list {
			if strings.Contains(l, "relay.example.ir") {
				sos++
				sealed = sealed || strings.Contains(l, "encryption=mlkem")
			}
		}
		if last := list[len(list)-1]; !strings.Contains(last, "relay.example.ir:9443") || !strings.Contains(last, "encryption=none") {
			t.Errorf("%s: the line from before is not the last: %s", ua, last)
		}
		if sealed != want || sos != map[bool]int{true: 2, false: 1}[want] {
			t.Errorf("%s: sealed %v, want %v (%d emergency lines)", ua, sealed, want, sos)
		}
		// the same app at the same address with ?format=xray; what Hiddify opens is known of its list only
		want = want && !strings.HasPrefix(ua, "Hiddify")
		_, body := get(t, srv, srv.SubPath()+u.SubToken+"?format=xray", ua)
		if strings.Contains(body, "mlkem") != want || !strings.Contains(body, "relay.example.ir") {
			t.Errorf("%s: the Xray JSON has the sealed emergency line %v, want %v, or lacks the one from before", ua, !want, want)
		}
	}
	for _, ua := range []string{"clash.meta/1.19.30", "SFA/1.14.4 (sing-box 1.14.4)"} {
		_, body := get(t, srv, srv.SubPath()+u.SubToken, ua)
		if !strings.Contains(body, "relay.example.ir") || strings.Contains(body, "🔒") || strings.Contains(body, "mlkem") {
			t.Errorf("%s: a line it cannot read, or not the one it can", ua)
		}
	}
}

// The user's page and the emergency pack say which lines the server inside the
// country can read, in every language, and point to the sealed ones.
func TestReadableEmergencyLinesAreMarked(t *testing.T) {
	srv, n, u := sealedRelay(t)
	srv.noteSeals(n.ID, true)
	now := time.Now()
	for _, code := range []string{"fa", "en", "ar", "ru", "tr", "zh", "ur", "my", "tk"} {
		l := pageLang{c: code}
		_, page := get(t, srv, srv.SubPath()+u.SubToken+"?lang="+code, "Mozilla/5.0 (Linux; Android 14) Chrome/140")
		page, mark := html.UnescapeString(page), l.t("relayReads")
		if mark == "" || strings.Count(page, mark) != 2 {
			t.Errorf("%s: the page marks %d lines, want the 2 from before", code, strings.Count(page, mark))
		}
		b, err := srv.renderPack(nil, u, l, now)
		if err != nil {
			t.Fatal(err)
		}
		T := packTextsFor(l, srv.relayRegion(n))
		if strings.Count(string(b), string(T["aRelayReads"])) != 2 || !strings.Contains(string(b), string(T["d_sosSeal"])) {
			t.Errorf("%s: the pack marks %d lines, want 2, and says what 🔒 means: %v", code, strings.Count(string(b), string(T["aRelayReads"])), strings.Contains(string(b), string(T["d_sosSeal"])))
		}
		for _, want := range []string{"HTTPS 🔒", "DNS 🔒"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s: the pack lacks %s", code, want)
			}
		}
	}
}

// What a relay sees, with real Xray at both ends and a relay of this test
// between them: it ends the TLS as the real one does, passes the stream on and
// keeps it. The line from before shows it the site, the sealed one not; both
// carry, to the server the panel builds, and the user's address stays known.
func TestWhatTheRelaySeesInRealCores(t *testing.T) {
	if os.Getenv("DUNVEX_TEST_BIN") == "" {
		t.Skip("needs DUNVEX_TEST_BIN")
	}
	srv, _, u := sealedRelay(t)
	engine.SetEmergencyInbounds(srv.emergencyInbounds(0))
	defer engine.SetEmergencyInbounds(nil)
	built, _, _, _, err := srv.Mgr.Configs()
	if err != nil {
		t.Fatal(err)
	}
	var all struct{ Inbounds []map[string]any }
	if err := json.Unmarshal(built, &all); err != nil {
		t.Fatal(err)
	}
	ws, _ := emergencyTargetPorts(1)
	door := testPort(t)
	var ins []any
	for _, in := range all.Inbounds {
		if tag, _ := in["tag"].(string); !strings.HasPrefix(tag, "emergency-") || strings.HasPrefix(tag, "emergency-socks") {
			continue
		}
		if int(in["port"].(float64)) == ws {
			in["port"] = door
		}
		ins = append(ins, in)
	}
	if len(ins) != 3 {
		t.Fatalf("%d inbounds for the emergency lines", len(ins))
	}
	out := newExit(t)
	access := filepath.Join(t.TempDir(), "access.log")
	openWithCore(t, "xray", map[string]any{"log": map[string]any{"loglevel": "info", "access": access}, "inbounds": ins,
		"outbounds": []any{map[string]any{"protocol": "socks", "settings": map[string]any{"servers": []any{map[string]any{"address": "127.0.0.1", "port": out.port}}}}}}, door)

	crt, key, err := util.SelfSignedCert(filepath.Join(t.TempDir(), "certs"), "relay.example.ir")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(crt, key)
	if err != nil {
		t.Fatal(err)
	}
	for i, reads := range []bool{false, true} { // the sealed HTTPS line, then the one from before
		c := srv.emergencyConfigs(u)[i]
		t.Run(c.Name, func(t *testing.T) {
			relay, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}, NextProtos: []string{"http/1.1"}})
			if err != nil {
				t.Fatal(err)
			}
			defer relay.Close()
			var mu sync.Mutex
			var seen bytes.Buffer
			alias := net.IPv4(127, 0, 7, byte(10+i)) // the loopback address the tunnel gives this user
			go func() {
				for {
					c, err := relay.Accept()
					if err != nil {
						return
					}
					go func() {
						defer c.Close()
						d := net.Dialer{LocalAddr: &net.TCPAddr{IP: alias}}
						to, err := d.Dial("tcp", "127.0.0.1:"+strconv.Itoa(door))
						if err != nil {
							return
						}
						defer to.Close()
						go io.Copy(c, to)
						io.Copy(to, io.TeeReader(c, writerFunc(func(b []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return seen.Write(b) })))
					}()
				}
			}()
			link, _ := url.Parse(c.Link)
			link.Host = relay.Addr().String()
			q := link.Query()
			q.Set("pcs", util.CertSHA256(crt))
			link.RawQuery = q.Encode()
			ob, err := protocol.XrayOutbound(link.String(), "proxy")
			if err != nil {
				t.Fatal(err)
			}
			port := testPort(t)
			openWithCore(t, "xray", map[string]any{"log": map[string]any{"loglevel": "info"}, "outbounds": []any{ob},
				"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": map[string]any{"udp": false}}}}, port)
			site := fmt.Sprintf("secret-site-%d.example", i)
			sendThrough(t, port, "tcp", site+":80", []byte("GET /private HTTP/1.1\r\nHost: "+site+"\r\n\r\n"))
			for i := 0; i < 80 && !slices.Contains(out.since(0), "tcp "+site+":80"); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			if got := out.since(0); !slices.Contains(got, "tcp "+site+":80") {
				t.Fatalf("the line does not carry: %v", got)
			}
			mu.Lock()
			read := unmasked(t, seen.Bytes())
			mu.Unlock()
			if len(read) == 0 {
				t.Fatal("nothing went through the relay")
			}
			if got := bytes.Contains(read, []byte(site)); got != reads {
				t.Errorf("the relay reads the site: %v, want %v (%d bytes)", got, reads, len(read))
			}
			// the server counts the user's device by the address the tunnel gives it
			log, _ := os.ReadFile(access)
			if !bytes.Contains(log, []byte(alias.String()+":")) || !bytes.Contains(log, []byte("email: "+u.Name)) {
				t.Errorf("the user's address or name is lost: %s", log)
			}
		})
	}
}

// unmasked is what a WebSocket client sent, without its frames: the request
// first, then each frame's bytes with the mask taken off, as anybody can who
// has the stream.
func unmasked(t *testing.T, b []byte) []byte {
	t.Helper()
	head, rest, ok := bytes.Cut(b, []byte("\r\n\r\n"))
	if !ok {
		t.Fatalf("no WebSocket request in %q", b)
	}
	out := append([]byte{}, head...)
	for len(rest) >= 6 {
		n, at := int(rest[1]&0x7f), 2
		switch n {
		case 126:
			n, at = int(binary.BigEndian.Uint16(rest[2:])), 4
		case 127:
			n, at = int(binary.BigEndian.Uint64(rest[2:])), 10
		}
		if rest[1]&0x80 == 0 || len(rest) < at+4 {
			break
		}
		mask, data := rest[at:at+4], rest[at+4:]
		n = min(n, len(data))
		for i, c := range data[:n] {
			out = append(out, c^mask[i%4])
		}
		rest = data[n:]
	}
	return out
}
