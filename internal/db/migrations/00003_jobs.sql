-- +goose Up
-- Background jobs (internal/jobs). A finished job is deleted; a dead one is kept
-- with its last error until it's pruned, so failures can be inspected.
CREATE TABLE jobs (
    id           INTEGER PRIMARY KEY,
    kind         TEXT    NOT NULL,
    payload      BLOB    NOT NULL,
    state        TEXT    NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'dead')),
    run_at       INTEGER NOT NULL, -- when queued: due time; when dead: time of death
    attempts     INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL,
    locked_until INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT    NOT NULL DEFAULT '',
    unique_key   TEXT    UNIQUE,
    created_at   INTEGER NOT NULL
);

CREATE INDEX jobs_due ON jobs (state, run_at);

-- +goose Down
DROP TABLE jobs;
