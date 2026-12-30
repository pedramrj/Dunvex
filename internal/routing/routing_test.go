package routing

import (
	"reflect"
	"testing"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/warp"
)

func TestCleanDomains(t *testing.T) {
	got, err := CleanDomains([]string{"https://Chat.Example.com/c/123", "*.example.org, example.org", " .foo.ir\nbar.co.uk:443 ", "x.com،y.com"})
	want := []string{"chat.example.com", "example.org", "foo.ir", "bar.co.uk", "x.com", "y.com"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", err, got)
	}
	for _, bad := range []string{"localhost", "exa mple.com", "-bad.com", "a..b"} {
		if _, err := CleanDomains([]string{bad}); err == nil && bad != "exa mple.com" {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestSettings(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := Load(st)
	if !reflect.DeepEqual(s, Defaults()) || s.Active() || s.UsesWarp() || !s.ClientDomestic {
		t.Fatalf("defaults: %+v", s)
	}
	for _, bad := range []Settings{
		{Domestic: "maybe"},
		{Warp: "half"},
		{Warp: WarpSites},
		{Warp: WarpSites, WarpGroups: []string{"nope"}},
		{BlockDomains: []string{"not a domain!"}},
		{Names: "maybe"},
	} {
		if _, err := Save(st, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	s, err = Save(st, Settings{Domestic: DomesticWarp, Warp: WarpSites, WarpGroups: []string{"ai", "netflix"}, WarpDomains: []string{"https://api.x.example/"}, Names: "https"})
	if err != nil {
		t.Fatal(err)
	}
	if got := Load(st); !reflect.DeepEqual(got, s) || !got.Active() || !got.UsesWarp() || got.Names != "https" || For(st, 7).Names != "https" {
		t.Fatalf("saved %+v, read %+v", s, got)
	}
	if c := s.WarpSiteCodes(); !reflect.DeepEqual(c, []string{"category-ai-!cn", "netflix"}) || s.WarpDomains[0] != "api.x.example" {
		t.Errorf("codes %v domains %v", c, s.WarpDomains)
	}
	if (Settings{BlockAds: true, Domestic: DomesticDirect, Warp: WarpOff}).UsesWarp() {
		t.Error("ads alone use WARP")
	}

	if Account(st) != nil {
		t.Fatal("an account out of nowhere")
	}
	a := &warp.Account{ID: "id", Token: "t", PrivateKey: "k", PeerKey: "p", AddressV4: "172.16.0.2"}
	SaveAccount(st, a)
	if got := Account(st); got == nil || got.PeerKey != "p" {
		t.Fatalf("account: %+v", got)
	}
	SaveAccount(st, nil)
	if Account(st) != nil {
		t.Error("the account was not forgotten")
	}
}

// A server can make its own WARP choice instead of following the shared one;
// with WARP off there it sends nothing through it, Iranian sites included.
func TestServerWarpChoices(t *testing.T) {
	st, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := Save(st, Settings{BlockAds: true, Domestic: DomesticWarp, Warp: WarpSites, WarpGroups: []string{"ai"}}); err != nil {
		t.Fatal(err)
	}
	shared := Load(st)
	if len(Choices(st)) != 0 || !reflect.DeepEqual(For(st, 0), shared) || !reflect.DeepEqual(For(st, 7), shared) {
		t.Fatal("without choices of their own every server follows the shared one")
	}
	for _, bad := range []Choice{{Warp: "half"}, {Warp: WarpSites}, {Warp: WarpSites, WarpGroups: []string{"nope"}},
		{Warp: WarpAll, DirectDomains: []string{"not a domain!"}}} {
		if _, err := SaveChoices(st, map[int64]Choice{7: bad}); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	saved, err := SaveChoices(st, map[int64]Choice{0: {Warp: WarpOff}, 7: {Warp: WarpAll, DirectDomains: []string{"https://MyBank.com/login"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := Choices(st); !reflect.DeepEqual(got, saved) || len(got) != 2 {
		t.Fatalf("saved %+v, read %+v", saved, got)
	}
	here := For(st, 0)
	if here.UsesWarp() || here.Domestic != DomesticDirect || !here.BlockAds {
		t.Errorf("WARP off on this server: %+v", here)
	}
	there := For(st, 7)
	if there.Warp != WarpAll || there.Domestic != DomesticWarp || len(there.WarpGroups) != 0 || len(there.DirectDomains) != 1 || there.DirectDomains[0] != "mybank.com" {
		t.Errorf("its own choice: %+v", there)
	}
	if other := For(st, 9); !reflect.DeepEqual(other, shared) {
		t.Errorf("a server without a choice of its own: %+v", other)
	}
	if c := shared.WarpChoice(); c.Warp != WarpSites || !reflect.DeepEqual(c.WarpGroups, []string{"ai"}) {
		t.Errorf("the shared choice: %+v", c)
	}
	if _, err := SaveChoices(st, nil); err != nil || len(Choices(st)) != 0 {
		t.Errorf("the choices were not cleared: %v %+v", err, Choices(st))
	}

	// what may be shown of a device: never its keys or token
	if DeviceOf(nil) != nil {
		t.Error("a device out of nowhere")
	}
	d := DeviceOf(&warp.Account{ID: "id", Token: "tok", PrivateKey: "k", PeerKey: "p", MasqueKey: "mk", Transport: warp.MASQUE, AddressV4: "172.16.0.2", Type: "free"})
	if d == nil || d.AddressV4 != "172.16.0.2" || d.Transport != warp.MASQUE {
		t.Fatalf("device: %+v", d)
	}
}
