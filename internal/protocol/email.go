package protocol

import (
	"strconv"
	"strings"
)

// XrayEmail is the name a user goes by inside one Xray inbound: the user's
// name and the inbound's id, so Xray's per-user counters and addresses also
// tell which protocol carried the traffic. User names never hold an @
// (util.SanitizeName), so the two always split back apart.
func XrayEmail(name string, inbound int64) string {
	if inbound <= 0 {
		return name
	}
	return name + "@" + strconv.FormatInt(inbound, 10)
}

// SplitEmail undoes XrayEmail: the user's name, and the inbound (0 when the
// name carries none, as sing-box's and older configs' names do).
func SplitEmail(email string) (name string, inbound int64) {
	i := strings.LastIndexByte(email, '@')
	if i < 0 {
		return email, 0
	}
	id, err := strconv.ParseInt(email[i+1:], 10, 64)
	if err != nil || id <= 0 {
		return email, 0
	}
	return email[:i], id
}

// UserEmail is the name Xray knows a user by on an inbound of preset p: SOCKS
// and HTTP proxies name a user by the name they sign in with.
func (p *Preset) UserEmail(name string, inbound int64) string {
	if p.proto == "socks" || p.proto == "http" {
		return name
	}
	return XrayEmail(name, inbound)
}
