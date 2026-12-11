package ops_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/ops"
)

func newConsole(t *testing.T) (*ops.Console, time.Time) {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	return ops.New(1, events.NewBroker(), now), now
}

func TestStartsWithAFullBoardAndHistory(t *testing.T) {
	c, now := newConsole(t)
	snap := c.Snapshot(now)
	if len(snap.KPIs) != 6 || len(snap.Services) != 12 || len(snap.Team) != 8 {
		t.Fatalf("kpis=%d services=%d team=%d", len(snap.KPIs), len(snap.Services), len(snap.Team))
	}
	if len(snap.Load) != 40 || len(snap.KPIs[0].History) != 30 || len(snap.Activity) == 0 {
		t.Fatalf("history not warmed: load=%d kpi=%d activity=%d", len(snap.Load), len(snap.KPIs[0].History), len(snap.Activity))
	}
	open, _ := c.Tasks(ops.Filter{})
	if len(open) < 10 {
		t.Fatalf("only %d open tasks", len(open))
	}
}

func TestFilterAndOrder(t *testing.T) {
	c, _ := newConsole(t)
	all, counts := c.Tasks(ops.Filter{})
	for i := 1; i < len(all); i++ {
		if all[i-1].Priority > all[i].Priority {
			t.Fatalf("not sorted by priority at %d", i)
		}
	}
	running, _ := c.Tasks(ops.Filter{Status: ops.Running})
	if len(running) != counts[ops.Running] {
		t.Fatalf("running tab shows %d, count says %d", len(running), counts[ops.Running])
	}
	for _, task := range running {
		if task.Status != ops.Running {
			t.Fatalf("status filter leaked %s", task.Status)
		}
	}
	svc := all[0].Service
	hits, _ := c.Tasks(ops.Filter{Q: svc})
	if len(hits) == 0 {
		t.Fatalf("search %q found nothing", svc)
	}
	if none, _ := c.Tasks(ops.Filter{Q: "zzz-no-such-thing"}); len(none) != 0 {
		t.Fatalf("search should find nothing, got %d", len(none))
	}
}

func TestCompleteAndEscalate(t *testing.T) {
	c, _ := newConsole(t)
	all, _ := c.Tasks(ops.Filter{})
	var low ops.Task
	for _, task := range all {
		if task.Priority == 3 {
			low = task
			break
		}
	}
	if low.ID == 0 {
		t.Skip("seed produced no P3 task")
	}

	if err := c.Escalate(low.ID, "you"); err != nil {
		t.Fatal(err)
	}
	if err := c.Complete(low.ID, "you"); err != nil {
		t.Fatal(err)
	}
	done, _ := c.Tasks(ops.Filter{Status: ops.Done})
	found := false
	for _, task := range done {
		if task.ID == low.ID {
			found = task.Priority == 2 && task.Progress == 100
		}
	}
	if !found {
		t.Fatalf("task %d not done at P2", low.ID)
	}
	if err := c.Complete(999999, "you"); !errors.Is(err, ops.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestStepMovesTheBoardAndSignals(t *testing.T) {
	c, now := newConsole(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Changes(ctx)
	before := c.Snapshot(now)
	for i := range 60 {
		c.Step(now.Add(time.Duration(i+1) * time.Second))
	}
	<-ch
	after := c.Snapshot(now)
	if before.Activity[0] == after.Activity[0] {
		t.Fatal("a minute passed and nothing happened")
	}
}
