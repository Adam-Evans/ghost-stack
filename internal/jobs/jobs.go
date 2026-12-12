// Package jobs runs background work from a queue in SQLite: no Redis, no
// broker, and a job enqueued inside a transaction exists only if that
// transaction commits.
//
// Delivery is at least once. A job that finishes its work but dies before it's
// marked done runs again, so handlers that send or charge something should
// tolerate a repeat.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/obs"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// Options tune a Queue. Zero values pick the defaults.
type Options struct {
	Workers     int           // default 16; see docs/performance.md to size it
	Timeout     time.Duration // per job; default 1 minute
	MaxAttempts int           // default 5
	Grace       time.Duration // how long Run waits for running jobs at shutdown; default 8 s
	Poll        time.Duration // how often idle workers look for due jobs; default 1 s
	DeadFor     time.Duration // how long dead jobs are kept; default 7 days
	Log         *slog.Logger
	Now         func() time.Time
}

// Queue stores jobs and runs their handlers. Register handlers and schedules
// before calling Run.
type Queue struct {
	db        store.DBTX
	q         *store.Queries
	opts      Options
	handlers  map[string]func(context.Context, []byte) error
	schedules []schedule
	wake      chan struct{}
	// writes serialises the queue's own bookkeeping. SQLite allows one writer, and
	// workers that collide wait in its busy handler, which sleeps. Measured with
	// 5 ms handlers: without this, throughput stalls near 950 jobs/s from 8
	// workers on; with it, 32 workers reach 5,200 (TestWorkerSweep).
	writes sync.Mutex
}

type schedule struct {
	kind    string
	every   time.Duration
	payload any
}

// New returns a Queue over db, normally the app's *sql.DB.
func New(db store.DBTX, opts Options) *Queue {
	if opts.Workers <= 0 {
		opts.Workers = 16
	}
	if opts.Timeout <= 0 {
		opts.Timeout = time.Minute
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 5
	}
	if opts.Grace <= 0 {
		opts.Grace = 8 * time.Second
	}
	if opts.Poll <= 0 {
		opts.Poll = time.Second
	}
	if opts.DeadFor <= 0 {
		opts.DeadFor = 7 * 24 * time.Hour
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	q := &Queue{db: db, q: store.New(db), opts: opts, handlers: map[string]func(context.Context, []byte) error{}, wake: make(chan struct{}, 1)}
	Handle(q, "jobs.prune", func(ctx context.Context, _ struct{}) error {
		_, err := q.q.DeleteDeadJobs(ctx, q.opts.Now().Add(-q.opts.DeadFor).Unix())
		return err
	})
	q.Every("jobs.prune", 24*time.Hour, struct{}{})
	return q
}

// Handle registers fn for jobs of this kind. The payload is decoded from JSON
// into T; one that doesn't decode kills the job rather than retrying it.
func Handle[T any](q *Queue, kind string, fn func(context.Context, T) error) {
	q.handlers[kind] = func(ctx context.Context, payload []byte) error {
		var v T
		if err := json.Unmarshal(payload, &v); err != nil {
			return Permanent(fmt.Errorf("decode payload: %w", err))
		}
		return fn(ctx, v)
	}
}

// Every enqueues a job of this kind now and then once per interval while Run
// runs. At most one is ever waiting, so a slow job or a restart can't pile
// them up.
func (q *Queue) Every(kind string, interval time.Duration, payload any) {
	q.schedules = append(q.schedules, schedule{kind, interval, payload})
}

// Option changes one Enqueue call.
type Option func(*enqueue)

type enqueue struct {
	db     store.DBTX
	at     time.Time
	max    int
	unique string
}

// Tx enqueues inside a transaction: the job exists only if it commits.
func Tx(tx store.DBTX) Option { return func(e *enqueue) { e.db = tx } }

// At delays the job until t.
func At(t time.Time) Option { return func(e *enqueue) { e.at = t } }

// MaxAttempts overrides the queue's default for this job.
func MaxAttempts(n int) Option { return func(e *enqueue) { e.max = n } }

// Unique skips the enqueue while another job with this key is waiting or running.
func Unique(key string) Option { return func(e *enqueue) { e.unique = key } }

// Enqueue stores a job. payload is encoded as JSON.
func (q *Queue) Enqueue(ctx context.Context, kind string, payload any, opts ...Option) error {
	if _, ok := q.handlers[kind]; !ok {
		return fmt.Errorf("jobs: no handler for %q", kind)
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("jobs: encode %s payload: %w", kind, err)
	}
	e := enqueue{db: q.db, at: q.opts.Now(), max: q.opts.MaxAttempts}
	for _, o := range opts {
		o(&e)
	}
	err = store.New(e.db).EnqueueJob(ctx, store.EnqueueJobParams{
		Kind: kind, Payload: b, RunAt: e.at.Unix(), MaxAttempts: int64(e.max),
		UniqueKey: sql.NullString{String: e.unique, Valid: e.unique != ""}, CreatedAt: q.opts.Now().Unix(),
	})
	if err != nil {
		return err
	}
	// Inside an open transaction the woken worker won't see the job yet; it's
	// picked up at the next poll instead.
	q.notify()
	return nil
}

// Run works jobs and fires schedules until ctx is cancelled, then waits up to
// Grace for running jobs. Any still running after that are cancelled and put
// back, without counting the attempt. A handler that ignores its context
// delays shutdown until it returns.
func (q *Queue) Run(ctx context.Context) {
	// Handlers outlive ctx by the grace period, so they get their own context.
	work, cancelWork := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelWork()

	var wg sync.WaitGroup
	for _, s := range q.schedules {
		wg.Go(func() { q.schedule(ctx, s) })
	}
	for range q.opts.Workers {
		wg.Go(func() { q.worker(ctx, work) })
	}
	<-ctx.Done()

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(q.opts.Grace):
		cancelWork()
		<-done
	}
}

