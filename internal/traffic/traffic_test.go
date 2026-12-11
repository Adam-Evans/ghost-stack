package traffic_test

import (
	"context"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/traffic"
)

func TestKeepsOneMinuteOfSamples(t *testing.T) {
	s := traffic.NewSimulator(1, events.NewBroker())
	start := time.Unix(0, 0)
	for i := range 90 {
		s.Step(start.Add(time.Duration(i) * time.Second))
	}
	m := s.Metrics()
	if len(m.Samples) != 60 {
		t.Fatalf("samples = %d, want 60", len(m.Samples))
	}
	if !m.Samples[0].At.Equal(start.Add(30 * time.Second)) {
		t.Fatalf("oldest sample at %v, want 30s", m.Samples[0].At)
	}
	if m.Peak == 0 || m.Current().Requests == 0 {
		t.Fatalf("no traffic generated: %+v", m.Current())
	}
}

func TestFeedVersionChangesOnlyWithTheFeed(t *testing.T) {
	s := traffic.NewSimulator(7, events.NewBroker())
	now := time.Unix(0, 0)
	prev := s.Feed()
	changes, steady := 0, 0
	for i := range 600 {
		s.Step(now.Add(time.Duration(i) * time.Second))
		f := s.Feed()
		sameEvents := len(f.Events) == len(prev.Events) && (len(f.Events) == 0 || f.Events[0] == prev.Events[0])
		switch {
		case f.Version != prev.Version && sameEvents:
			t.Fatalf("step %d: version changed but feed didn't", i)
		case f.Version == prev.Version && !sameEvents:
			t.Fatalf("step %d: feed changed but version didn't", i)
		case f.Version != prev.Version:
			changes++
		default:
			steady++
		}
		prev = f
	}
	if changes == 0 || steady < changes*3 {
		t.Fatalf("feed should change rarely: %d changes, %d steady steps", changes, steady)
	}
}

func TestStepSignalsSubscribers(t *testing.T) {
	s := traffic.NewSimulator(1, events.NewBroker())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := s.Changes(ctx)
	s.Step(time.Now())
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("no signal after Step")
	}
}
