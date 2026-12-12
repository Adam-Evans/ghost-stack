// Package todo is the todo feature: its rules, its storage calls and its change
// notifications. HTTP and HTML live elsewhere; this package knows neither.
package todo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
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

// InvalidError is input the person can fix. Message (marked with i18n.Mark)
// is shown to them translated, with Args filled into its placeholders.
type InvalidError struct {
	Message string
	Args    []any
}

func (e *InvalidError) Error() string { return fmt.Sprintf(e.Message, e.Args...) }

const topic = "todos"

// Store is the storage this feature needs. sqlc's *store.Queries satisfies it,
// so production code passes that and unit tests pass a fake: the interface lives
// with the code that uses it, and lists only what that code calls.
type Store interface {
	ListTodos(ctx context.Context) ([]store.Todo, error)
	CountTodos(ctx context.Context) (int64, error)
	CreateTodo(ctx context.Context, title string) (store.Todo, error)
	ToggleTodo(ctx context.Context, id int64) (store.Todo, error)
	DeleteTodo(ctx context.Context, id int64) (int64, error)
}

// Events is how the feature tells open tabs that something changed.
type Events interface {
	Publish(events.Event)
	Subscribe(ctx context.Context, topic string) <-chan events.Event
}

var (
	_ Store  = (*store.Queries)(nil)
	_ Events = (*events.Broker)(nil)
)

// Service runs todo use cases. Every change is published so open tabs can re-render.
type Service struct {
	q      Store
	events Events
}

// New returns a Service over any Store; tests use it with a fake.
func New(st Store, ev Events) *Service {
	return &Service{q: st, events: ev}
}

// NewService wires the real SQLite queries.
func NewService(db store.DBTX, ev Events) *Service {
	return New(store.New(db), ev)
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
		return Todo{}, &InvalidError{Message: i18n.Mark("Give it a name first.")}
	case n > 200:
		return Todo{}, &InvalidError{Message: i18n.Mark("Keep it under 200 characters.")}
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

// Delete returns ErrNotFound when no todo has that ID.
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