// Work runs every job that's due, one at a time, and returns how many ran.
// It's for tests and one-off commands; servers use Run.
func (q *Queue) Work(ctx context.Context) (int, error) {
	n := 0
	for {
		ran, err := q.runOne(ctx)
		if err != nil || !ran {
			return n, err
		}
		n++
	}
}

func (q *Queue) schedule(ctx context.Context, s schedule) {
	t := time.NewTicker(s.every)
	defer t.Stop()
	for {
		if err := q.Enqueue(ctx, s.kind, s.payload, Unique("every:"+s.kind)); err != nil && ctx.Err() == nil {
			q.opts.Log.ErrorContext(ctx, "schedule enqueue failed", "kind", s.kind, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (q *Queue) worker(stop, work context.Context) {
	for stop.Err() == nil {
		ran, err := q.runOne(work)
		if err != nil {
			q.opts.Log.ErrorContext(work, "job queue error", "err", err)
		}
		if ran {
			q.notify() // more may be due: let another worker share them
			continue
		}
		select {
		case <-stop.Done():
		case <-q.wake:
		case <-time.After(q.opts.Poll):
		}
	}
}

func (q *Queue) notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// runOne claims one due job and runs it. ran is false when nothing was due.
func (q *Queue) runOne(work context.Context) (ran bool, err error) {
	now := q.opts.Now()
	q.writes.Lock()
	job, err := q.q.ClaimJob(work, store.ClaimJobParams{
		Now: now.Unix(),
		// Twice the timeout: past that, the process that claimed it must have died.
		LockedUntil: now.Add(2 * q.opts.Timeout).Unix(),
	})
	q.writes.Unlock()
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Bookkeeping after the handler must succeed even while shutting down.
	db := context.WithoutCancel(work)
	log := q.opts.Log.With("job_id", job.ID, "kind", job.Kind, "attempt", job.Attempts)

	handler, ok := q.handlers[job.Kind]
	if !ok || job.Attempts > job.MaxAttempts {
		q.writes.Lock()
		defer q.writes.Unlock()
	}
	switch {
	case !ok:
		return true, q.kill(db, log, job.ID, fmt.Errorf("no handler registered for %q", job.Kind))
	case job.Attempts > job.MaxAttempts:
		// Only reachable by reclaiming: the job keeps taking the process down with it.
		return true, q.kill(db, log, job.ID, errors.New("abandoned on every attempt (did the process crash?)"))
	}

	ctx, cancel := context.WithTimeout(work, q.opts.Timeout)
	start := time.Now()
	err = call(ctx, handler, job.Payload)
	cancel()

	q.writes.Lock()
	defer q.writes.Unlock()
	switch {
	case err == nil:
		log.DebugContext(db, "job done", "ms", time.Since(start).Milliseconds())
		return true, q.q.FinishJob(db, job.ID)
	case work.Err() != nil:
		log.InfoContext(db, "job released at shutdown", "err", err)
		return true, q.q.ReleaseJob(db, job.ID)
	case isPermanent(err) || job.Attempts >= job.MaxAttempts:
		return true, q.kill(db, log, job.ID, err)
	default:
		next := q.opts.Now().Add(backoff(int(job.Attempts)))
		log.WarnContext(db, "job failed, will retry", "err", err, "retry_at", next)
		return true, q.q.RetryJob(db, store.RetryJobParams{ID: job.ID, RunAt: next.Unix(), LastError: err.Error()})
	}
}

func (q *Queue) kill(ctx context.Context, log *slog.Logger, id int64, err error) error {
	log.ErrorContext(ctx, "job dead", "err", err)
	obs.CaptureError(ctx, fmt.Errorf("job %d dead: %w", id, err))
	return q.q.KillJob(ctx, store.KillJobParams{ID: id, RunAt: q.opts.Now().Unix(), LastError: err.Error()})
}

// call runs a handler, turning a panic into an error so one bad job can't stop a worker.
func call(ctx context.Context, h func(context.Context, []byte) error, payload []byte) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return h(ctx, payload)
}

// backoff is 10 s, 20 s, 40 s … capped at an hour, ±20 % so jobs that failed
// together don't all retry in the same second.
func backoff(attempt int) time.Duration {
	d := 10 * time.Second << min(attempt-1, 9)
	d = min(d, time.Hour)
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

// Permanent marks an error that retrying won't fix; the job goes straight to dead.
func Permanent(err error) error { return permanentError{err} }

func isPermanent(err error) bool {
	_, ok := errors.AsType[permanentError](err)
	return ok
}

// Count is how many jobs are in one state.
type Count struct {
	State string
	N     int64
}

// Counts reports jobs by state, for health pages and tests.
func (q *Queue) Counts(ctx context.Context) ([]Count, error) {
	rows, err := q.q.JobCounts(ctx)
	out := make([]Count, len(rows))
	for i, r := range rows {
		out[i] = Count{r.State, r.N}
	}
	return out, err
}

// Dead is a job that ran out of attempts.
type Dead struct {
	ID        int64
	Kind      string
	Attempts  int64
	LastError string
}

// DeadJobs lists jobs that ran out of attempts, oldest first.
func (q *Queue) DeadJobs(ctx context.Context) ([]Dead, error) {
	rows, err := q.q.DeadJobs(ctx)
	out := make([]Dead, len(rows))
	for i, r := range rows {
		out[i] = Dead(r)
	}
	return out, err
}
