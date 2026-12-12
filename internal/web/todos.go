package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func (s *server) todos(w http.ResponseWriter, r *http.Request) {
	todos, err := s.Todos.List(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, view.Todos(view.TodoState{Todos: todos}))
}

func (s *server) createTodo(w http.ResponseWriter, r *http.Request) {
	title := r.FormValue("title")
	_, err := s.Todos.Create(r.Context(), title)

	var invalid *todo.InvalidError
	if errors.As(err, &invalid) {
		todos, err := s.Todos.List(r.Context())
		if err != nil {
			s.fail(w, r, err)
			return
		}
		draft, msg := strings.TrimSpace(title), i18n.Translate(r.Context(), invalid.Message, invalid.Args...)
		s.respond(w, r, http.StatusUnprocessableEntity,
			view.Todos(view.TodoState{Todos: todos, Draft: draft, Error: msg}),
			view.AddForm(draft, msg))
		return
	}
	if err != nil {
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
	_, err := s.Todos.Toggle(r.Context(), id)
	if errors.Is(err, todo.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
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
	// Already gone (another tab got there first) is the outcome the user wanted.
	if err := s.Todos.Delete(r.Context(), id); err != nil && !errors.Is(err, todo.ErrNotFound) {
		s.fail(w, r, err)
		return
	}
	s.changed(w, r, nil)
}

// changed answers a successful write: htmx gets main (if any) plus the regional
// update; a plain form post is redirected to the todo page (POST/redirect/GET).
func (s *server) changed(w http.ResponseWriter, r *http.Request, main templ.Component) {
	if !isHTMX(r) {
		http.Redirect(w, r, "/todos", http.StatusSeeOther)
		return
	}
	todos, err := s.Todos.List(r.Context())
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

// streamTodos sends a fresh Update to each open tab whenever todos change.
func (s *server) streamTodos(w http.ResponseWriter, r *http.Request) {
	changes := s.Todos.Changes(r.Context())
	stream(w, r, changes, func(ctx context.Context) (templ.Component, error) {
		todos, err := s.Todos.List(ctx)
		return view.Update(todos), err
	})
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}
