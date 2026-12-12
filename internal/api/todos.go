package api

import (
	"context"
	"errors"

	"github.com/Adam-Evans/ghost-stack/internal/api/oas"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
)

func (h *handler) ListTodos(ctx context.Context) ([]oas.Todo, error) {
	todos, err := h.Todos.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]oas.Todo, len(todos))
	for i, t := range todos {
		out[i] = toTodo(t)
	}
	return out, nil
}

func (h *handler) CreateTodo(ctx context.Context, req *oas.NewTodo) (oas.CreateTodoRes, error) {
	t, err := h.Todos.Create(ctx, req.Title)
	if inv, ok := errors.AsType[*todo.InvalidError](err); ok {
		return &oas.Error{Message: inv.Error()}, nil
	}
	if err != nil {
		return nil, err
	}
	res := toTodo(t)
	return &res, nil
}

func (h *handler) ToggleTodo(ctx context.Context, p oas.ToggleTodoParams) (oas.ToggleTodoRes, error) {
	t, err := h.Todos.Toggle(ctx, p.ID)
	if errors.Is(err, todo.ErrNotFound) {
		return &oas.Error{Message: "No todo with that id."}, nil
	}
	if err != nil {
		return nil, err
	}
	res := toTodo(t)
	return &res, nil
}

func (h *handler) DeleteTodo(ctx context.Context, p oas.DeleteTodoParams) (oas.DeleteTodoRes, error) {
	err := h.Todos.Delete(ctx, p.ID)
	if errors.Is(err, todo.ErrNotFound) {
		return &oas.Error{Message: "No todo with that id."}, nil
	}
	if err != nil {
		return nil, err
	}
	return &oas.DeleteTodoNoContent{}, nil
}

func toTodo(t todo.Todo) oas.Todo { return oas.Todo{ID: t.ID, Title: t.Title, Done: t.Done} }
