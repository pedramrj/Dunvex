package server

import (
	"errors"
	"math"
	"time"

	"github.com/pedramrj/dunvex/internal/billing"
	"github.com/pedramrj/dunvex/internal/store"
)

// errWalletChange is why a reseller's free change was refused.
var errWalletChange = errors.New("with wallets on, more time, data, devices or protocols, and resetting usage, come from a paid renewal: use Renew with a plan (paid from your wallet), or ask the owner to allow you free changes")

// walletPays reports whether the admin's changes that hand out more service
// must be paid from the wallet: a reseller, while the shop's wallets are on,
// unless the owner allowed them free changes.
func (s *Server) walletPays(a *store.Admin) bool {
	return a != nil && a.Role == store.RoleReseller && !a.FreeChanges && billing.LoadSettings(s.St).Wallet
}

// walletGuard refuses a change by such a reseller that hands out more service
// without paying: more time or data, more devices or protocols, a periodic
// reset, or (reset) usage set back to zero. Anything else (name, note, tags,
// lower limits, disabling) stays free. The same rule holds on every path:
// the user editor, the reset button and the bulk actions.
func (s *Server) walletGuard(a *store.Admin, before, after *store.User, reset bool) error {
	if !s.walletPays(a) {
		return nil
	}
	if reset || grants(before, after, time.Now().Unix()) {
		return errWalletChange
	}
	return nil
}

// grants reports whether after gives more service than before.
func grants(b, a *store.User, now int64) bool {
	more := func(old, cur int64) bool { // 0 = unlimited
		return old != 0 && (cur == 0 || cur > old)
	}
	switch {
	case more(b.DataLimit, a.DataLimit):
		return true
	case userEnd(a, now) > userEnd(b, now):
		return true
	case more(int64(b.IPLimit), int64(a.IPLimit)):
		return true
	case a.ResetPeriod != b.ResetPeriod && a.ResetPeriod != "" && a.ResetPeriod != "none":
		return true // a periodic reset hands out the data again and again
	}
	// protocols: "all" after a list, or one that was not in it
	if len(b.InboundIDs) > 0 {
		if len(a.InboundIDs) == 0 {
			return true
		}
		had := map[int64]bool{}
		for _, id := range b.InboundIDs {
			had[id] = true
		}
		for _, id := range a.InboundIDs {
			if !had[id] {
				return true
			}
		}
	}
	return false
}

// userEnd is when a user's time runs out, as far as it can be told now
// (math.MaxInt64: no time limit).
func userEnd(u *store.User, now int64) int64 {
	switch {
	case u.ExpireAt > 0:
		return u.ExpireAt
	case u.DurationDays > 0: // starts on first use: counted from now if not started
		start := u.FirstUseAt
		if start == 0 {
			start = now
		}
		return start + int64(u.DurationDays)*86400
	}
	return math.MaxInt64
}
