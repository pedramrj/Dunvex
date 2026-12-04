package engine

import "testing"

// For the device limit, every address of one entry network is one device: a
// user on WARP or Tor comes from many addresses within a minute.
func TestEntryNetworkCountsOnce(t *testing.T) {
	SetTorExits([]string{"185.220.101.1", "185.220.101.2"})
	defer SetTorExits(nil)
	d := newDevices()
	for _, ip := range []string{"104.28.1.1", "104.28.200.9", "2a09:bac1::1", "162.158.5.5", // WARP and Cloudflare
		"185.220.101.1", "185.220.101.2", // two Tor exits
		"5.6.7.8", "9.9.9.9"} { // two devices of the user's own
		d.record("sara", ip, 100, 0, 1, 0)
	}
	if n := d.counts(50)["sara"]; n != 4 {
		t.Errorf("%d devices, want 4 (Cloudflare, Tor and two of the user's own)", n)
	}
	if n := d.counts(150)["sara"]; n != 0 {
		t.Errorf("%d devices seen after the window", n)
	}
}
