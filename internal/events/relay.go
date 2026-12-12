package events

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
)

// channel is the one Postgres NOTIFY channel; the topic is the payload.
const channel = "app_events"

// Relay carries events between app instances over Postgres LISTEN/NOTIFY, so a
// change made through one instance updates tabs connected to every other.
// Publish sends a NOTIFY; Run listens and hands each event, its own included,
// to the in-process Broker that subscribers read from.
type Relay struct {
	local *Broker
	db    *sql.DB
	log   *slog.Logger
}

func NewRelay(db *sql.DB, log *slog.Logger) *Relay {
	return &Relay{local: NewBroker(), db: db, log: log}
}

func (r *Relay) Subscribe(ctx context.Context, topic string) <-chan Event {
	return r.local.Subscribe(ctx, topic)
}

// Publish doesn't wait on other instances, only on the NOTIFY round trip. If
// Postgres is unreachable the event still reaches this instance's tabs.
func (r *Relay) Publish(e Event) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := r.db.ExecContext(ctx, "SELECT pg_notify($1, $2)", channel, e.Topic); err != nil {
		r.log.Warn("events: notify failed; delivering locally only", "topic", e.Topic, "err", err)
		r.local.Publish(e)
	}
}

// Run holds one pooled connection to LISTEN on, reconnecting until ctx ends.
func (r *Relay) Run(ctx context.Context) {
	for first := true; ctx.Err() == nil; first = false {
		err := r.listen(ctx, !first)
		if ctx.Err() != nil {
			return
		}
		r.log.Warn("events: listener lost; reconnecting", "err", err)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (r *Relay) listen(ctx context.Context, missed bool) error {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driverConn any) error {
		pg := driverConn.(*stdlib.Conn).Conn()
		if _, err := pg.Exec(ctx, "LISTEN "+channel); err != nil {
			return err
		}
		// Events sent while disconnected are lost. They carry no data, so telling
		// every subscriber "re-read" makes up for any of them.
		if missed {
			for _, topic := range r.local.topics() {
				r.local.Publish(Event{Topic: topic})
			}
		}
		for {
			n, err := pg.WaitForNotification(ctx)
			if err != nil {
				return err
			}
			r.local.Publish(Event{Topic: n.Payload})
		}
	})
}
