package jobs_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/db/dbtest"
	"github.com/Adam-Evans/ghost-stack/internal/jobs"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func open(t *testing.T) *sql.DB {
	t.Helper()
	conn := dbtest.Open(t)
	return conn
}

func newQueue(t *testing.T, opts jobs.Options) (*jobs.Queue, *clock, *sql.DB) {
	t.Helper()
	conn := open(t)
	c := &clock{now: time.Unix(1_800_000_000, 0)}
	opts.Now = c.Now
	return jobs.New(conn, opts), c, conn
}

func counts(t *testing.T, q *jobs.Queue) map[string]int64 {
	t.Helper()
	cs, err := q.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]int64{}
	for _, c := range cs {
		m[c.State] = c.N
	}
	return m
}

type msg struct{ N int }

func TestEnqueueInsideARolledBackTransactionLeavesNoJob(t *testing.T) {
	q, _, conn := newQueue(t, jobs.Options{})
	ctx := context.Background()
	jobs.Handle(q, "noop", func(context.Context, msg) error { return nil })

	tx, _ := conn.BeginTx(ctx, nil)
	if err := q.Enqueue(ctx, "noop", msg{1}, jobs.Tx(tx)); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	if n, _ := q.Work(ctx); n != 0 {
		t.Fatalf("ran %d jobs from a rolled-back transaction", n)
	}

	tx, _ = conn.BeginTx(ctx, nil)
	q.Enqueue(ctx, "noop", msg{2}, jobs.Tx(tx))
	tx.Commit()
	if n, _ := q.Work(ctx); n != 1 {
		t.Fatalf("ran %d jobs after commit, want 1", n)
	}
}

func TestEachJobRunsExactlyOnceAcrossWorkers(t *testing.T) {
	q, _, _ := newQueue(t, jobs.Options{Workers: 8, Poll: 10 * time.Millisecond})
	ctx := context.Background()
	const total = 1000
	var seen [total]atomic.Int32
	var done atomic.Int32
	jobs.Handle(q, "count", func(_ context.Context, m msg) error {
		seen[m.N].Add(1)
		done.Add(1)
		return nil
	})
	for i := range total {
		if err := q.Enqueue(ctx, "count", msg{i}); err != nil {
			t.Fatal(err)
		}
	}
	runCtx, stop := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() { q.Run(runCtx); close(finished) }()
	deadline := time.Now().Add(20 * time.Second)
	for done.Load() < total && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	<-finished

	for i := range total {
		if n := seen[i].Load(); n != 1 {
			t.Fatalf("job %d ran %d times", i, n)
		}
	}
	if c := counts(t, q); len(c) != 0 {
		t.Fatalf("left behind: %v", c)
	}
	t.Logf("%d jobs across 8 workers", total)
}

// Two app instances share one database: SKIP LOCKED must keep them from taking
// the same job, and neither may stall the other.
func TestTwoProcessesShareTheWorkExactlyOnce(t *testing.T) {
	url := dbtest.New(t)
	const total = 1000
	var seen [total]atomic.Int32
	var done atomic.Int32
	var byProcess [2]atomic.Int32
	queues := make([]*jobs.Queue, 2)
	for p := range queues {
		queues[p] = jobs.New(dbtest.Connect(t, url), jobs.Options{Workers: 8, Poll: 10 * time.Millisecond})
		jobs.Handle(queues[p], "count", func(_ context.Context, m msg) error {
			seen[m.N].Add(1)
			byProcess[p].Add(1)
			done.Add(1)
			return nil
		})
	}
	ctx := context.Background()
	for i := range total {
		if err := queues[i%2].Enqueue(ctx, "count", msg{i}); err != nil {
			t.Fatal(err)
		}
	}
	runCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for _, q := range queues {
		wg.Go(func() { q.Run(runCtx) })
	}
	deadline := time.Now().Add(20 * time.Second)
	for done.Load() < total && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	stop()
	wg.Wait()

	for i := range total {
		if n := seen[i].Load(); n != 1 {
			t.Fatalf("job %d ran %d times", i, n)
		}
	}
	if byProcess[0].Load() == 0 || byProcess[1].Load() == 0 {
		t.Fatalf("one process did all the work: %d / %d", byProcess[0].Load(), byProcess[1].Load())
	}
	t.Logf("%d jobs: %d in process A, %d in process B", total, byProcess[0].Load(), byProcess[1].Load())
}

