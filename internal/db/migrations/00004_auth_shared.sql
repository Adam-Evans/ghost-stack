-- +goose Up
-- State that every app instance must share. A passkey or OIDC sign-in spans two
-- requests, which can reach different instances; each row is taken once.
CREATE TABLE auth_flows (
    id         TEXT   PRIMARY KEY,
    kind       TEXT   NOT NULL,
    data       BYTEA  NOT NULL, -- JSON
    expires_at BIGINT NOT NULL
);

-- Failed sign-ins and link requests per key in a fixed window, so the limit
-- holds however many instances an attacker's requests are spread over.
CREATE TABLE auth_limits (
    key          TEXT   PRIMARY KEY,
    window_start BIGINT NOT NULL,
    n            BIGINT NOT NULL
);

-- +goose Down
DROP TABLE auth_limits;
DROP TABLE auth_flows;
