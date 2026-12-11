// Unit tests: the service's rules against an in-memory fake Store, with no
// database. Each runs in microseconds, and the fake can fail on demand.
package todo_test

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/store"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
)

// fakeStore is an in-memory todo.Store. Set err to make every call fail.
type fakeStore struct {
	rows   map[int64]store.Todo
	nextID int64
	err    error
}

func newFake() *fakeStore { return &fakeStore{rows: map[int64]store.Todo{}} }

func (f *fakeStore) ListTodos(context.Context) ([]store.Todo, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]store.Todo, 0, len(f.rows))
	for _, r := range f.rows {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b store.Todo) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (f *fakeStore) CountTodos(context.Context) (int64, error) {
	return int64(len(f.rows)), f.err
}

func (f *fakeStore) CreateTodo(_ context.Context, title string) (store.Todo, error) {
	if f.err != nil {
		return store.Todo{}, f.err
	}
	f.nextID++
	r := store.Todo{ID: f.nextID, Title: title}
	f.rows[r.ID] = r
	return r, nil
}

func (f *fakeStore) ToggleTodo(_ context.Context, id int64) (store.Todo, error) {
	if f.err != nil {
		return store.Todo{}, f.err
	}
	r, ok := f.rows[id]
	if !ok {
		return store.Todo{}, sql.ErrNoRows // what the real query returns
	}
	r.Done = !r.Done
	f.rows[id] = r
	return r, nil
}

func (f *fakeStore) DeleteTodo(_ context.Context, id int64) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	if _, ok := f.rows[id]; !ok {
		return 0, nil
	}
	delete(f.rows, id)
	return 1, nil
}

// recorder is a todo.Events that counts what was published.
type recorder struct{ published int }

func (r *recorder) Publish(events.Event) { r.published++ }
func (r *recorder) Subscribe(context.Context, string) <-chan events.Event {
	return make(chan events.Event)
}

func TestCreateRules(t *testing.T) {
	tests := []struct {
		name      string
		title     string
		wantTitle string
		wantMsg   string // empty means success
	}{
		{"trims spaces", "  haunt  ", "haunt", ""},
		{"empty", "", "", "Give it a name first."},
		{"only spaces", " \t ", "", "Give it a name first."},
		{"200 runes is fine", strings.Repeat("é", 200), strings.Repeat("é", 200), ""},
		{"201 runes is too long", strings.Repeat("é", 201), "", "Keep it under 200 characters."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := &recorder{}
			s := todo.New(newFake(), ev)
			got, err := s.Create(context.Background(), tt.title)
			if tt.wantMsg != "" {
				inv, ok := errors.AsType[*todo.InvalidError](err)
				if !ok || inv.Message != tt.wantMsg {
					t.Fatalf("err = %v, want InvalidError %q", err, tt.wantMsg)
				}
				if ev.published != 0 {
					t.Fatal("published a change for invalid input")
				}
				return
			}
			if err != nil || got.Title != tt.wantTitle {
				t.Fatalf("got %+v, %v", got, err)
			}
			if ev.published != 1 {
				t.Fatalf("published %d changes, want 1", ev.published)
			}
		})
	}
}

func TestMissingTodosAreErrNotFound(t *testing.T) {
	ev := &recorder{}
	s := todo.New(newFake(), ev)
	ctx := context.Background()
	if _, err := s.Toggle(ctx, 42); !errors.Is(err, todo.ErrNotFound) {
		t.Errorf("Toggle err = %v, want ErrNotFound", err)
	}
	if err := s.Delete(ctx, 42); !errors.Is(err, todo.ErrNotFound) {
		t.Errorf("Delete err = %v, want ErrNotFound", err)
	}
	if ev.published != 0 {
		t.Errorf("published %d changes for no-ops", ev.published)
	}
}

func TestStorageFailuresPassThroughAndPublishNothing(t *testing.T) {
	boom := errors.New("disk on fire")
	f := newFake()
	f.err = boom
	ev := &recorder{}
	s := todo.New(f, ev)
	ctx := context.Background()

	_, errCreate := s.Create(ctx, "x")
	_, errToggle := s.Toggle(ctx, 1)
	errDelete := s.Delete(ctx, 1)
	_, errList := s.List(ctx)
	for name, err := range map[string]error{"Create": errCreate, "Toggle": errToggle, "Delete": errDelete, "List": errList} {
		if !errors.Is(err, boom) {
			t.Errorf("%s err = %v, want the storage error", name, err)
		}
	}
	if ev.published != 0 {
		t.Errorf("published %d changes after failures", ev.published)
	}
}

func TestToggleFlipsAndListKeepsOrder(t *testing.T) {
	s := todo.New(newFake(), &recorder{})
	ctx := context.Background()
	a, _ := s.Create(ctx, "a")
	s.Create(ctx, "b")
	if got, _ := s.Toggle(ctx, a.ID); !got.Done {
		t.Fatal("first toggle should mark done")
	}
	if got, _ := s.Toggle(ctx, a.ID); got.Done {
		t.Fatal("second toggle should mark not done")
	}
	list, _ := s.List(ctx)
	if len(list) != 2 || list[0].Title != "a" || list[1].Title != "b" {
		t.Fatalf("list = %+v", list)
	}
}