func TestFailuresBackOffThenDie(t *testing.T) {
	q, c, _ := newQueue(t, jobs.Options{MaxAttempts: 3})
	ctx := context.Background()
	var runs int
	jobs.Handle(q, "flaky", func(context.Context, msg) error { runs++; return errors.New("smtp: connection refused") })
	q.Enqueue(ctx, "flaky", msg{})

	waits := []time.Duration{10 * time.Second, 20 * time.Second}
	for i, base := range waits {
		q.Work(ctx)
		c.Add(base*8/10 - time.Second) // just before the earliest jittered retry
		if n, _ := q.Work(ctx); n != 0 {
			t.Fatalf("attempt %d: retried before its backoff", i+1)
		}
		c.Add(base*4/10 + 2*time.Second) // past the latest
	}
	q.Work(ctx)
	if runs != 3 {
		t.Fatalf("ran %d times, want 3", runs)
	}
	dead, _ := q.DeadJobs(ctx)
	if len(dead) != 1 || dead[0].Attempts != 3 || dead[0].LastError != "smtp: connection refused" {
		t.Fatalf("dead = %+v", dead)
	}
}

func TestPermanentErrorsPanicsAndUnknownKindsAreHandled(t *testing.T) {
	q, _, conn := newQueue(t, jobs.Options{})
	ctx := context.Background()
	jobs.Handle(q, "bad-input", func(context.Context, msg) error { return jobs.Permanent(errors.New("no such user")) })
	jobs.Handle(q, "panics", func(context.Context, msg) error { panic("nil map") })
	q.Enqueue(ctx, "bad-input", msg{})
	q.Enqueue(ctx, "panics", msg{})
	conn.Exec(`INSERT INTO jobs (kind, payload, run_at, max_attempts, created_at) VALUES ('renamed-kind', '{}', 0, 5, 0)`)

	if _, err := q.Work(ctx); err != nil {
		t.Fatal(err)
	}
	dead, _ := q.DeadJobs(ctx)
	if len(dead) != 2 || dead[0].Kind != "bad-input" || dead[1].Kind != "renamed-kind" {
		t.Fatalf("dead = %+v, want bad-input and renamed-kind", dead)
	}
	if c := counts(t, q); c["queued"] != 1 { // the panic, waiting to retry
		t.Fatalf("counts = %v", c)
	}
	if err := q.Enqueue(ctx, "typo", msg{}); err == nil {
		t.Fatal("enqueued a kind with no handler")
	}
}

func TestJobsAbandonedByACrashAreTakenAgain(t *testing.T) {
	q, c, conn := newQueue(t, jobs.Options{Timeout: time.Minute})
	ctx := context.Background()
	var runs int
	jobs.Handle(q, "work", func(context.Context, msg) error { runs++; return nil })
	start := c.Now().Unix()
	// As a process that died mid-job leaves it: running, lock still held.
	if _, err := conn.Exec(`INSERT INTO jobs (kind, payload, state, run_at, attempts, max_attempts, locked_until, created_at)
		VALUES ('work', '{}', 'running', $1, 1, 5, $2, $3)`, start, start+120, start); err != nil {
		t.Fatal(err)
	}

	q.Work(ctx)
	if runs != 0 {
		t.Fatal("took a job whose lock hadn't expired")
	}
	c.Add(3 * time.Minute)
	q.Work(ctx)
	if runs != 1 {
		t.Fatalf("abandoned job ran %d times after its lock expired, want 1", runs)
	}
}

func TestShutdownReleasesRunningJobsWithoutCountingTheAttempt(t *testing.T) {
	q, _, conn := newQueue(t, jobs.Options{Grace: 50 * time.Millisecond, Poll: 5 * time.Millisecond})
	ctx, stop := context.WithCancel(context.Background())
	started := make(chan struct{})
	jobs.Handle(q, "slow", func(ctx context.Context, _ msg) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	q.Enqueue(ctx, "slow", msg{})
	finished := make(chan struct{})
	go func() { q.Run(ctx); close(finished) }()
	<-started
	stop()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't return after the grace period")
	}
	var state string
	var attempts int
	conn.QueryRow(`SELECT state, attempts FROM jobs WHERE kind = 'slow'`).Scan(&state, &attempts)
	if state != "queued" || attempts != 0 {
		t.Fatalf("after shutdown: state %q attempts %d, want queued and 0", state, attempts)
	}
}

