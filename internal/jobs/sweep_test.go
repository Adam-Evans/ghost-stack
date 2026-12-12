package jobs_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/jobs"
)

// TestWorkerSweep measures throughput by worker count for docs/performance.md.
// It takes about two minutes, so it runs only with SWEEP=1.
func TestWorkerSweep(t *testing.T) {
	if os.Getenv("SWEEP") == "" {
		t.Skip("set SWEEP=1")
	}
	for _, c := range []struct {
		name string
		n    int
		work time.Duration
	}{{"no-op", 4000, 0}, {"5ms I/O", 2000, 5 * time.Millisecond}} {
		for _, workers := range []int{1, 2, 4, 8, 16, 32} {
			var best float64
			for range 3 {
				conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "s.db"))
				if err != nil {
					t.Fatal(err)
				}
				q := jobs.New(conn, jobs.Options{Workers: workers, Poll: 2 * time.Millisecond})
				var done atomic.Int64
				jobs.Handle(q, "w", func(context.Context, struct{}) error {
					if c.work > 0 {
						time.Sleep(c.work)
					}
					done.Add(1)
					return nil
				})
				ctx := context.Background()
				tx, _ := conn.BeginTx(ctx, nil)
				for range c.n {
					q.Enqueue(ctx, "w", struct{}{}, jobs.Tx(tx))
				}
				tx.Commit()
				runCtx, stop := context.WithCancel(ctx)
				fin := make(chan struct{})
				start := time.Now()
				go func() { q.Run(runCtx); close(fin) }()
				for done.Load() < int64(c.n) {
					time.Sleep(time.Millisecond)
				}
				el := time.Since(start)
				stop()
				<-fin
				conn.Close()
				best = max(best, float64(c.n)/el.Seconds())
			}
			fmt.Printf("%-8s workers=%-3d %8.0f jobs/s\n", c.name, workers, best)
		}
	}
}
