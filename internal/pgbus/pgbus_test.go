package pgbus

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/live"
	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

func next(t *testing.T, c <-chan live.Event) live.Event {
	t.Helper()
	select {
	case e := <-c:
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event in 5 seconds")
	}
	return live.Event{}
}

// Events go through PostgreSQL and come back the same, between two panel
// processes too; a big one goes through the table; a cut listener reconnects.
func TestBus(t *testing.T) {
	dsn := pgtest.DSN(t)
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var a, b live.Hub // two panel processes
	if _, err := Start(ctx, dsn, st.DB, &a); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(ctx, dsn, st.DB, &b); err != nil {
		t.Fatal(err)
	}
	ca, stopA := a.Subscribe(16)
	defer stopA()
	cb, stopB := b.Subscribe(16)
	defer stopB()

	a.Publish(live.Event{Type: live.Sale, For: 7, Data: map[string]any{"orderId": 3, "code": "AB12", "amount": 150000}})
	for _, c := range []<-chan live.Event{ca, cb} { // a directly, b through PostgreSQL
		e := next(t, c)
		var got []byte
		if raw, ok := e.Data.(json.RawMessage); ok {
			got = raw
		} else {
			got, _ = json.Marshal(e.Data)
		}
		if e.Type != live.Sale || e.For != 7 || e.At == 0 || string(got) != `{"amount":150000,"code":"AB12","orderId":3}` {
			t.Fatalf("event: %+v %s", e, got)
		}
	}
	select { // a does not get its own event twice
	case e := <-ca:
		t.Fatalf("twice: %+v", e)
	case <-time.After(500 * time.Millisecond):
	}

	big := strings.Repeat("x", 20000)
	b.Publish(live.Event{Type: live.Traffic, Data: map[string]any{"pad": big}})
	next(t, cb)
	if e := next(t, ca); e.Type != live.Traffic || !strings.Contains(string(e.Data.(json.RawMessage)), big) {
		t.Fatalf("big event: %v", e.Type)
	}

	// the listeners are cut: each process still gets its own events, and the
	// other's again once they reconnect
	if _, err := st.DB.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name = 'dunvex-live' AND datname = current_database()`); err != nil {
		t.Fatal(err)
	}
	a.Publish(live.Event{Type: live.Alert, Data: map[string]any{"message": "during the cut"}})
	if e := next(t, ca); e.Type != live.Alert {
		t.Fatalf("own event during the cut: %v", e.Type)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		a.Publish(live.Event{Type: live.Alert, Data: map[string]any{"message": "after"}})
		next(t, ca)
		select {
		case e := <-cb:
			if e.Type == live.Alert {
				return // b hears a again
			}
		case <-time.After(time.Second):
		}
	}
	t.Fatal("the listeners did not reconnect")
}
