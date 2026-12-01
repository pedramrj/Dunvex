// Package jobs runs Dunvex's periodic and background work on River
// (github.com/riverqueue/river), a job queue kept in PostgreSQL: the panel's
// backups, operator stats, config checks, threat lists, the bot's notices and
// the analytics series run as periodic jobs, and work that must not be lost
// (a server's update that failed) as jobs with retries.
//
// Only the elected leader of the panel processes schedules the periodic jobs,
// so two panels on one database do the work once. A job can be added inside a
// store transaction (EnqueueTx): it exists only if the transaction commits.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"
)

// Periodic is work done on a schedule.
type Periodic struct {
	Name       string        // the task's name, unique
	Every      time.Duration // how often
	Timeout    time.Duration // the most one run may take (0: 10 minutes)
	RunOnStart bool          // also once when the runner starts
	Run        func(ctx context.Context) error
}

// Task is work enqueued on demand; a failed run is retried with backoff.
type Task struct {
	Name     string
	Attempts int // tries in all (0: 5)
	Timeout  time.Duration
	Run      func(ctx context.Context, payload json.RawMessage) error
}

// waiting are the states in which a periodic run counts as already queued
// (a finished run does not stop the next one)
var waiting = []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning, rivertype.JobStateScheduled}

type periodicArgs struct {
	Task string `json:"task"`
}

func (periodicArgs) Kind() string { return "dunvex.periodic" }

type taskArgs struct {
	Task    string          `json:"task"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

func (taskArgs) Kind() string { return "dunvex.task" }

// Runner runs the jobs.
type Runner struct {
	pool     *pgxpool.Pool
	client   *river.Client[pgx.Tx]
	inserter *river.Client[*sql.Tx]
	tasks    map[string]Task
	mu       sync.Mutex
	ran      map[string]time.Time // last run of each periodic task, for Status
}

// Start migrates River's tables, then runs periodic and the on-demand tasks
// until Stop. db is the store's connection pool (for EnqueueTx).
func Start(ctx context.Context, dsn string, db *sql.DB, periodic []Periodic, tasks []Task) (*Runner, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 6
	cfg.ConnConfig.RuntimeParams["application_name"] = "dunvex-jobs"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Runner, error) {
		pool.Close()
		return nil, err
	}
	driver := riverpgxv5.New(pool)
	mig, err := rivermigrate.New(driver, &rivermigrate.Config{Logger: quietLogger()})
	if err != nil {
		return fail(err)
	}
	if _, err := mig.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return fail(fmt.Errorf("the job queue's tables: %w", err))
	}
	r := &Runner{pool: pool, tasks: map[string]Task{}, ran: map[string]time.Time{}}
	byName := map[string]Periodic{}
	var schedule []*river.PeriodicJob
	for _, p := range periodic {
		p := p
		byName[p.Name] = p
		schedule = append(schedule, river.NewPeriodicJob(river.PeriodicInterval(p.Every),
			func() (river.JobArgs, *river.InsertOpts) {
				// one waiting run of a task at a time; a missed run is simply the next one
				return periodicArgs{Task: p.Name}, &river.InsertOpts{MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: waiting}}
			}, &river.PeriodicJobOpts{ID: p.Name, RunOnStart: p.RunOnStart}))
	}
	for _, t := range tasks {
		r.tasks[t.Name] = t
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &periodicWorker{r: r, tasks: byName})
	river.AddWorker(workers, &taskWorker{r: r})
	client, err := river.NewClient(driver, &river.Config{
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 4}},
		Workers:      workers,
		PeriodicJobs: schedule,
		Logger:       quietLogger(),
		JobTimeout:   10 * time.Minute,
	})
	if err != nil {
		return fail(err)
	}
	if err := client.Start(ctx); err != nil {
		return fail(err)
	}
	r.client = client
	if r.inserter, err = river.NewClient(riverdatabasesql.New(db), &river.Config{SkipUnknownJobCheck: true}); err != nil {
		client.Stop(context.Background())
		return fail(err)
	}
	return r, nil
}

// Stop waits a little for running jobs, then ends the runner.
func (r *Runner) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r.client.Stop(ctx)
	r.pool.Close()
}

// Enqueue adds a run of an on-demand task.
func (r *Runner) Enqueue(ctx context.Context, task string, payload any) error {
	args, opts, err := r.args(task, payload)
	if err != nil {
		return err
	}
	_, err = r.client.Insert(ctx, args, opts)
	return err
}

// EnqueueTx adds a run of a task inside a store transaction: it happens only
// if the transaction commits.
func (r *Runner) EnqueueTx(ctx context.Context, tx *sql.Tx, task string, payload any) error {
	args, opts, err := r.args(task, payload)
	if err != nil {
		return err
	}
	_, err = r.inserter.InsertTx(ctx, tx, args, opts)
	return err
}

func (r *Runner) args(task string, payload any) (taskArgs, *river.InsertOpts, error) {
	t, ok := r.tasks[task]
	if !ok {
		return taskArgs{}, nil, fmt.Errorf("no task %q", task)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return taskArgs{}, nil, err
	}
	attempts := t.Attempts
	if attempts <= 0 {
		attempts = 5
	}
	return taskArgs{Task: task, Payload: raw}, &river.InsertOpts{MaxAttempts: attempts}, nil
}

// Status is when each periodic task last ran in this process.
func (r *Runner) Status() map[string]time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]time.Time{}
	for k, v := range r.ran {
		out[k] = v
	}
	return out
}

type periodicWorker struct {
	river.WorkerDefaults[periodicArgs]
	r     *Runner
	tasks map[string]Periodic
}

func (w *periodicWorker) Timeout(job *river.Job[periodicArgs]) time.Duration {
	if p, ok := w.tasks[job.Args.Task]; ok && p.Timeout > 0 {
		return p.Timeout
	}
	return 10 * time.Minute
}

func (w *periodicWorker) Work(ctx context.Context, job *river.Job[periodicArgs]) error {
	p, ok := w.tasks[job.Args.Task]
	if !ok {
		return river.JobCancel(fmt.Errorf("no periodic task %q here", job.Args.Task))
	}
	err := safe(func() error { return p.Run(ctx) })
	w.r.mu.Lock()
	w.r.ran[p.Name] = time.Now()
	w.r.mu.Unlock()
	if err != nil {
		log.Printf("job %s: %v", p.Name, err)
	}
	return err
}

type taskWorker struct {
	river.WorkerDefaults[taskArgs]
	r *Runner
}

func (w *taskWorker) Timeout(job *river.Job[taskArgs]) time.Duration {
	if t, ok := w.r.tasks[job.Args.Task]; ok && t.Timeout > 0 {
		return t.Timeout
	}
	return 10 * time.Minute
}

func (w *taskWorker) Work(ctx context.Context, job *river.Job[taskArgs]) error {
	t, ok := w.r.tasks[job.Args.Task]
	if !ok {
		return river.JobCancel(fmt.Errorf("no task %q here", job.Args.Task))
	}
	err := safe(func() error { return t.Run(ctx, job.Args.Payload) })
	if err != nil {
		log.Printf("job %s (try %d of %d): %v", t.Name, job.Attempt, job.MaxAttempts, err)
	}
	return err
}

// safe turns a panic in a task into an error, so one task cannot stop the others.
func safe(f func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return f()
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(logWriter{}, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

type logWriter struct{}

func (logWriter) Write(b []byte) (int, error) {
	log.Printf("jobs: %s", b)
	return len(b), nil
}

// ErrStopped is returned for work enqueued after Stop.
var ErrStopped = errors.New("the job runner has stopped")
