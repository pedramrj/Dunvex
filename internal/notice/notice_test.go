package notice

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fakeThreats struct{ strict bool }

func (f *fakeThreats) Flagged(host string) (string, string) {
	if host == "evil.example" || strings.HasSuffix(host, ".evil.example") {
		return "threats", "evil.example"
	}
	return "", ""
}
func (f *fakeThreats) Trusted(host string) bool { return host == "trusted.example" }
func (f *fakeThreats) Strict() bool             { return f.strict }
func (f *fakeThreats) Minutes() int             { return 30 }
func (f *fakeThreats) Calm() bool               { return false }

func fetch(t *testing.T, h http.Handler, method, target string, body url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(method, target, strings.NewReader(body.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestPages(t *testing.T) {
	brand := func() Brand {
		return Brand{Title: "Acme VPN", Shop: "https://shop.example/buy", Support: "tg://resolve?domain=acme"}
	}
	for _, c := range []struct{ kind, lang, want string }{
		{Blocked, "fa", "این صفحه در دسترس نیست"}, {Ended, "en", "Your plan has ended"}, {Warning, "fa", "این سایت ممکن است خطرناک باشد"},
	} {
		w := fetch(t, Handler(c.kind, brand), "GET", "http://x.example/?preview=1&lang="+c.lang, nil)
		b := w.Body.String()
		if w.Code != 200 || !strings.Contains(b, c.want) || !strings.Contains(b, "Acme VPN") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", c.kind, w.Code, b[:min(len(b), 300)])
		}
	}
	if b := fetch(t, Handler(Ended, brand), "GET", "http://x.example/?lang=en", nil).Body.String(); !strings.Contains(b, "https://shop.example/buy") {
		t.Error("the recharge page has no shop link")
	}
	if b := fetch(t, Handler(Blocked, brand), "GET", "http://adult.example/", nil).Body.String(); !strings.Contains(b, "adult.example") {
		t.Error("the blocked page does not name the site")
	}
	if b := fetch(t, Handler(Warning, brand), "GET", "http://x.example/?preview=1&strict=1&mode=calm", nil).Body.String(); strings.Contains(b, "<form") || !strings.Contains(b, `class="k-warning"`) {
		t.Error("strict and calm preview")
	}
}

func TestWarningAndGoingOn(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie(cookieName); err == nil {
			t.Error("the warning's cookie reached the site")
		}
		fmt.Fprintf(w, "real site %s%s", r.Host, r.URL.Path)
	}))
	defer up.Close()
	old := dial
	dial = func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, up.Listener.Addr().String())
	}
	defer func() { dial = old }()

	s := &Server{}
	th := &fakeThreats{}
	s.threats.Store(th)
	h := s.warnHandler()

	w := fetch(t, h, "GET", "http://login.evil.example/account?x=1", nil)
	b := w.Body.String()
	if w.Code != 200 || !strings.Contains(b, `class="k-warning fear"`) || !strings.Contains(b, `value="evil.example"`) || !strings.Contains(b, `value="/account?x=1"`) {
		t.Fatalf("warning: %d %s", w.Code, b[:min(len(b), 400)])
	}
	// a choice made in the same second (no time to read) is refused
	tok := s.guard.token("evil.example", time.Now())
	w = fetch(t, h, "POST", "http://login.evil.example"+GoPath, url.Values{"t": {tok}, "d": {"evil.example"}, "b": {"/account"}})
	if w.Code != 303 || len(w.Result().Cookies()) != 0 || s.guard.allowed("evil.example") {
		t.Error("an instant choice went through")
	}
	// nor one for another site, nor a forged one
	old5 := s.guard.token("evil.example", time.Now().Add(-5*time.Second))
	for _, v := range []url.Values{{"t": {old5}, "d": {"other.example"}}, {"t": {"123.abc"}, "d": {"evil.example"}}} {
		if w = fetch(t, h, "POST", "http://login.evil.example"+GoPath, v); len(w.Result().Cookies()) != 0 {
			t.Errorf("%v went through", v)
		}
	}
	// a choice after reading
	w = fetch(t, h, "POST", "http://login.evil.example"+GoPath, url.Values{"t": {old5}, "d": {"evil.example"}, "b": {"/account?x=1"}})
	cs := w.Result().Cookies()
	if w.Code != 303 || w.Header().Get("Location") != "/account?x=1" || len(cs) != 1 || !cs[0].HttpOnly || !s.guard.allowed("evil.example") {
		t.Fatalf("going on: %d %v %v", w.Code, w.Header(), cs)
	}
	// that browser now reaches the site, on any name under the flagged one
	if b := fetch(t, h, "GET", "http://cdn.evil.example/img", nil, cs[0]).Body.String(); b != "real site cdn.evil.example/img" {
		t.Errorf("passed through: %q", b)
	}
	// another browser still sees the warning
	if b := fetch(t, h, "GET", "http://login.evil.example/", nil).Body.String(); !strings.Contains(b, "k-warning") {
		t.Error("the choice leaked to another browser")
	}
	// an open redirect is not possible
	w = fetch(t, h, "POST", "http://login.evil.example"+GoPath, url.Values{"t": {old5}, "d": {"evil.example"}, "b": {"//attacker.example/"}})
	if w.Header().Get("Location") != "/" {
		t.Errorf("redirect to %s", w.Header().Get("Location"))
	}
	// the owner's trusted names pass straight through
	if b := fetch(t, h, "GET", "http://trusted.example/a", nil).Body.String(); b != "real site trusted.example/a" {
		t.Errorf("trusted: %q", b)
	}
	// strict: no way on, and an earlier cookie no longer works
	th.strict = true
	w = fetch(t, h, "GET", "http://login.evil.example/", nil, cs[0])
	if !strings.Contains(w.Body.String(), "k-warning") || strings.Contains(w.Body.String(), "<form") {
		t.Error("strict let the site through or offered a way on")
	}
}

