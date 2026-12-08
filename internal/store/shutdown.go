package store

// ShutdownSettings are a bridge relay's settings for heavy filtering and
// internet shutdowns, kept with its other Bridge settings (bridge_json).
type ShutdownSettings struct {
	// The polling carrier (kind "poll"): the relay asks the target for its
	// data in ordinary HTTPS requests. PollCDN is a CDN name in front of the
	// target ("" = straight to the target, by its own name when it has a
	// certificate for one, else by address with its certificate pinned).
	PollCDN string `json:"pollCdn,omitempty"`

	// The reverse DNS carrier (kind "rdns"): the relay asks resolvers inside
	// Iran about RDNSZone, whose NS record points at the target abroad.
	RDNSZone      string   `json:"rdnsZone,omitempty"`
	RDNSResolvers []string `json:"rdnsResolvers,omitempty"` // "" = the relay's own resolvers

	// More addresses of the target abroad: the UDP and polling carriers run
	// once per address, and each address has its own volume budget (one
	// address was seen blocked after about 50 GB in about four days).
	TargetIPs  []string `json:"targetIps,omitempty"`
	BudgetGB   int      `json:"budgetGb,omitempty"`   // per address and window (0 = 50)
	BudgetDays int      `json:"budgetDays,omitempty"` // the window (0 = 4)

	// Hop is another relay inside the same country (a node id) the Bridge goes through
	// when the target cannot reach this relay itself (a whitelist lets the
	// hop's address in): target → hop → this relay, and back.
	Hop int64 `json:"hop,omitempty"`

	// Watch is how the relay decides the state of its network: "" or "auto"
	// (it measures), "off" (it does not watch), or a state the admin holds:
	// normal, filtered, whitelist, ping, shutdown.
	Watch string `json:"watch,omitempty"`

	// The emergency configs: HTTPS and a DNS tunnel to the relay's own name
	// inside Iran, which come alive in a shutdown (EmergencyFrom, the least
	// state they wake at: 0 = whitelist) or when the admin wakes them.
	EmergencyDomain   string `json:"emergencyDomain,omitempty"`   // A record: the relay's address
	EmergencyPort     int    `json:"emergencyPort,omitempty"`     // TCP (0 = 443)
	EmergencyDNS      bool   `json:"emergencyDns,omitempty"`      // also the DNS tunnel, zone t.<domain>
	EmergencyResolver string `json:"emergencyResolver,omitempty"` // where the apps send their DNS queries ("" = straight to the relay)
	EmergencyFrom     int    `json:"emergencyFrom,omitempty"`
	EmergencyForce    bool   `json:"emergencyForce,omitempty"`
}

// EmergencyZone is the DNS tunnel zone of the emergency configs.
func (s ShutdownSettings) EmergencyZone() string {
	if !s.EmergencyDNS || s.EmergencyDomain == "" {
		return ""
	}
	return "t." + s.EmergencyDomain
}

// newBridgeCarriers are carrier kinds added after a relay's settings were
// first saved: they join its list, off.
var newBridgeCarriers = []BridgeCarrierPref{
	{Kind: "poll", Priority: 18, Port: 2096},
	{Kind: "rdns", Priority: 4, CapMBps: 1, Port: 53, When: 2},
}

// withNewCarriers adds the kinds a stored list does not have yet.
func withNewCarriers(list []BridgeCarrierPref) []BridgeCarrierPref {
	have := map[string]bool{}
	for _, c := range list {
		have[c.Kind] = true
	}
	for _, c := range newBridgeCarriers {
		if !have[c.Kind] {
			list = append(list, c)
		}
	}
	return list
}
