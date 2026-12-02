//go:build devseed

package server

import (
	"fmt"
	"math"
	mrand "math/rand"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// seedShowcase gives two sample subscriptions what their own pages need for
// a review: shirin the smallest plan, bought 21 days ago and partly used
// (with the orders it came from), parisa the same plan in its last two days
// and last tenth of data, taraneh using hers fast enough to run out of data
// before its days end. Built only with -tags devseed; once per panel.
func seedShowcase(s *Server) {
	const key = "dev_seed_showcase_v4"
	if s.St.GetSetting(key, "") != "" {
		return
	}
	gb := int64(1 << 30)
	now := time.Now()
	rng := mrand.New(mrand.NewSource(11))
	plans, _ := s.St.Plans(false)
	// the smallest plan with a data limit (the demo's plans vary)
	var plan *store.Plan
	for _, p := range plans {
		if p.DataLimit > 0 && (plan == nil || p.DataLimit < plan.DataLimit) {
			plan = p
		}
	}
	limit, days := 60*gb, 30
	if plan != nil {
		limit = plan.DataLimit
		if plan.Days > 0 {
			days = plan.Days
		}
	}
	for _, c := range []struct {
		name       string
		daysIn     int     // days since the plan began
		usedShare  float64 // of the 60 GB
		daysLeft   int
		withOrders int
	}{{"shirin", 21, 0.58, 9, 2}, {"parisa", 28, 0.93, 2, 1}, {"taraneh", 22, 0.86, 8, 1}} {
		u, err := s.St.UserByName(c.name)
		if err != nil || u == nil {
			continue
		}
		start := now.Add(-time.Duration(c.daysIn) * 24 * time.Hour)
		total := int64(float64(limit) * c.usedShare)
		// hourly use since the plan began, heavier in the evening (Tehran time)
		hours := int(now.Sub(start).Hours())
		weights := make([]float64, hours)
		sum := 0.0
		for h := range weights {
			local := start.Add(time.Duration(h) * time.Hour).UTC().Add(210 * time.Minute)
			hr := float64(local.Hour())
			w := 0.15 + math.Pow(math.Max(0, math.Sin((hr-7)/24*2*math.Pi)), 1.4) + 0.5*math.Exp(-math.Pow(hr-22, 2)/6)
			w *= 0.5 + rng.Float64()
			weights[h] = w
			sum += w
		}
		tx, err := s.St.DB.Begin()
		if err != nil {
			continue
		}
		tx.Exec(`DELETE FROM usage WHERE user_id=?`, u.ID)
		var up, down int64
		for h, w := range weights {
			b := int64(float64(total) * w / sum)
			d := b * 9 / 10
			tx.Exec(`INSERT INTO usage(user_id,hour,up,down) VALUES(?,?,?,?)`, u.ID, start.Unix()/3600+int64(h), b-d, d) // the column counts hours
			up, down = up+b-d, down+d
		}
		tx.Exec(`UPDATE users SET data_limit=?, expire_at=?, duration_days=?, used_up=?, used_down=?, lifetime_used=lifetime_used+?, enabled=? WHERE id=?`,
			limit, now.Add(time.Duration(c.daysLeft)*24*time.Hour).Unix(), days, up, down, up+down, 1, u.ID)
		if err := tx.Commit(); err != nil {
			continue
		}
		// a member from before the first order
		first := start.Add(-time.Duration((c.withOrders-1)*31) * 24 * time.Hour).Add(-2 * time.Hour)
		s.St.DB.Exec(`UPDATE users SET created_at=? WHERE id=? AND created_at>?`, first.Add(-3*24*time.Hour).Unix(), u.ID, first.Unix())
		if plan == nil {
			continue
		}
		if have, _ := s.St.Orders(store.OrderFilter{UserID: u.ID, Status: store.OrderPaid, Limit: 1}); len(have) > 0 {
			continue
		}
		for k := 0; k < c.withOrders; k++ {
			at := start.Add(-time.Duration(k*31) * 24 * time.Hour).Add(-2 * time.Hour)
			o := &store.Order{Code: fmt.Sprintf("S%05d", rng.Intn(99999)), Token: fmt.Sprintf("%016x%016x", rng.Uint64(), rng.Uint64()), Kind: store.OrderRenew,
				PlanID: plan.ID, PlanName: plan.Name, UserID: u.ID, Amount: plan.Price, Method: store.PayCard, Status: store.OrderPaid,
				CreatedAt: at.Unix(), PaidAt: at.Unix() + 600, DoneAt: at.Unix() + 900, Terms: plan.Terms()}
			s.St.CreateOrder(o)
		}
	}
	s.St.SetSetting(key, fmt.Sprint(now.Unix()))
}
