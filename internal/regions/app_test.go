package regions

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

const rewrite = "rewrite it with DUNVEX_WRITE_REGIONS=1 go test ./internal/regions -run TestAppFile and give the app the new copy"

// regions.json is the profiles as they are now (the app carries a copy; see app.go).
func TestAppFile(t *testing.T) {
	if os.Getenv("DUNVEX_WRITE_REGIONS") != "" {
		if err := os.WriteFile("regions.json", AppJSON(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("regions.json")
	if err != nil {
		t.Fatal(err)
	}
	var got AppFile
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("regions.json: %v; %s", err, rewrite)
	}
	want := App()
	if got.V != want.V || len(got.Countries) != len(want.Countries) {
		t.Fatalf("regions.json has version %d and %d countries, the profiles %d and %d: %s", got.V, len(got.Countries), want.V, len(want.Countries), rewrite)
	}
	for i, c := range want.Countries {
		if !reflect.DeepEqual(got.Countries[i], c) {
			t.Errorf("regions.json is out of date for %s: %s", c.Code, rewrite)
		}
	}
	if strings.Contains(string(raw), "null") {
		t.Error("regions.json has a null where the app expects a list")
	}

	// what the app relies on
	for _, c := range want.Countries {
		if c.Names["en"] == "" || c.Direct.Geoip == "" || len(c.Direct.Suffixes) == 0 {
			t.Errorf("%s lacks its English name, its geoip code or its domains", c.Code)
		}
		if len(c.Probes.Domestic) == 0 || len(c.Probes.Foreign) == 0 {
			t.Errorf("%s has no sites for the app's network watch", c.Code)
		}
		for _, u := range append(append([]string{}, c.Probes.Domestic...), c.Probes.Foreign...) {
			if !strings.HasPrefix(u, "https://") || !strings.HasSuffix(u, "/") {
				t.Errorf("%s: probe %q is not an https:// URL", c.Code, u)
			}
		}
		for _, d := range c.DNS.Domestic {
			if !strings.HasPrefix(d, "https://") {
				t.Errorf("%s: resolver %q is not DNS-over-HTTPS", c.Code, d)
			}
		}
	}
	if cn := want.Countries[1]; cn.Code != "CN" || strings.Contains(strings.Join(cn.Probes.Foreign, " "), "google") {
		t.Errorf("China's watch tries a site blocked there: %v", cn.Probes.Foreign)
	}
}
