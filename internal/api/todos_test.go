package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/api/oas"
)

func TestTodoLifecycle(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	changes := e.deps.Todos.Changes(ctx)

	res, err := e.client.CreateTodo(ctx, &oas.NewTodo{Title: "  from the API  "})
	if err != nil {
		t.Fatal(err)
	}
	created, ok := res.(*oas.Todo)
	if !ok || created.Title != "from the API" || created.Done {
		t.Fatalf("create = %#v", res)
	}
	select {
	case <-changes:
	case <-time.After(time.Second):
		t.Fatal("API write did not signal open HTML tabs")
	}

	tog, err := e.client.ToggleTodo(ctx, oas.ToggleTodoParams{ID: created.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !tog.(*oas.Todo).Done {
		t.Fatal("toggle did not mark done")
	}

	list, err := e.client.ListTodos(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}

	del, err := e.client.DeleteTodo(ctx, oas.DeleteTodoParams{ID: created.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := del.(*oas.DeleteTodoNoContent); !ok {
		t.Fatalf("delete = %#v", del)
	}
	del, _ = e.client.DeleteTodo(ctx, oas.DeleteTodoParams{ID: created.ID})
	if _, ok := del.(*oas.Error); !ok {
		t.Fatalf("second delete = %#v, want 404 Error", del)
	}
}

func TestFeatureRulesAre422(t *testing.T) {
	e := newEnv(t)
	res, err := e.client.CreateTodo(context.Background(), &oas.NewTodo{Title: "   "})
	if err != nil {
		t.Fatal(err)
	}
	if msg := res.(*oas.Error).Message; msg != "Give it a name first." {
		t.Fatalf("message = %q", msg)
	}
}

// The spec, not the handler, rejects these: ogen validates before calling us.
func TestSpecRulesAreEnforcedBeforeHandlers(t *testing.T) {
	e := newEnv(t)
	cases := map[string]string{
		"missing title": `{}`,
		"too long":      `{"title":"` + strings.Repeat("x", 201) + `"}`,
		"not JSON":      `title=hi`,
	}
	for name, body := range cases {
		res, err := http.Post(e.srv.URL+"/api/v1/todos", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), `"message"`) {
			t.Errorf("%s: got %d %s", name, res.StatusCode, b)
		}
	}
	res, _ := http.Post(e.srv.URL+"/api/v1/todos/0/toggle", "", nil)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("id 0 (minimum 1): got %d", res.StatusCode)
	}
}
