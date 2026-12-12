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

-- name: SetUserLocale :exec
UPDATE users SET locale = ? WHERE id = ?;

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

-- name: DeleteExpiredLoginTokens :execrows
DELETE FROM login_tokens WHERE expires_at <= ?;

-- name: UseLoginToken :one
DELETE FROM login_tokens WHERE token_hash = ? AND expires_at > ? RETURNING user_id;

-- name: IdentityUser :one
SELECT user_id FROM identities WHERE issuer = ? AND subject = ?;

-- name: CreateIdentity :exec
INSERT INTO identities (issuer, subject, user_id) VALUES (?, ?, ?);

-- Background jobs (internal/jobs)

-- name: EnqueueJob :exec
INSERT INTO jobs (kind, payload, run_at, max_attempts, unique_key, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (unique_key) DO NOTHING;

-- Claim is one statement, and SQLite runs one writer at a time, so two workers
-- can never take the same job. A running job whose lock has expired belonged to
-- a process that died, and is taken first. The two lookups are separate LIMIT 1
-- searches on purpose: joined with OR, SQLite collects and sorts every due job
-- to pick one, and claims slow from 0.07 ms to 0.74 ms at 4,000 queued.
-- name: ClaimJob :one
UPDATE jobs
SET state = 'running', attempts = attempts + 1, locked_until = sqlc.arg(locked_until)
WHERE id = coalesce(
    (SELECT stale.id FROM jobs AS stale
     WHERE stale.state = 'running' AND stale.locked_until < sqlc.arg(now)
     LIMIT 1),
    (SELECT due.id FROM jobs AS due
     WHERE due.state = 'queued' AND due.run_at <= sqlc.arg(now)
     ORDER BY due.run_at, due.id
     LIMIT 1)
)
RETURNING id, kind, payload, attempts, max_attempts;

-- name: FinishJob :exec
DELETE FROM jobs WHERE id = ?;

-- name: RetryJob :exec
UPDATE jobs SET state = 'queued', run_at = ?, last_error = ? WHERE id = ?;

-- name: ReleaseJob :exec
UPDATE jobs SET state = 'queued', attempts = attempts - 1 WHERE id = ?;

-- The unique key is cleared so a dead scheduled job doesn't block the next one.
-- name: KillJob :exec
UPDATE jobs SET state = 'dead', run_at = ?, last_error = ?, unique_key = NULL WHERE id = ?;

-- name: DeleteDeadJobs :execrows
DELETE FROM jobs WHERE state = 'dead' AND run_at < ?;

-- name: JobCounts :many
SELECT state, count(*) AS n FROM jobs GROUP BY state ORDER BY state;

-- name: DeadJobs :many
SELECT id, kind, attempts, last_error FROM jobs WHERE state = 'dead' ORDER BY id;

-- cms:start
-- name: CreateCMSPage :one
INSERT INTO cms_pages (created_at) VALUES (?) RETURNING id;

-- name: CMSPageExists :one
SELECT count(*) FROM cms_pages WHERE id = ?;

-- name: CMSPages :many
SELECT p.id, p.published_revision_id, r.id AS latest_revision_id, r.author_email, r.created_at, r.doc
FROM cms_pages p
JOIN cms_revisions r ON r.id = (SELECT max(id) FROM cms_revisions WHERE page_id = p.id)
ORDER BY p.id;

-- name: CMSPublishedRevision :one
SELECT published_revision_id FROM cms_pages WHERE id = ?;

-- name: CreateCMSRevision :one
INSERT INTO cms_revisions (page_id, base_revision_id, author_email, created_at, doc)
VALUES (?, ?, ?, ?, ?) RETURNING *;

-- name: LatestCMSRevision :one
SELECT * FROM cms_revisions WHERE page_id = ? ORDER BY id DESC LIMIT 1;

-- name: CMSRevision :one
SELECT * FROM cms_revisions WHERE id = ? AND page_id = ?;

-- name: CMSRevisions :many
SELECT id, base_revision_id, author_email, created_at FROM cms_revisions WHERE page_id = ? ORDER BY id DESC;

-- name: SetCMSPublished :exec
UPDATE cms_pages SET published_revision_id = ? WHERE id = ?;

-- name: DeleteCMSLive :exec
DELETE FROM cms_live WHERE page_id = ?;

-- name: CreateCMSLive :exec
INSERT INTO cms_live (lang, slug, page_id) VALUES (?, ?, ?);

-- name: CMSLiveOwner :one
SELECT page_id FROM cms_live WHERE lang = ? AND slug = ?;

-- name: CMSLivePage :one
SELECT r.page_id, r.id, r.doc
FROM cms_live l
JOIN cms_pages p ON p.id = l.page_id
JOIN cms_revisions r ON r.id = p.published_revision_id
WHERE l.lang = ? AND l.slug = ?;

-- name: CMSLiveLanguages :many
SELECT lang, slug FROM cms_live WHERE page_id = ? ORDER BY lang;

-- name: CreateCMSMedia :exec
INSERT INTO cms_media (hash, format, width, height, bytes, uploaded_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (hash) DO NOTHING;

-- name: CMSMedia :one
SELECT * FROM cms_media WHERE hash = ?;

-- name: ListCMSMedia :many
SELECT * FROM cms_media ORDER BY created_at DESC, hash LIMIT ?;
-- cms:end
