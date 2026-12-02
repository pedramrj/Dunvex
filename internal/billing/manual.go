package billing

import (
	"fmt"
	"strings"

	"github.com/pedramrj/dunvex/internal/store"
	"github.com/pedramrj/dunvex/internal/util"
)

// Record books a sale an admin took outside the panel (cash, a transfer seen
// by hand): a manual order for a plan, paid at once and applied like any paid
// order (a new subscription, or more time and data for a user). amount 0 uses
// the plan's price.
func (s *Service) Record(req Request, amount int64, note, by string) (*store.Order, error) {
	if req.Kind != store.OrderNew && req.Kind != store.OrderRenew {
		return nil, fmt.Errorf("a sale is a new subscription or a renewal")
	}
	p, err := s.St.PlanByID(req.PlanID)
	if err != nil {
		return nil, fmt.Errorf("no such plan")
	}
	if amount < 0 || amount > 10_000_000_000 {
		return nil, fmt.Errorf("the amount is between 0 and 10,000,000,000")
	}
	if amount == 0 {
		amount = p.Price
	}
	o := &store.Order{Kind: req.Kind, Method: store.PayManual, Status: store.OrderPending, PlanID: p.ID, PlanName: p.Name, Amount: amount, Terms: p.Terms(),
		Contact: clip(strings.TrimSpace(req.Contact), 120), Note: clip(strings.TrimSpace(note), 300), Code: newCode(),
		Token: util.RandomString(24), CreatedAt: s.clock().Unix()}
	if req.Kind == store.OrderRenew {
		if _, err := s.St.UserByID(req.UserID); err != nil {
			return nil, fmt.Errorf("no such subscription")
		}
		o.UserID = req.UserID
	}
	if err := s.St.CreateOrder(o); err != nil {
		return nil, err
	}
	s.emit(o, EventNew)
	if err := s.Pay(o, "", by); err != nil {
		return o, err
	}
	return o, nil
}
