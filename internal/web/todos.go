package web

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

const topicTodos = "todos"

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	todos, err := s.q.ListTodos(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, view.Home(view.TodoState{Todos: todos}))
}

func (s *server) createTodo(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.FormValue("title"))
	if msg := validateTitle(title); msg != "" {
		todos, err := s.q.ListTodos(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.respond(w, r, http.StatusUnprocessableEntity,
			view.Home(view.TodoState{Todos: todos, Draft: title, Error: msg}),
			view.AddForm(title, msg))
		return
	}

	if _, err := s.q.CreateTodo(r.Context(), title); err != nil {
		s.fail(w, r, err)
		return
	}
	s.changed(w, r, view.AddForm("", ""))
}

func (s *server) toggleTodo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.q.ToggleTodo(r.Context(), id); errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	s.changed(w, r, nil)
}

func (s *server) deleteTodo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	// Deleting something already gone is fine: another tab may have beaten us to it.
	if _, err := s.q.DeleteTodo(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.changed(w, r, nil)
}

// changed tells every open tab, then answers this request: htmx gets main (if
// any) plus the regional update; a plain form post is redirected home (POST/redirect/GET).
func (s *server) changed(w http.ResponseWriter, r *http.Request, main templ.Component) {
	s.Events.Publish(events.Event{Topic: topicTodos})
	if !isHTMX(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	todos, err := s.q.ListTodos(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	c := view.Update(todos)
	if main != nil {
		c = templ.Join(main, c)
	}
	s.render(w, r, http.StatusOK, c)
}

// streamTodos holds one SSE connection per tab and sends a fresh Update whenever todos change.
func (s *server) streamTodos(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub := s.Events.Subscribe(ctx, topicTodos) // before the first send, so no change slips between

	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no") // stop nginx-style proxies buffering the stream

	send := func() error {
		todos, err := s.q.ListTodos(ctx)
		if err != nil {
			return err
		}
		var b strings.Builder
		if err := view.Update(todos).Render(ctx, &b); err != nil {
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
		case _, ok := <-sub:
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

func validateTitle(title string) string {
	switch n := utf8.RuneCountInString(title); {
	case n == 0:
		return "Give it a name first."
	case n > 200:
		return "Keep it under 200 characters."
	}
	return ""
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

