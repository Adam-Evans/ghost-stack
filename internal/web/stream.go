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
// connect and after every signal on changes. Each name in signals is also sent
// as a named event after the HTML, which htmx fires as a DOM event on the
// connecting element (hx-trigger="name from:#id"): use it when a region must be
// re-fetched per tab instead of pushed. It returns when the client leaves or the
// server shuts down.
//
// Regions are sent only when they changed: the HTML is split at each top-level
// <hx-partial>, and a partial identical to the one this connection last
// received is left out. On a busy dashboard most regions sit still most ticks.
//
// Subscribe to changes before calling, so nothing slips in before the first send.
func stream[T any](w http.ResponseWriter, r *http.Request, changes <-chan T, render func(context.Context) (templ.Component, error), signals ...string) {
	ctx := r.Context()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no") // stop nginx-style proxies buffering the stream

	sent := map[string]string{}
	send := func() error {
		c, err := render(ctx)
		if err != nil {
			return err
		}
		var b strings.Builder
		if err := c.Render(ctx, &b); err != nil {
			return err
		}
		if html := unchangedRemoved(b.String(), sent); strings.TrimSpace(html) != "" {
			if err := writeSSE(w, html); err != nil {
				return err
			}
		}
		for _, name := range signals {
			if _, err := fmt.Fprintf(w, "event: %s\ndata: 1\n\n", name); err != nil {
				return err
			}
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

// unchangedRemoved drops each <hx-partial> whose HTML matches the last one sent
// for the same hx-target, and records what it keeps in sent.
func unchangedRemoved(html string, sent map[string]string) string {
	const open = "<hx-partial"
	var out strings.Builder
	for i, part := range strings.SplitAfter(html, "</hx-partial>") {
		start := strings.Index(part, open)
		if start < 0 {
			out.WriteString(part)
			continue
		}
		out.WriteString(part[:start])
		region := part[start:]
		key := fmt.Sprint(i)
		if _, after, ok := strings.Cut(region, `hx-target="`); ok {
			key, _, _ = strings.Cut(after, `"`)
		}
		if sent[key] == region {
			continue
		}
		sent[key] = region
		out.WriteString(region)
	}
	return out.String()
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
