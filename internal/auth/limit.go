package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// limiter counts events per key in a fixed 15-minute window. The counts live in
// Postgres, so every instance enforces one shared limit.
type limiter struct {
	q   Store
	now func() time.Time
}

const limitWindow = 15 * time.Minute

func (l *limiter) allow(ctx context.Context, key string, max int) (bool, error) {
	w, err := l.q.AuthLimit(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return w.WindowStart < l.now().Add(-limitWindow).Unix() || w.N < int64(max), nil
}

func (l *limiter) fail(ctx context.Context, key string) error {
	now := l.now()
	return l.q.CountAuthFailure(ctx, store.CountAuthFailureParams{
		Key: key, Now: now.Unix(), WindowAfter: now.Add(-limitWindow).Unix(),
	})
}

func (l *limiter) reset(ctx context.Context, key string) error {
	return l.q.ResetAuthLimit(ctx, key)
}

// flows holds the short-lived state of a passkey or OIDC ceremony between its
// two requests, in Postgres, since the two requests can reach different
// instances. Each entry can be taken once.
type flows struct {
	q   Store
	now func() time.Time
}

const flowTTL = 10 * time.Minute

func (f *flows) put(ctx context.Context, kind string, data any) (string, error) {
	blob, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	id := encodeID(randomBytes(18))
	return id, f.q.PutAuthFlow(ctx, store.PutAuthFlowParams{
		ID: id, Kind: kind, Data: blob, ExpiresAt: f.now().Add(flowTTL).Unix(),
	})
}

// take reports false for an unknown, expired or other-kind flow, and removes it
// in every case.
func (f *flows) take(ctx context.Context, id, kind string, into any) (bool, error) {
	row, err := f.q.TakeAuthFlow(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.Kind != kind || row.ExpiresAt <= f.now().Unix() {
		return false, nil
	}
	return true, json.Unmarshal(row.Data, into)
}
