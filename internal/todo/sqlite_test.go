// Integration tests: the service over real SQLite in a temp file, through the
// generated queries. They prove the SQL; service_test.go proves the rules.
package todo_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
)

func newService(t *testing.T) *todo.Service {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "todo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return todo.NewService(conn, events.NewBroker())
}

func TestCreateTrimsAndValidates(t *testing.T) {
	s := newService(t)
	ctx := context.Background()

	got, err := s.Create(ctx, "  haunt  ")
	if err != nil || got.Title != "haunt" {
		t.Fatalf("Create = %+v, %v", got, err)
	}

	for _, bad := range []string{"", "   ", strings.Repeat("é", 201)} {
		var inv *todo.InvalidError
		if _, err := s.Create(ctx, bad); !errors.As(err, &inv) {
			t.Errorf("Create(%q) err = %v, want *InvalidError", bad, err)
		}
	}
	if _, err := s.Create(ctx, strings.Repeat("é", 200)); err != nil {
		t.Errorf("200 characters should be allowed: %v", err)
	}
}

func TestToggleMissingIsNotFound(t *testing.T) {
	s := newService(t)
	if _, err := s.Toggle(context.Background(), 42); !errors.Is(err, todo.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestChangesSignalAfterEachWrite(t *testing.T) {
	s := newService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := s.Changes(ctx)

	created, _ := s.Create(ctx, "one")
	<-ch
	if _, err := s.Toggle(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	<-ch
	if err := s.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	<-ch

	if _, err := s.Create(ctx, ""); err == nil {
		t.Fatal("expected invalid")
	}
	select {
	case <-ch:
		t.Fatal("a rejected create must not signal a change")
	default:
	}
}