func TestSafeDialRefusesPrivate(t *testing.T) {
	for _, a := range []string{"127.0.0.1:80", "10.1.2.3:80", "169.254.169.254:80", "[::1]:80", "100.64.0.1:80"} {
		if c, err := safeDial(context.Background(), "tcp", a); err == nil || !strings.Contains(err.Error(), "not a public address") {
			if c != nil {
				c.Close()
			}
			t.Errorf("%s: %v", a, err)
		}
	}
}

// The guard port: web requests get the page, a TLS handshake is passed through
// only to a site someone chose to go on to.
func TestGuardPort(t *testing.T) {
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "secure site") }))
	defer up.Close()
	old := dial
	dial = func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, up.Listener.Addr().String())
	}
	defer func() { dial = old }()

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	s := &Server{}
	s.Apply(Config{Guard: addr, Threats: &fakeThreats{}})
	defer s.Close()
	time.Sleep(50 * time.Millisecond)

	// plain HTTP on the same port: the warning
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: evil.example\r\nConnection: close\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	c.Close()
	if !strings.Contains(string(body), "k-warning") {
		t.Errorf("warning over the guard port: %s", body[:min(len(body), 200)])
	}

	get := func(sni string) (string, error) {
		// the guard answers, or closes a handshake it does not pass, at once:
		// the timeout (dial and handshake through the guard to the site) only
		// bounds a hang, and the whole suite stalls a test for seconds
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Minute}, "tcp", addr, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		if err != nil {
			return "", err
		}
		defer conn.Close()
		fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", sni)
		r, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			return "", err
		}
		b, _ := io.ReadAll(r.Body)
		return string(b), nil
	}
	if b, err := get("www.evil.example"); err == nil {
		t.Errorf("TLS went through before anyone chose to: %q", b)
	}
	s.guard.allow("evil.example", time.Minute)
	if b, err := get("www.evil.example"); err != nil || b != "secure site" {
		t.Errorf("after going on: %q %v", b, err)
	}
	if b, err := get("trusted.example"); err != nil || b != "secure site" {
		t.Errorf("trusted: %q %v", b, err)
	}
}
