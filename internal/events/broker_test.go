package events

import (
	"context"
	"testing"
	"time"
)

func TestPublishReachesMatchingSubscribers(t *testing.T) {
	b := NewBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	todos := b.Subscribe(ctx, "todos")
	other := b.Subscribe(ctx, "other")

	b.Publish(Event{Topic: "todos"})

	select {
	case e := <-todos:
		if e.Topic != "todos" {
			t.Fatalf("got topic %q", e.Topic)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber got nothing")
	}
	select {
	case e := <-other:
		t.Fatalf("other topic received %v", e)
	default:
	}
}

func TestSlowSubscriberDoesNotBlockPublish(t *testing.T) {
	b := NewBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := b.Subscribe(ctx, "todos")

	done := make(chan struct{})
	go func() {
		for range 1000 {
			b.Publish(Event{Topic: "todos"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on an unread subscriber")
	}
	if _, ok := <-ch; !ok {
		t.Fatal("expected one coalesced event")
	}
}

func TestCancelClosesAndUnsubscribes(t *testing.T) {
	b := NewBroker()
	ctx, cancel := context.WithCancel(context.Background())
	ch := b.Subscribe(ctx, "todos")
	cancel()

	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected closed channel")
		}
	case <-time.After(time.Second):
		t.Fatal("channel not closed after cancel")
	}
	b.Publish(Event{Topic: "todos"}) // must not panic on a closed channel
}
