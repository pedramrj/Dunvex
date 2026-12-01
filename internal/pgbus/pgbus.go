// Package pgbus carries the panel's live events (internal/live) through
// PostgreSQL LISTEN/NOTIFY to the other panel processes, which hand them to
// their open streams. The events are unchanged: what a publisher gives
// live.Hub.Publish is what a stream sends. A process's own streams get its
// events directly, so they never wait on the database.
//
// A payload above NOTIFY's limit (8000 bytes) goes into the unlogged table
// live_events and the notification carries its id. A cut listening
// connection reconnects; meanwhile other processes' events do not arrive.
package pgbus

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pedramrj/dunvex/internal/live"
)

// Channel is the NOTIFY channel of the live events.
const Channel = "dunvex_events"

// maxPayload stays under PostgreSQL's 8000-byte NOTIFY limit.
const maxPayload = 7800

type wire struct {
	Type string          `json:"type"`
	At   int64           `json:"at"`
	For  int64           `json:"for,omitempty"`
	Src  string          `json:"src,omitempty"` // the process that sent it (it does not deliver its own twice)
	Data json.RawMessage `json:"data,omitempty"`
	Ref  int64           `json:"ref,omitempty"` // the payload is in live_events
}

// Bus is a running transport.
type Bus struct {
	dsn  string
	db   *sql.DB
	hub  *live.Hub
	id   string
	out  chan live.Event
	mu   sync.Mutex
	sent int
}

// Start listens on the channel and makes hub publish through it. It returns
// once listening works (or with the error that kept it from working); the
// bus then runs until ctx ends.
func Start(ctx context.Context, dsn string, db *sql.DB, hub *live.Hub) (*Bus, error) {
	if _, err := db.ExecContext(ctx, `CREATE UNLOGGED TABLE IF NOT EXISTS live_events (
		id BIGSERIAL PRIMARY KEY, at BIGINT NOT NULL, body TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	b := &Bus{dsn: dsn, db: db, hub: hub, id: fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()), out: make(chan live.Event, 256)}
	conn, err := b.listen(ctx)
	if err != nil {
		return nil, err
	}
	// publishers never wait on the database: a sender goroutine NOTIFYs, and
	// drops what it cannot keep up with
	hub.SetRemote(func(e live.Event) {
		select {
		case b.out <- e:
		default:
		}
	})
	go b.sender(ctx)
	go b.run(ctx, conn)
	return b, nil
}

func (b *Bus) listen(ctx context.Context) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(b.dsn)
	if err != nil {
		return nil, err
	}
	cfg.RuntimeParams["application_name"] = "dunvex-live"
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(cctx, cfg)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(cctx, `LISTEN `+Channel); err != nil {
		conn.Close(context.Background())
		return nil, err
	}
	return conn, nil
}

// run delivers notifications until ctx ends, reconnecting when the
// connection goes (and delivering locally meanwhile).
func (b *Bus) run(ctx context.Context, conn *pgx.Conn) {
	defer func() { b.hub.SetRemote(nil) }()
	for {
		for {
			n, err := conn.WaitForNotification(ctx)
			if err != nil {
				break
			}
			b.deliver(ctx, n.Payload)
		}
		conn.Close(context.Background())
		if ctx.Err() != nil {
			return
		}
		log.Printf("live events: the PostgreSQL listener was cut; reconnecting")
		for wait := time.Second; ; wait = min(wait*2, 30*time.Second) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			var err error
			if conn, err = b.listen(ctx); err == nil {
				break
			}
		}
	}
}

func (b *Bus) deliver(ctx context.Context, payload string) {
	var w wire
	if json.Unmarshal([]byte(payload), &w) != nil || w.Src == b.id {
		return
	}
	if w.Ref != 0 {
		var body string
		if err := b.db.QueryRowContext(ctx, `SELECT body FROM live_events WHERE id = ?`, w.Ref).Scan(&body); err != nil {
			return
		}
		if json.Unmarshal([]byte(body), &w) != nil || w.Src == b.id {
			return
		}
	}
	e := live.Event{Type: w.Type, At: w.At, For: w.For}
	if len(w.Data) > 0 {
		e.Data = w.Data
	}
	b.hub.Deliver(e)
}

func (b *Bus) sender(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-b.out:
			b.send(e)
		}
	}
}

// send hands an event to PostgreSQL; false when it could not.
func (b *Bus) send(e live.Event) bool {
	data, err := json.Marshal(e.Data)
	if err != nil {
		return false
	}
	body, _ := json.Marshal(wire{Type: e.Type, At: e.At, For: e.For, Data: data, Src: b.id})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	payload := string(body)
	if len(body) > maxPayload {
		var id int64
		if err := b.db.QueryRowContext(ctx, `INSERT INTO live_events(at, body) VALUES(?, ?) RETURNING id`, e.At, payload).Scan(&id); err != nil {
			return false
		}
		ref, _ := json.Marshal(wire{Ref: id, Src: b.id})
		payload = string(ref)
		b.mu.Lock()
		b.sent++
		prune := b.sent%100 == 0
		b.mu.Unlock()
		if prune { // a listener reads a body within moments; a minute is plenty
			b.db.ExecContext(ctx, `DELETE FROM live_events WHERE at < ?`, time.Now().Unix()-60)
		}
	}
	if _, err := b.db.ExecContext(ctx, `SELECT pg_notify(?, ?)`, Channel, payload); err != nil {
		return false
	}
	return true
}
