// Package ops simulates a team's operations console for the /ops demo: a task
// queue that moves on its own, service health, an on-call rota and an activity
// log. It is in-memory on purpose: the demo is about rendering and live updates,
// not storage. Replace Console with your own feature and the page shape still fits.
package ops

import (
	"context"
	"errors"
	"fmt"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/events"
)

// Status is where a task is in its life.
type Status string

const (
	Queued  Status = "queued"
	Running Status = "running"
	Blocked Status = "blocked"
	Done    Status = "done"
)

// Statuses in the order the console shows them.
var Statuses = []Status{Queued, Running, Blocked, Done}

// Task is one piece of work on the board.
type Task struct {
	ID       int
	Title    string
	Service  string
	Owner    string
	Priority int // 1 is most urgent
	Status   Status
	Progress int // 0-100
	Opened   time.Time
	Updated  time.Time
}

// Service is one system's current health.
type Service struct {
	Name    string
	State   string // "ok", "degraded" or "down"
	Latency time.Duration
}

// Member is a person on the team.
type Member struct {
	Name   string
	Role   string
	OnCall bool
	Active int // tasks they are running
}

// Activity is one line in the log, newest first.
type Activity struct {
	At   time.Time
	Who  string
	Text string
	Kind string // "done", "start", "block", "open", "escalate", "health"
}

// KPI is a headline number with its recent history for a sparkline.
type KPI struct {
	Label    string // marked for translation; translate it where it's shown
	Value    string
	Hint     string // marked for translation, with HintArgs for its placeholders
	HintArgs []any
	Bad      bool
	History  []int
}

// LoadPoint is the queue's shape at one tick.
type LoadPoint struct{ Queued, Running, Blocked int }

// Snapshot is everything on the console except the task table, which is
// fetched per tab because each tab has its own filters.
type Snapshot struct {
	At       time.Time
	KPIs     []KPI
	Services []Service
	Team     []Member
	Activity []Activity
	Load     []LoadPoint
}

// Filter narrows the task table.
type Filter struct {
	Q        string
	Status   Status // empty means open tasks (not done)
	Priority int    // 0 means any
}

// Counts are task totals per status for the current search, shown on the tabs.
type Counts map[Status]int

// ErrNotFound means no task has that ID.
var ErrNotFound = errors.New("task not found")

const (
	topic       = "ops"
	historyLen  = 30
	loadLen     = 40
	activityLen = 14
	maxTasks    = 48
	doneKeep    = 2 * time.Minute
)

// Console holds the simulated organisation.
type Console struct {
	mu        sync.Mutex
	rng       *rand.Rand
	events    *events.Broker
	tasks     []*Task
	nextID    int
	services  []Service
	team      []Member
	activity  []Activity
	load      []LoadPoint
	history   map[string][]int
	doneTimes []time.Time
	doneTotal int
}

var (
	teamSeed = []Member{
		{Name: "Priya", Role: "SRE", OnCall: true},
		{Name: "Marco", Role: "Backend"},
		{Name: "Jun", Role: "Platform", OnCall: true},
		{Name: "Aisha", Role: "Data"},
		{Name: "Tomás", Role: "Backend"},
		{Name: "Elena", Role: "Security"},
		{Name: "Sam", Role: "Frontend"},
		{Name: "Noor", Role: "SRE"},
	}
	serviceNames = []string{"gateway", "auth", "billing", "search", "notify", "payments",
		"reports", "inventory", "media", "webhooks", "scheduler", "analytics"}
	verbs   = []string{"Rotate", "Migrate", "Reindex", "Patch", "Backfill", "Scale", "Investigate", "Upgrade", "Purge", "Audit", "Replay", "Compact"}
	objects = []string{"TLS certificates", "orders table", "search shard", "base image CVE", "invoice ledger", "worker pool",
		"p95 regression", "Postgres minor", "CDN cache", "IAM roles", "failed webhooks", "event store"}
)

// New builds a console with a believable starting board. The seed makes tests reproducible.
func New(seed uint64, ev *events.Broker, now time.Time) *Console {
	c := &Console{
		rng:     rand.New(rand.NewPCG(seed, seed^0xa0761d6478bd642f)),
		events:  ev,
		nextID:  1040,
		team:    slices.Clone(teamSeed),
		history: map[string][]int{},
	}
	for _, name := range serviceNames {
		c.services = append(c.services, Service{Name: name, State: "ok", Latency: c.latency(40)})
	}
	for range 22 {
		t := c.newTask(now.Add(-time.Duration(c.rng.IntN(3600)) * time.Second))
		switch r := c.rng.Float64(); {
		case r < 0.45:
			c.start(t, now)
			t.Progress = c.rng.IntN(80)
		case r < 0.55:
			c.start(t, now)
			t.Status = Blocked
			t.Progress = 10 + c.rng.IntN(50)
		}
	}
	// Warm up so charts and the log have history on first load.
	for i := range loadLen {
		c.Step(now.Add(time.Duration(i-loadLen) * time.Second))
	}
	return c
}

