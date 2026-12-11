// Package todo is the todo feature: its rules, its storage calls and its change
// notifications. HTTP and HTML live elsewhere; this package knows neither.
package todo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// Todo is the feature's own type, so views don't depend on the database schema.
type Todo struct {
	ID    int64
	Title string
	Done  bool
}

// ErrNotFound means no todo has that ID.
var ErrNotFound = errors.New("todo not found")

// InvalidError is input the user can fix; Message is safe to show them.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

const topic = "todos"

// Service runs todo use cases. Every change is published so open tabs can re-render.
type Service struct {
	q      *store.Queries
	events *events.Broker
}

func NewService(db store.DBTX, ev *events.Broker) *Service {
	return &Service{q: store.New(db), events: ev}
}

func (s *Service) List(ctx context.Context) ([]Todo, error) {
	rows, err := s.q.ListTodos(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Todo, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

func (s *Service) Count(ctx context.Context) (int64, error) {
	return s.q.CountTodos(ctx)
}

// Create trims title and stores it, or returns *InvalidError.
func (s *Service) Create(ctx context.Context, title string) (Todo, error) {
	title = strings.TrimSpace(title)
	switch n := utf8.RuneCountInString(title); {
	case n == 0:
		return Todo{}, &InvalidError{"Give it a name first."}
	case n > 200:
		return Todo{}, &InvalidError{"Keep it under 200 characters."}
	}
	row, err := s.q.CreateTodo(ctx, title)
	if err != nil {
		return Todo{}, err
	}
	s.changed()
	return fromRow(row), nil
}

func (s *Service) Toggle(ctx context.Context, id int64) (Todo, error) {
	row, err := s.q.ToggleTodo(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Todo{}, ErrNotFound
	}
	if err != nil {
		return Todo{}, err
	}
	s.changed()
	return fromRow(row), nil
}

// Delete succeeds when the todo is already gone: another tab may have beaten us to it.
func (s *Service) Delete(ctx context.Context, id int64) error {
	n, err := s.q.DeleteTodo(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.changed()
	return nil
}

// Changes yields a signal after every change until ctx ends. Signals carry no
// data: read the current state again with List.
func (s *Service) Changes(ctx context.Context) <-chan events.Event {
	return s.events.Subscribe(ctx, topic)
}

func (s *Service) changed() {
	s.events.Publish(events.Event{Topic: topic})
}

func fromRow(r store.Todo) Todo {
	return Todo{ID: r.ID, Title: r.Title, Done: r.Done}
}
