// Package traffic simulates a busy service so the /traffic page has live data:
// per-second request metrics (fast-changing, pushed over SSE) and an event feed
// (slow-changing, polled). Swap Simulator for real metrics and the pages keep working.
package traffic

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/events"
)

const (
	window   = 60 // seconds of history kept
	feedSize = 6
	topic    = "traffic"
)

// Sample is one second of traffic.
type Sample struct {
	At       time.Time
	Requests int
	Errors   int
	P95      time.Duration
}

// Event is a feed entry: a deploy, alert or scaling change.
type Event struct {
	At   time.Time
	Kind string // "deploy", "alert", "scale", "recover"
	Text string
}

// Metrics is the last minute of samples, oldest first.
type Metrics struct {
	Samples []Sample
	Peak    int
}

// Current is the latest sample, or the zero Sample before the first tick.
func (m Metrics) Current() Sample {
	if len(m.Samples) == 0 {
		return Sample{}
	}
	return m.Samples[len(m.Samples)-1]
}

// ErrorRate is the latest error percentage.
func (m Metrics) ErrorRate() float64 {
	c := m.Current()
	if c.Requests == 0 {
		return 0
	}
	return 100 * float64(c.Errors) / float64(c.Requests)
}

// Feed is the recent events, newest first. Version changes only when the feed
// does, so pollers can skip unchanged responses.
type Feed struct {
	Events  []Event
	Version string
}

// Simulator produces one Sample per Step and occasionally an Event.
type Simulator struct {
	mu        sync.Mutex
	rng       *rand.Rand
	events    *events.Broker
	samples   []Sample
	feed      []Event
	feedRev   int
	tick      int
	spikeLeft int
	instances int
	release   int
}

// NewSimulator seeds the generator so tests are reproducible.
func NewSimulator(seed uint64, ev *events.Broker) *Simulator {
	return &Simulator{rng: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)), events: ev, instances: 3, release: 41}
}

// Run steps once a second until ctx ends.
func (s *Simulator) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.Step(now)
		}
	}
}

// Step advances the simulation by one second and signals subscribers.
func (s *Simulator) Step(now time.Time) {
	s.mu.Lock()
	s.tick++

	// A two-minute "day" so the wave is visible on a one-minute chart.
	load := 140 + 70*math.Sin(2*math.Pi*float64(s.tick)/120)
	if s.spikeLeft == 0 && s.rng.Float64() < 0.025 {
		s.spikeLeft = 6 + s.rng.IntN(6)
		s.addEvent(now, "alert", "Traffic spike: p95 above 400 ms")
	}
	spiking := s.spikeLeft > 0
	if spiking {
		load *= 2.2
		s.spikeLeft--
		if s.spikeLeft == 0 {
			s.instances++
			s.addEvent(now, "scale", fmt.Sprintf("Autoscaled to %d instances", s.instances))
			s.addEvent(now, "recover", "Latency back to normal")
		}
	} else if s.rng.Float64() < 0.03 {
		s.release++
		s.addEvent(now, "deploy", fmt.Sprintf("Deployed api v1.%d.%d", s.release/10, s.release%10))
	}

	req := max(0, int(load*(0.9+0.2*s.rng.Float64())))
	errRate := 0.004
	p95 := 70 + 60*load/210
	if spiking {
		errRate, p95 = 0.035, 380+120*s.rng.Float64()
	}
	sample := Sample{
		At:       now,
		Requests: req,
		Errors:   int(float64(req)*errRate + s.rng.Float64()),
		P95:      time.Duration(p95 * float64(time.Millisecond)).Round(time.Millisecond),
	}
	s.samples = append(s.samples, sample)
	if len(s.samples) > window {
		s.samples = s.samples[len(s.samples)-window:]
	}
	s.mu.Unlock()

	s.events.Publish(events.Event{Topic: topic})
}

// addEvent must be called with mu held.
func (s *Simulator) addEvent(at time.Time, kind, text string) {
	s.feed = append([]Event{{At: at, Kind: kind, Text: text}}, s.feed...)
	if len(s.feed) > feedSize {
		s.feed = s.feed[:feedSize]
	}
	s.feedRev++
}

// Metrics returns a copy of the last minute.
func (s *Simulator) Metrics() Metrics {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := Metrics{Samples: append([]Sample(nil), s.samples...)}
	for _, x := range m.Samples {
		m.Peak = max(m.Peak, x.Requests)
	}
	return m
}

// Feed returns a copy of the recent events.
func (s *Simulator) Feed() Feed {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Feed{Events: append([]Event(nil), s.feed...), Version: fmt.Sprintf(`"feed-%d"`, s.feedRev)}
}

// Changes signals after every Step until ctx ends.
func (s *Simulator) Changes(ctx context.Context) <-chan events.Event {
	return s.events.Subscribe(ctx, topic)
}
