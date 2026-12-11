package auth

import (
	"sync"
	"time"
)

// limiter counts events per key in a fixed 15-minute window. It lives in
// memory, which matches the app's one-instance design; a second instance
// would need it in SQLite or Redis.
type limiter struct {
	mu     sync.Mutex
	now    func() time.Time
	counts map[string]window
}

type window struct {
	start time.Time
	n     int
}

const limitWindow = 15 * time.Minute

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, counts: map[string]window{}}
}

func (l *limiter) allow(key string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.counts[key]
	return l.now().Sub(w.start) > limitWindow || w.n < max
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.counts) > 100_000 {
		for k, w := range l.counts {
			if now.Sub(w.start) > limitWindow {
				delete(l.counts, k)
			}
		}
	}
	w := l.counts[key]
	if now.Sub(w.start) > limitWindow {
		w = window{start: now}
	}
	w.n++
	l.counts[key] = w
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.counts, key)
}

// flows holds the short-lived state of a passkey or OIDC ceremony between its
// two requests. Each entry can be taken once.
type flows struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]flow
}

type flow struct {
	kind    string
	data    any
	expires time.Time
}

const flowTTL = 10 * time.Minute

func newFlows(now func() time.Time) *flows {
	return &flows{now: now, entries: map[string]flow{}}
}

func (f *flows) put(kind string, data any) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.now()
	for id, e := range f.entries {
		if now.After(e.expires) {
			delete(f.entries, id)
		}
	}
	id := encodeID(randomBytes(18))
	f.entries[id] = flow{kind: kind, data: data, expires: now.Add(flowTTL)}
	return id
}

func (f *flows) take(id, kind string) (any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.entries[id]
	delete(f.entries, id)
	if !ok || e.kind != kind || f.now().After(e.expires) {
		return nil, false
	}
	return e.data, true
}
