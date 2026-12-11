package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
)

// stream holds an SSE connection open and sends render's HTML as one event on
// connect and after every signal on changes. It returns when the client leaves
// or the server shuts down.
//
// Subscribe to changes before calling, so nothing slips in before the first send.
func stream[T any](w http.ResponseWriter, r *http.Request, changes <-chan T, render func(context.Context) (templ.Component, error)) {
	ctx := r.Context()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no") // stop nginx-style proxies buffering the stream

	send := func() error {
		c, err := render(ctx)
		if err != nil {
			return err
		}
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			return err
		}
		if err := writeSSE(w, b.String()); err != nil {
			return err
		}
		return rc.Flush()
	}

	// Sync on connect: a reconnecting tab may have missed changes while it was away.
	if err := send(); err != nil {
		return
	}

	// Proxies and load balancers drop connections that stay silent too long.
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-changes:
			if !ok || send() != nil {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

// writeSSE sends html as one unnamed event; every line needs its own "data:" prefix.
func writeSSE(w http.ResponseWriter, html string) error {
	var b strings.Builder
	for line := range strings.SplitSeq(html, "\n") {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	_, err := fmt.Fprint(w, b.String())
	return err
}
