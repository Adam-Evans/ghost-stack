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

-- Identity (internal/auth)

-- name: CreateUser :one
INSERT INTO users (email, password_hash, webauthn_id, created_at) VALUES (?, ?, ?, ?) RETURNING *;

-- name: UserByID :one
SELECT * FROM users WHERE id = ?;

-- name: UserByEmail :one
SELECT * FROM users WHERE email = ?;

-- name: UserByWebAuthnID :one
SELECT * FROM users WHERE webauthn_id = ?;

-- name: SetPasswordHash :exec
UPDATE users SET password_hash = ? WHERE id = ?;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, seen_at, user_agent) VALUES (?, ?, ?, ?, ?);

-- name: SessionUser :one
SELECT sessions.created_at, sessions.seen_at, sqlc.embed(users)
FROM sessions JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = ?;

-- name: TouchSession :exec
UPDATE sessions SET seen_at = ? WHERE token_hash = ?;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = ?;

-- name: DeleteOtherSessions :execrows
DELETE FROM sessions WHERE user_id = ? AND token_hash != ?;

-- name: ListSessions :many
SELECT token_hash, created_at, seen_at, user_agent FROM sessions WHERE user_id = ? ORDER BY seen_at DESC;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE seen_at < ? OR created_at < ?;

-- name: CreatePasskey :exec
INSERT INTO passkeys (id, user_id, name, credential, created_at) VALUES (?, ?, ?, ?, ?);

-- name: ListPasskeys :many
SELECT * FROM passkeys WHERE user_id = ? ORDER BY created_at;

-- name: UpdatePasskeyUse :exec
UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?;

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE id = ? AND user_id = ?;

-- name: CreateLoginToken :exec
INSERT INTO login_tokens (token_hash, user_id, expires_at) VALUES (?, ?, ?);

-- name: UseLoginToken :one
DELETE FROM login_tokens WHERE token_hash = ? AND expires_at > ? RETURNING user_id;

-- name: IdentityUser :one
SELECT user_id FROM identities WHERE issuer = ? AND subject = ?;

-- name: CreateIdentity :exec
INSERT INTO identities (issuer, subject, user_id) VALUES (?, ?, ?);
