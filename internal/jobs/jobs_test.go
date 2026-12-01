package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedramrj/dunvex/internal/pgtest"
	"github.com/pedramrj/dunvex/internal/store"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Main(m)) }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 150; i++ {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s did not happen", what)
}

// Periodic work runs once across two panel processes; a failing task is
// retried; a job added in a transaction exists only if it commits.
func TestRunner(t *testing.T) {
	dsn := pgtest.DSN(t)
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	var ticks, tries, sent atomic.Int64
	var got atomic.Value
	periodic := []Periodic{{Name: "tick", Every: 300 * time.Millisecond, RunOnStart: true, Run: func(context.Context) error { ticks.Add(1); return nil }}}
	tasks := []Task{
		{Name: "flaky", Attempts: 3, Run: func(ctx context.Context, p json.RawMessage) error {
			if tries.Add(1) < 2 {
				return errors.New("not yet")
			}
			got.Store(string(p))
			return nil
		}},
		{Name: "notice", Run: func(ctx context.Context, p json.RawMessage) error { sent.Add(1); return nil }},
	}
	a, err := Start(ctx, dsn, st.DB, periodic, tasks)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	b, err := Start(ctx, dsn, st.DB, periodic, tasks) // a second process
	if err != nil {
		t.Fatal(err)
	}
	defer b.Stop()

	waitFor(t, "periodic runs", func() bool { return ticks.Load() >= 3 })

	if err := a.Enqueue(ctx, "flaky", map[string]int{"node": 7}); err != nil {
		t.Fatal(err)
	}
	// River retries after a backoff of a second or more
	for i := 0; i < 600 && got.Load() == nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	var payload map[string]int
	if s, _ := got.Load().(string); json.Unmarshal([]byte(s), &payload) != nil || payload["node"] != 7 || tries.Load() != 2 {
		t.Fatalf("retried task: %v after %d tries", got.Load(), tries.Load())
	}

	// in a transaction: rolled back, nothing; committed, it runs
	tx, _ := st.DB.Begin()
	if err := a.EnqueueTx(ctx, tx, "notice", "rolled back"); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	tx, _ = st.DB.Begin()
	if err := a.EnqueueTx(ctx, tx, "notice", "kept"); err != nil {
		t.Fatal(err)
	}
	tx.Commit()
	waitFor(t, "the committed job", func() bool { return sent.Load() == 1 })
	time.Sleep(time.Second)
	if sent.Load() != 1 {
		t.Fatalf("notices sent: %d", sent.Load())
	}
	if err := a.Enqueue(ctx, "nothing", nil); err == nil {
		t.Fatal("an unknown task")
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM river_job WHERE kind = 'dunvex.periodic' AND state IN ('available', 'scheduled')`).Scan(&n)
	if n > 1 {
		t.Fatalf("%d periodic runs waiting: two processes scheduled them", n)
	}
}