// Run steps once a second until ctx ends.
func (c *Console) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			c.Step(now)
		}
	}
}

// Step advances the board by one second and signals subscribers.
func (c *Console) Step(now time.Time) {
	c.mu.Lock()
	running := 0
	for _, t := range c.tasks {
		switch t.Status {
		case Running:
			t.Progress += 2 + c.rng.IntN(7) + 3*(3-t.Priority)
			t.Updated = now
			if t.Progress >= 100 {
				c.finish(t, t.Owner, now)
				continue
			}
			if c.rng.Float64() < 0.015 {
				t.Status = Blocked
				c.log(now, t.Owner, fmt.Sprintf("blocked on #%d %s", t.ID, t.Title), "block")
				continue
			}
			running++
		case Blocked:
			if c.rng.Float64() < 0.12 {
				t.Status, t.Updated = Running, now
				c.log(now, t.Owner, fmt.Sprintf("unblocked #%d", t.ID), "start")
			}
		}
	}
	// Start the most urgent queued work while there is capacity.
	if running < 12 {
		if t := c.nextQueued(); t != nil && c.rng.Float64() < 0.6 {
			c.start(t, now)
			c.log(now, t.Owner, fmt.Sprintf("picked up #%d %s", t.ID, t.Title), "start")
		}
	}
	if c.rng.Float64() < 0.33 && c.openCount() < maxTasks {
		t := c.newTask(now)
		c.log(now, "pager", fmt.Sprintf("opened P%d #%d %s on %s", t.Priority, t.ID, t.Title, t.Service), "open")
	}
	c.stepServices(now)
	c.prune(now)
	c.record()
	c.mu.Unlock()

	c.signal()
}

// Snapshot returns a copy of everything but the task table.
func (c *Console) Snapshot(now time.Time) Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Snapshot{
		At:       now,
		KPIs:     c.kpis(now),
		Services: slices.Clone(c.services),
		Team:     c.teamWithLoad(),
		Activity: slices.Clone(c.activity),
		Load:     slices.Clone(c.load),
	}
}

// Tasks returns the tasks matching f, most urgent first, and the per-status
// counts for f's search and priority (so the tabs show what each would hold).
func (c *Console) Tasks(f Filter) ([]Task, Counts) {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := strings.ToLower(strings.TrimSpace(f.Q))
	counts := Counts{}
	var out []Task
	for _, t := range c.tasks {
		if f.Priority != 0 && t.Priority != f.Priority {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(fmt.Sprintf("#%d %s %s %s", t.ID, t.Title, t.Service, t.Owner)), q) {
			continue
		}
		counts[t.Status]++
		if (f.Status == "" && t.Status != Done) || t.Status == f.Status {
			out = append(out, *t)
		}
	}
	slices.SortStableFunc(out, func(a, b Task) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return b.ID - a.ID
	})
	return out, counts
}

// Complete marks a task done on behalf of who.
func (c *Console) Complete(id int, who string) error {
	c.mu.Lock()
	t := c.find(id)
	if t == nil {
		c.mu.Unlock()
		return ErrNotFound
	}
	if t.Status != Done {
		c.finish(t, who, time.Now())
	}
	c.mu.Unlock()
	c.signal()
	return nil
}

// Escalate raises a task's priority by one step (P1 is the ceiling).
func (c *Console) Escalate(id int, who string) error {
	c.mu.Lock()
	t := c.find(id)
	if t == nil {
		c.mu.Unlock()
		return ErrNotFound
	}
	if t.Priority > 1 && t.Status != Done {
		t.Priority--
		t.Updated = time.Now()
		c.log(t.Updated, who, fmt.Sprintf("escalated #%d to P%d", t.ID, t.Priority), "escalate")
	}
	c.mu.Unlock()
	c.signal()
	return nil
}

// Changes signals after every change until ctx ends. Signals carry no data.
func (c *Console) Changes(ctx context.Context) <-chan events.Event {
	return c.events.Subscribe(ctx, topic)
}

func (c *Console) signal() { c.events.Publish(events.Event{Topic: topic}) }

// The helpers below expect mu to be held.

func (c *Console) newTask(at time.Time) *Task {
	p := 3
	switch r := c.rng.Float64(); {
	case r < 0.12:
		p = 1
	case r < 0.5:
		p = 2
	}
	c.nextID++
	t := &Task{
		ID:       c.nextID,
		Title:    verbs[c.rng.IntN(len(verbs))] + " " + objects[c.rng.IntN(len(objects))],
		Service:  serviceNames[c.rng.IntN(len(serviceNames))],
		Priority: p,
		Status:   Queued,
		Opened:   at,
		Updated:  at,
	}
	c.tasks = append(c.tasks, t)
	return t
}

func (c *Console) start(t *Task, now time.Time) {
	t.Status, t.Updated = Running, now
	t.Owner = c.leastLoaded()
}

func (c *Console) finish(t *Task, who string, now time.Time) {
	t.Status, t.Progress, t.Updated = Done, 100, now
	c.doneTimes = append(c.doneTimes, now)
	c.doneTotal++
	if who == "" {
		who = "someone"
	}
	c.log(now, who, fmt.Sprintf("completed #%d %s", t.ID, t.Title), "done")
}