func TestSchedulesNeverPileUp(t *testing.T) {
	q, _, conn := newQueue(t, jobs.Options{})
	ctx := context.Background()
	jobs.Handle(q, "report", func(context.Context, struct{}) error { return nil })
	for range 5 { // what five ticks of Every do while the job waits
		if err := q.Enqueue(ctx, "report", struct{}{}, jobs.Unique("every:report")); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	conn.QueryRow(`SELECT count(*) FROM jobs WHERE kind = 'report'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d waiting, want 1", n)
	}
	q.Work(ctx)
	q.Enqueue(ctx, "report", struct{}{}, jobs.Unique("every:report"))
	conn.QueryRow(`SELECT count(*) FROM jobs WHERE kind = 'report'`).Scan(&n)
	if n != 1 {
		t.Fatal("couldn't enqueue again after the last one finished")
	}
}

func TestEveryFiresWhileRunning(t *testing.T) {
	q, _, _ := newQueue(t, jobs.Options{Poll: 5 * time.Millisecond})
	ran := make(chan struct{}, 10)
	jobs.Handle(q, "tick", func(context.Context, struct{}) error { ran <- struct{}{}; return nil })
	q.Every("tick", 20*time.Millisecond, struct{}{})
	ctx, stop := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { q.Run(ctx); close(finished) }()
	for i := range 3 {
		select {
		case <-ran:
		case <-time.After(5 * time.Second):
			t.Fatalf("tick %d never ran", i+1)
		}
	}
	stop()
	<-finished
}

func TestDeadJobsArePruned(t *testing.T) {
	q, c, _ := newQueue(t, jobs.Options{MaxAttempts: 1, DeadFor: time.Hour})
	ctx := context.Background()
	jobs.Handle(q, "fails", func(context.Context, msg) error { return errors.New("nope") })
	q.Enqueue(ctx, "fails", msg{})
	q.Work(ctx)
	c.Add(2 * time.Hour)
	q.Enqueue(ctx, "jobs.prune", struct{}{})
	q.Work(ctx)
	if dead, _ := q.DeadJobs(ctx); len(dead) != 0 {
		t.Fatalf("dead jobs older than DeadFor kept: %+v", dead)
	}
}

func BenchmarkEnqueueAndRun(b *testing.B) {
	conn := dbtest.Open(b)
	defer conn.Close()
	q := jobs.New(conn, jobs.Options{})
	jobs.Handle(q, "noop", func(context.Context, msg) error { return nil })
	ctx := context.Background()
	b.ResetTimer()
	for i := range b.N {
		q.Enqueue(ctx, "noop", msg{i})
	}
	q.Work(ctx)
}

// The claim runs once per job, so it must stay an index lookup. Joining its two
// conditions with OR once made the claim sort every due job.
func TestClaimPlanUsesIndexesOnly(t *testing.T) {
	src, err := os.ReadFile("../db/queries.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(src), "-- name: ClaimJob :one")
	stmt, _, _ := strings.Cut(rest, ";")
	stmt = regexp.MustCompile(`sqlc\.arg\(\w+\)`).ReplaceAllString(stmt, "0")
	ctx := context.Background()
	conn, err := open(t).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// An empty table makes a sequential scan the cheapest plan; forbid it so the
	// plan shows whether an index can serve the claim at all.
	if _, err := conn.ExecContext(ctx, "SET enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.QueryContext(ctx, "EXPLAIN "+stmt)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		rows.Scan(&line)
		plan = append(plan, line)
	}
	joined := strings.Join(plan, "\n")
	if strings.Contains(joined, "Sort") || strings.Contains(joined, "Seq Scan") {
		t.Fatalf("claim plan sorts or scans:\n%s", joined)
	}
}
