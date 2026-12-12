-- demo:start
-- name: ListTodos :many
SELECT * FROM todos ORDER BY id;

-- name: CreateTodo :one
INSERT INTO todos (title) VALUES ($1) RETURNING *;

-- name: ToggleTodo :one
UPDATE todos SET done = NOT done WHERE id = $1 RETURNING *;

-- name: DeleteTodo :execrows
DELETE FROM todos WHERE id = $1;

-- name: CountTodos :one
SELECT count(*) FROM todos;
-- demo:end

-- name: ServerVersion :one
SELECT current_setting('server_version');

-- Identity (internal/auth)

-- name: CreateUser :one
INSERT INTO users (email, password_hash, webauthn_id, created_at) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: UserByID :one
SELECT * FROM users WHERE id = $1;

-- name: UserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: UserByWebAuthnID :one
SELECT * FROM users WHERE webauthn_id = $1;

-- name: SetPasswordHash :exec
UPDATE users SET password_hash = $1 WHERE id = $2;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, seen_at, user_agent) VALUES ($1, $2, $3, $4, $5);

-- name: SessionUser :one
SELECT sessions.created_at, sessions.seen_at, sqlc.embed(users)
FROM sessions JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = $1;

-- name: TouchSession :exec
UPDATE sessions SET seen_at = $1 WHERE token_hash = $2;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteOtherSessions :execrows
DELETE FROM sessions WHERE user_id = $1 AND token_hash != $2;

-- name: ListSessions :many
SELECT token_hash, created_at, seen_at, user_agent FROM sessions WHERE user_id = $1 ORDER BY seen_at DESC;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE seen_at < $1 OR created_at < $2;

-- name: CreatePasskey :exec
INSERT INTO passkeys (id, user_id, name, credential, created_at) VALUES ($1, $2, $3, $4, $5);

-- name: ListPasskeys :many
SELECT * FROM passkeys WHERE user_id = $1 ORDER BY created_at;

-- name: UpdatePasskeyUse :exec
UPDATE passkeys SET credential = $1, last_used_at = $2 WHERE id = $3;

-- name: DeletePasskey :execrows
DELETE FROM passkeys WHERE id = $1 AND user_id = $2;

-- name: CreateLoginToken :exec
INSERT INTO login_tokens (token_hash, user_id, expires_at) VALUES ($1, $2, $3);

-- name: DeleteExpiredLoginTokens :execrows
DELETE FROM login_tokens WHERE expires_at <= $1;

-- name: UseLoginToken :one
DELETE FROM login_tokens WHERE token_hash = $1 AND expires_at > $2 RETURNING user_id;

-- name: PutAuthFlow :exec
INSERT INTO auth_flows (id, kind, data, expires_at) VALUES ($1, $2, $3, $4);

-- name: TakeAuthFlow :one
DELETE FROM auth_flows WHERE id = $1 RETURNING kind, data, expires_at;

-- name: DeleteExpiredAuthFlows :exec
DELETE FROM auth_flows WHERE expires_at <= $1;

-- name: AuthLimit :one
SELECT window_start, n FROM auth_limits WHERE key = $1;

-- A window older than window_after is over, so the count starts again at 1.
-- name: CountAuthFailure :exec
INSERT INTO auth_limits (key, window_start, n) VALUES (sqlc.arg(key), sqlc.arg(now), 1)
ON CONFLICT (key) DO UPDATE SET
    n = CASE WHEN auth_limits.window_start < sqlc.arg(window_after) THEN 1 ELSE auth_limits.n + 1 END,
    window_start = CASE WHEN auth_limits.window_start < sqlc.arg(window_after) THEN sqlc.arg(now) ELSE auth_limits.window_start END;

-- name: ResetAuthLimit :exec
DELETE FROM auth_limits WHERE key = $1;

-- name: DeleteStaleAuthLimits :exec
DELETE FROM auth_limits WHERE window_start < $1;

-- name: IdentityUser :one
SELECT user_id FROM identities WHERE issuer = $1 AND subject = $2;

-- name: CreateIdentity :exec
INSERT INTO identities (issuer, subject, user_id) VALUES ($1, $2, $3);

-- Background jobs (internal/jobs)

-- name: EnqueueJob :exec
INSERT INTO jobs (kind, payload, run_at, max_attempts, unique_key, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (unique_key) DO NOTHING;

-- Each lookup locks the row it picks and skips rows other claimers hold, so any
-- number of workers in any number of processes never take the same job and never
-- wait on each other. A running job whose lock has expired belonged to a process
-- that died, and is taken first. The two lookups stay separate LIMIT 1 searches so
-- each walks the jobs_due index instead of sorting every due job.
-- name: ClaimJob :one
UPDATE jobs
SET state = 'running', attempts = attempts + 1, locked_until = sqlc.arg(locked_until)
WHERE id = coalesce(
    (SELECT stale.id FROM jobs AS stale
     WHERE stale.state = 'running' AND stale.locked_until < sqlc.arg(now)
     LIMIT 1 FOR UPDATE SKIP LOCKED),
    (SELECT due.id FROM jobs AS due
     WHERE due.state = 'queued' AND due.run_at <= sqlc.arg(now)
     ORDER BY due.run_at, due.id
     LIMIT 1 FOR UPDATE SKIP LOCKED)
)
RETURNING id, kind, payload, attempts, max_attempts;

-- name: FinishJob :exec
DELETE FROM jobs WHERE id = $1;

-- name: RetryJob :exec
UPDATE jobs SET state = 'queued', run_at = $1, last_error = $2 WHERE id = $3;

-- name: ReleaseJob :exec
UPDATE jobs SET state = 'queued', attempts = attempts - 1 WHERE id = $1;

-- The unique key is cleared so a dead scheduled job doesn't block the next one.
-- name: KillJob :exec
UPDATE jobs SET state = 'dead', run_at = $1, last_error = $2, unique_key = NULL WHERE id = $3;

-- name: DeleteDeadJobs :execrows
DELETE FROM jobs WHERE state = 'dead' AND run_at < $1;

-- name: JobCounts :many
SELECT state, count(*) AS n FROM jobs GROUP BY state ORDER BY state;

-- name: DeadJobs :many
SELECT id, kind, attempts, last_error FROM jobs WHERE state = 'dead' ORDER BY id;
