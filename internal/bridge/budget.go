package bridge

// Volume budgets. The 2026 field reports saw a server address that carried
// about 50 GB in about four days get blocked, while traffic spread over several
// addresses kept working. A budget caps what one foreign address carries in a
// rolling window: carriers that share an address share one budget (same Key),
// and the scheduler moves traffic to another address before the budget runs
// out, and spreads it over addresses that have room while all are healthy.

import (
	"sync"
	"time"
)

// budgetSlots is how many slots the rolling window is cut into.
const budgetSlots = 24

// DefaultBudgetWindow is the window a budget counts over when none is given.
const DefaultBudgetWindow = 96 * time.Hour

// Budget is the volume one foreign address may carry in a rolling window,
// shared by every carrier that uses that address.
type Budget struct {
	Key   string // the address it counts for, e.g. "203.0.113.7"
	limit int64
	slot  time.Duration

	mu    sync.Mutex
	slots [budgetSlots]int64
	idx   int
	start time.Time // start of the current slot
	total int64
	now   func() time.Time
}

// NewBudget makes a budget of limit bytes per window for one address.
func NewBudget(key string, limit int64, window time.Duration) *Budget {
	if window <= 0 {
		window = DefaultBudgetWindow
	}
	b := &Budget{Key: key, limit: limit, slot: window / budgetSlots, now: time.Now}
	b.start = b.now()
	return b
}

// roll moves the window forward to now (b.mu held).
func (b *Budget) roll() {
	now := b.now()
	for steps := 0; now.Sub(b.start) >= b.slot && steps < budgetSlots+1; steps++ {
		b.idx = (b.idx + 1) % budgetSlots
		b.total -= b.slots[b.idx]
		b.slots[b.idx] = 0
		b.start = b.start.Add(b.slot)
	}
	if now.Sub(b.start) >= b.slot { // asleep for longer than the window
		b.slots, b.total, b.start = [budgetSlots]int64{}, 0, now
	}
}

// Add counts n bytes the address carried.
func (b *Budget) Add(n int) {
	if b == nil || n <= 0 {
		return
	}
	b.mu.Lock()
	b.roll()
	b.slots[b.idx] += int64(n)
	b.total += int64(n)
	b.mu.Unlock()
}

// Used is what the address carried in the window.
func (b *Budget) Used() int64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll()
	return b.total
}

// Limit is the budget in bytes (0 = none).
func (b *Budget) Limit() int64 {
	if b == nil {
		return 0
	}
	return b.limit
}

// Spent reports whether the address used its whole budget.
func (b *Budget) Spent() bool { return b != nil && b.limit > 0 && b.Used() >= b.limit }

// tenth is the used share in tenths (0-10+), coarse on purpose: the scheduler
// spreads traffic by it, and a finer value would flip carriers on every frame.
func (b *Budget) tenth() int64 {
	if b == nil || b.limit <= 0 {
		return 0
	}
	return b.Used() * 10 / b.limit
}

// Budgets keeps one Budget per address, so carriers on the same address share
// it. Both sides of a Bridge count their own traffic; each spreads what it sends.
type Budgets struct {
	mu     sync.Mutex
	limit  int64
	window time.Duration
	m      map[string]*Budget
}

// NewBudgets makes a set of budgets of limit bytes per window each.
func NewBudgets(limit int64, window time.Duration) *Budgets {
	return &Budgets{limit: limit, window: window, m: map[string]*Budget{}}
}

// For is the budget of one address (nil for none, or when budgets are off).
func (s *Budgets) For(key string) *Budget {
	if s == nil || s.limit <= 0 || key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.m[key]
	if b == nil {
		b = NewBudget(key, s.limit, s.window)
		s.m[key] = b
	}
	return b
}
