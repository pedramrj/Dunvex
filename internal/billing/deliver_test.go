package billing

import (
	"strings"
	"testing"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// A paid order whose delivery fails stays visibly undelivered and is
// delivered later, exactly once: never a second account, credit or renewal.
func TestPaidOrderIsDeliveredOnce(t *testing.T) {
	s, st := setup(t)
	p := plan(t, st, 100_000, 50*GB, 30, false)

	// the first try fails (no way to make users yet)
	make := s.NewUser
	s.NewUser = nil
	o, err := s.Create(Request{Kind: store.OrderNew, Method: store.PayCard, PlanID: p.ID, Contact: "sara"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Pay(o, "", "boss"); err == nil {
		t.Fatal("delivery should have failed")
	}
	cur, _ := st.OrderByID(o.ID)
	if cur.Status != store.OrderPaid || cur.DoneAt != 0 || cur.DeliverTries != 1 || !strings.Contains(cur.DeliverError, "cannot create users") {
		t.Fatalf("after a failed delivery: %+v", cur)
	}
	if list, _ := st.UndeliveredOrders(10); len(list) != 1 {
		t.Fatalf("undelivered: %d", len(list))
	}

	// later the retry delivers it; more tries and a second Pay change nothing
	s.NewUser = make
	s.RedeliverPaid()
	s.RedeliverPaid()
	if err := s.Pay(cur, "", "boss"); err != nil {
		t.Fatal(err)
	}
	cur, _ = st.OrderByID(o.ID)
	if cur.DoneAt == 0 || cur.UserID == 0 || cur.DeliverError != "" {
		t.Fatalf("after the retry: %+v", cur)
	}
	users, _ := st.Users()
	n := 0
	for _, u := range users {
		if strings.Contains(u.Note, o.Code) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("accounts made for the order: %d", n)
	}

	// a top-up delivered twice (two watchers at once) credits once
	a := &store.Admin{Username: "rese", PasswordHash: "x", Role: store.RoleReseller, Enabled: true}
	st.CreateAdmin(a)
	top := &store.Order{Kind: store.OrderTopUp, Method: store.PayCard, Status: store.OrderPending, AdminID: a.ID, Amount: 70_000,
		Code: newCode(), Token: util.RandomString(24)}
	st.CreateOrder(top)
	stale := *top
	if err := s.Pay(top, "", "boss"); err != nil {
		t.Fatal(err)
	}
	stale.Status = store.OrderPaid
	s.deliver(&stale) // a second delivery from an older copy
	if bal := st.Balance(a.ID); bal != 70_000 {
		t.Errorf("balance after two deliveries: %d", bal)
	}
}

// An order keeps the terms it was bought with, whatever happens to the plan.
func TestOrderKeepsItsTerms(t *testing.T) {
	s, st := setup(t)
	p := plan(t, st, 100_000, 50*GB, 30, false)
	o, err := s.Create(Request{Kind: store.OrderNew, Method: store.PayCard, PlanID: p.ID, Contact: "nima"})
	if err != nil {
		t.Fatal(err)
	}
	p.DataLimit, p.Days = 10*GB, 7
	st.SavePlan(p)
	st.DeletePlan(p.ID)
	if err := s.Pay(o, "", "boss"); err != nil {
		t.Fatal(err)
	}
	cur, _ := st.OrderByID(o.ID)
	u, err := st.UserByID(cur.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if u.DataLimit != 50*GB || u.DurationDays != 30 {
		t.Errorf("delivered %d bytes, %d days; bought 50 GB, 30 days", u.DataLimit, u.DurationDays)
	}
}

// A renewal gives what the plan says: unlimited devices and every protocol
// replace an older, narrower limit.
func TestRenewalTakesThePlansLimits(t *testing.T) {
	u := &store.User{IPLimit: 1, InboundIDs: []int64{3}, Enabled: true}
	ApplyPlan(u, &store.Plan{Days: 30, DataLimit: 10 * GB}, 1_000_000, true)
	if u.IPLimit != 0 || len(u.InboundIDs) != 0 {
		t.Errorf("after renewing with an unlimited plan: devices %d, protocols %v", u.IPLimit, u.InboundIDs)
	}
	ApplyPlan(u, &store.Plan{Days: 30, IPLimit: 2, InboundIDs: []int64{5, 6}}, 1_000_000, true)
	if u.IPLimit != 2 || len(u.InboundIDs) != 2 {
		t.Errorf("after renewing with a narrow plan: devices %d, protocols %v", u.IPLimit, u.InboundIDs)
	}
}
