// Package analytics is the contract between the panel's Analytics answers and
// where their numbers come from. Today the store serves it (the hourly usage
// table, the daily operator stats, orders and events). A time-series backend
// (for example TimescaleDB hypertables with hourly and daily continuous
// aggregates) can serve it instead: implement Source and set it on the server
// (server.Server.Analytics); no handler changes. docs/ANALYTICS.md has the
// whole contract, with the live stream's events.
package analytics

import "github.com/pedramrj/dunvex/internal/store"

// The shapes the answers use (defined in the store, shared by every source).
type (
	Bucket     = store.Bucket     // one time bucket of traffic: start (unix s), up, down bytes
	Count      = store.Count      // one time bucket of a count
	HourWeek   = store.HourWeek   // traffic of one weekday and hour
	UserTotal  = store.UserTotal  // one user's traffic in a period
	ISPFilter  = store.ISPFilter  // narrows operator stats (operator, country, protocol(s), relay, user)
	ISPPart    = store.ISPPart    // one slice of operator stats
	EventCount = store.EventCount // events of one kind on one day
	Event      = store.Event      // one panel event
	Order      = store.Order      // one purchase
)

// Source is every number the Analytics answers read. Times are unix seconds;
// off is the viewer's clock in seconds east of UTC, so day buckets start at
// the viewer's midnight. A bucket a series has no data for may be left out
// (the handlers fill holes).
type Source interface {
	// ---- time-bucketed series

	// TrafficBuckets sums traffic into buckets of step seconds (3600 or 86400)
	// since `since`; userID 0 is everyone.
	TrafficBuckets(userID, since, step, off int64) ([]Bucket, error)
	// ActiveUsers counts the users with any traffic in each bucket.
	ActiveUsers(since, step, off int64) ([]Count, error)
	// TrafficByHourOfWeek folds the traffic since `since` onto one week
	// (weekday 0 = Sunday, hour 0-23, the viewer's clock).
	TrafficByHourOfWeek(since, off int64) ([]HourWeek, error)
	// EventCounts counts panel events by kind and day; match narrows to
	// messages containing it.
	EventCounts(since, off int64, match string) ([]EventCount, error)

	// ---- counts and top-N

	// DistinctUsers counts the users with any traffic in [since, until).
	DistinctUsers(since, until int64) int64
	// UserTotals ranks users by traffic since `since` (limit 0 = all).
	UserTotals(since int64, limit int) ([]UserTotal, error)

	// ---- breakdowns

	// ISPBreakdown sums the daily operator stats since a day (unix s / 86400),
	// grouped by one of "inbound", "asn", "cc", "via", "who" or "day", the
	// biggest first ("day": in order).
	ISPBreakdown(sinceDay int64, f ISPFilter, by string, limit int) ([]ISPPart, error)

	// ---- records

	// EventsSince lists the events since `since`, newest first.
	EventsSince(since int64, kind, match string, limit int) ([]Event, error)
	// OrdersSince lists the orders created or paid since `since`.
	OrdersSince(since int64) ([]*Order, error)
}

// The store is a Source.
var _ Source = (*store.Store)(nil)