func (c *Console) nextQueued() *Task {
	var best *Task
	for _, t := range c.tasks {
		if t.Status == Queued && (best == nil || t.Priority < best.Priority) {
			best = t
		}
	}
	return best
}

func (c *Console) leastLoaded() string {
	load := map[string]int{}
	for _, t := range c.tasks {
		if t.Status == Running || t.Status == Blocked {
			load[t.Owner]++
		}
	}
	best := c.team[c.rng.IntN(len(c.team))].Name
	for _, m := range c.team {
		if load[m.Name] < load[best] {
			best = m.Name
		}
	}
	return best
}

func (c *Console) find(id int) *Task {
	for _, t := range c.tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (c *Console) openCount() int {
	n := 0
	for _, t := range c.tasks {
		if t.Status != Done {
			n++
		}
	}
	return n
}

func (c *Console) log(at time.Time, who, text, kind string) {
	c.activity = append([]Activity{{At: at, Who: who, Text: text, Kind: kind}}, c.activity...)
	if len(c.activity) > activityLen {
		c.activity = c.activity[:activityLen]
	}
}

func (c *Console) latency(base int) time.Duration {
	return time.Duration(base+c.rng.IntN(base)) * time.Millisecond
}

func (c *Console) stepServices(now time.Time) {
	for i := range c.services {
		s := &c.services[i]
		switch {
		case s.State == "ok" && c.rng.Float64() < 0.006:
			s.State = "degraded"
			c.log(now, "monitor", s.Name+" degraded", "health")
		case s.State == "degraded" && c.rng.Float64() < 0.05:
			s.State = "down"
			c.log(now, "monitor", s.Name+" is down", "health")
		case s.State != "ok" && c.rng.Float64() < 0.12:
			s.State = "ok"
			c.log(now, "monitor", s.Name+" recovered", "health")
		}
		switch s.State {
		case "ok":
			s.Latency = c.latency(35)
		case "degraded":
			s.Latency = c.latency(280)
		default:
			s.Latency = 0
		}
	}
}

func (c *Console) prune(now time.Time) {
	c.tasks = slices.DeleteFunc(c.tasks, func(t *Task) bool {
		return t.Status == Done && now.Sub(t.Updated) > doneKeep
	})
	c.doneTimes = slices.DeleteFunc(c.doneTimes, func(at time.Time) bool { return now.Sub(at) > time.Minute })
}

// record appends this tick's KPI values and queue shape to their histories.
func (c *Console) record() {
	var lp LoadPoint
	p1 := 0
	for _, t := range c.tasks {
		switch t.Status {
		case Queued:
			lp.Queued++
		case Running:
			lp.Running++
		case Blocked:
			lp.Blocked++
		}
		if t.Priority == 1 && t.Status != Done {
			p1++
		}
	}
	c.load = appendCapped(c.load, lp, loadLen)
	down := 0
	for _, s := range c.services {
		if s.State != "ok" {
			down++
		}
	}
	for label, v := range map[string]int{
		"open": lp.Queued + lp.Running + lp.Blocked, "running": lp.Running, "blocked": lp.Blocked,
		"throughput": len(c.doneTimes), "p1": p1, "health": len(c.services) - down,
	} {
		c.history[label] = appendCapped(c.history[label], v, historyLen)
	}
}

func (c *Console) kpis(now time.Time) []KPI {
	last := func(k string) int {
		h := c.history[k]
		if len(h) == 0 {
			return 0
		}
		return h[len(h)-1]
	}
	k := func(key, label string, bad bool, hint string, args ...any) KPI {
		return KPI{Label: label, Value: fmt.Sprint(last(key)), Hint: hint, HintArgs: args, Bad: bad, History: slices.Clone(c.history[key])}
	}
	return []KPI{
		k("open", i18n.Mark("Open tasks"), false, i18n.Mark("%d done since start"), c.doneTotal),
		k("running", i18n.Mark("Running"), false, i18n.Mark("across the team")),
		k("blocked", i18n.Mark("Blocked"), last("blocked") >= 4, i18n.Mark("waiting on something")),
		k("throughput", i18n.Mark("Done / min"), false, i18n.Mark("last 60 seconds")),
		k("p1", i18n.Mark("P1 open"), last("p1") > 3, i18n.Mark("page if above %d"), 3),
		k("health", i18n.Mark("Services up"), last("health") < len(c.services)-1, i18n.Mark("of %d"), len(c.services)),
	}
}

func (c *Console) teamWithLoad() []Member {
	team := slices.Clone(c.team)
	for i := range team {
		for _, t := range c.tasks {
			if t.Owner == team[i].Name && (t.Status == Running || t.Status == Blocked) {
				team[i].Active++
			}
		}
	}
	return team
}

func appendCapped[T any](s []T, v T, n int) []T {
	s = append(s, v)
	if len(s) > n {
		s = s[len(s)-n:]
	}
	return s
}
