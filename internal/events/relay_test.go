package events_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/db/dbtest"
	"github.com/Adam-Evans/ghost-stack/internal/events"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func receive(t *testing.T, ch <-chan events.Event, within time.Duration) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(within):
		t.Fatalf("no event within %s", within)
	}
}

// Two relays on one database stand in for two app instances.
func TestRelayCarriesEventsBetweenInstances(t *testing.T) {
	url := dbtest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := events.NewRelay(dbtest.Connect(t, url), quiet())
	b := events.NewRelay(dbtest.Connect(t, url), quiet())
	go a.Run(ctx)
	go b.Run(ctx)
	onA := a.Subscribe(ctx, "todos")
	onB := b.Subscribe(ctx, "todos")
	other := b.Subscribe(ctx, "other")
	time.Sleep(200 * time.Millisecond) // both LISTENs registered

	start := time.Now()
	a.Publish(events.Event{Topic: "todos"})
	receive(t, onB, 2*time.Second)
	receive(t, onA, 2*time.Second) // the publisher's own tabs hear it too
	t.Logf("event crossed instances in %s", time.Since(start))
	select {
	case e := <-other:
		t.Fatalf("other topic received %v", e)
	case <-time.After(100 * time.Millisecond):
	}
}

// A dropped listener can miss events, so on reconnect every subscribed topic
// is told to re-read.
func TestRelayRecoversFromALostConnection(t *testing.T) {
	url := dbtest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := dbtest.Connect(t, url)
	r := events.NewRelay(conn, quiet())
	go r.Run(ctx)
	sub := r.Subscribe(ctx, "todos")
	time.Sleep(200 * time.Millisecond)

	admin := dbtest.Connect(t, url)
	var killed int
	if err := admin.QueryRow(`SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
		WHERE datname = current_database() AND query LIKE 'LISTEN%'`).Scan(&killed); err != nil || killed != 1 {
		t.Fatalf("terminated %d listeners (err %v), want 1", killed, err)
	}
	receive(t, sub, 5*time.Second) // the catch-up event after reconnecting

	r.Publish(events.Event{Topic: "todos"})
	receive(t, sub, 2*time.Second)
}
