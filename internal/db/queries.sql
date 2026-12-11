-- demo:start
-- name: ListTodos :many
SELECT * FROM todos ORDER BY id;

-- name: CreateTodo :one
INSERT INTO todos (title) VALUES (?) RETURNING *;

-- name: ToggleTodo :one
UPDATE todos SET done = NOT done WHERE id = ? RETURNING *;

-- name: DeleteTodo :execrows
DELETE FROM todos WHERE id = ?;

-- name: CountTodos :one
SELECT count(*) FROM todos;
-- demo:end

-- name: SQLiteVersion :one
SELECT CAST(sqlite_version() AS TEXT);
