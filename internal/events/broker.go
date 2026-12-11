// Package events is an in-process publish/subscribe hub. Handlers publish after
// a change; SSE streams subscribe and re-render for each open tab.
//
// It lives in one process. To run more than one instance, put the same API in
// front of something shared (SQLite polling, Postgres LISTEN/NOTIFY, NATS);
// callers don't change. See docs/architecture.md.
package events

import (
	"context"
	"sync"
)

// Event says that something changed. It carries no payload on purpose:
// subscribers re-read current state, so a dropped or merged event is harmless.
type Event struct {
	Topic string
}

// Broker fans events out to subscribers.
type Broker struct {
	mu   sync.Mutex
	subs map[chan Event]string
}

func NewBroker() *Broker {
	return &Broker{subs: make(map[chan Event]string)}
}

// Subscribe returns a channel of events for topic. The channel closes when ctx ends.
func (b *Broker) Subscribe(ctx context.Context, topic string) <-chan Event {
	ch := make(chan Event, 1)
	b.mu.Lock()
	b.subs[ch] = topic
	b.mu.Unlock()

	context.AfterFunc(ctx, func() {
		b.mu.Lock()
		delete(b.subs, ch)
		close(ch)
		b.mu.Unlock()
	})
	return ch
}

// Publish never blocks. A subscriber that still has an unread event for this
// topic skips the new one: both mean "re-read", so one is enough.
func (b *Broker) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch, topic := range b.subs {
		if topic != e.Topic {
			continue
		}
		select {
		case ch <- e:
		default:
		}
	}
}
