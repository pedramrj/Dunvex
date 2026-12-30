package sysinfo

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// onServer is a server with this address on its network card; it keeps the
// answers in a file of its own.
func onServer(t *testing.T, own string) {
	t.Helper()
	oldOwn, oldServices, oldFile := ownAddress, Services, AddressFile
	t.Cleanup(func() { ownAddress, Services, AddressFile = oldOwn, oldServices, oldFile })
	ownAddress, AddressFile = func() string { return own }, filepath.Join(t.TempDir(), "run", "public-ip")
}

// says is a service that answers this.
func says(t *testing.T, answer string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(answer)) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A server behind a filter asks in vain, for 20 seconds. It starts with the
// address it learned last, at once.
func TestTheAddressIsThereAtOnce(t *testing.T) {
	onServer(t, "10.0.0.5")
	Services = []string{says(t, "203.0.113.9\n")}
	if got := AskIP(); got != "203.0.113.9" {
		t.Fatalf("the answer is %q", got)
	}
	filter := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-filter }))
	defer srv.Close()
	Services = []string{srv.URL}
	at := time.Now()
	s := NewSampler()
	if got := s.PublicIP(); got != "203.0.113.9" || time.Since(at) > time.Second {
		t.Errorf("after %v the address is %q", time.Since(at), got)
	}
	select {
	case <-s.Asked():
		t.Error("the question is over before anybody answered")
	default:
	}
	close(filter)
	<-s.Asked()
	if got := s.PublicIP(); got != "203.0.113.9" {
		t.Errorf("a question in vain took the address away: %q", got)
	}
}

func TestKnownIP(t *testing.T) {
	for _, c := range []struct{ kept, own, want, why string }{
		{"", "203.0.113.7", "203.0.113.7", "its network card has a public one, so nobody has to be asked"},
		{"", "10.0.0.5", "", "behind a NAT, and never learned"},
		{"", "100.64.3.2", "", "behind the provider's NAT"},
		{"", "", "", "no network"},
		{"203.0.113.9 10.0.0.5", "10.0.0.5", "203.0.113.9", "behind a NAT"},
		{"203.0.113.9 10.0.0.5", "10.0.0.77", "203.0.113.9", "only the address inside is another one"},
		{"203.0.113.9 10.0.0.5", "", "203.0.113.9", "the network is not up yet"},
		{"203.0.113.9 203.0.113.9", "203.0.113.50", "203.0.113.50", "its provider gave it a new one"},
		{"198.51.100.4 203.0.113.7", "203.0.113.7", "198.51.100.4", "seen at another one than its card has, as before"},
		{"10.0.0.5 10.0.0.5", "10.0.0.5", "", "what is kept is no public one"},
		{"203.0.113.9", "10.0.0.5", "", "half a file"},
	} {
		onServer(t, c.own)
		if c.kept != "" {
			os.MkdirAll(filepath.Dir(AddressFile), 0o755)
			os.WriteFile(AddressFile, []byte(c.kept+"\n"), 0o600)
		}
		if got := KnownIP(); got != c.want {
			t.Errorf("%s: %q, want %q", c.why, got, c.want)
		}
	}
}

// What a filter or a portal answers instead is neither taken nor kept.
func TestOnlyAPublicAddressIsKept(t *testing.T) {
	onServer(t, "10.0.0.5")
	for _, bad := range []string{"<html>blocked</html>", "10.10.34.35", "127.0.0.1", "", "2001:db8::1"} {
		Services = []string{says(t, bad)}
		if got := AskIP(); got != "" || KnownIP() != "" {
			t.Errorf("%q is taken: %q, kept %q", bad, got, KnownIP())
		}
	}
	Services = []string{says(t, "<html>"), says(t, "203.0.113.9")}
	if got := AskIP(); got != "203.0.113.9" {
		t.Errorf("the next service was not asked: %q", got)
	}
	Services = []string{says(t, "10.10.34.35")}
	if got := AskIP(); got != "" || KnownIP() != "203.0.113.9" {
		t.Errorf("a false answer (%q) took the good one away: %q", got, KnownIP())
	}
}

// Without any answer the server goes on with what its network card has, and
// everybody can see that this is no public address.
func TestNobodyAnswers(t *testing.T) {
	onServer(t, "10.0.0.5")
	Services = []string{says(t, "")}
	s := NewSampler()
	<-s.Asked()
	if got := s.PublicIP(); got != "10.0.0.5" || Public(got) {
		t.Errorf("the address is %q (public: %v)", got, Public(got))
	}
	if got := DetectPublicIP(); got != "10.0.0.5" {
		t.Errorf("a command shows %q", got)
	}
	<-NewOfflineSampler().Asked() // nobody waits for a question that is never asked
}
