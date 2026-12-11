-- +goose Up
CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    email         TEXT    NOT NULL UNIQUE COLLATE NOCASE CHECK (length(email) BETWEEN 3 AND 254),
    password_hash TEXT,              -- NULL for passkey-, link- or SSO-only accounts
    webauthn_id   BLOB    NOT NULL UNIQUE, -- random 64-byte user handle; never the row id
    created_at    INTEGER NOT NULL   -- unix seconds
);

-- Only a hash of each session token is stored, so a leaked database can't be replayed as cookies.
CREATE TABLE sessions (
    token_hash BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    seen_at    INTEGER NOT NULL,
    user_agent TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user ON sessions (user_id);

CREATE TABLE passkeys (
    id           BLOB    PRIMARY KEY,  -- credential ID from the authenticator
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT    NOT NULL,
    credential   BLOB    NOT NULL,     -- go-webauthn Credential as JSON (public key, sign count, flags)
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
);
CREATE INDEX passkeys_user ON passkeys (user_id);

-- One-time email sign-in links, stored hashed like sessions.
CREATE TABLE login_tokens (
    token_hash BLOB    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);

-- Accounts linked to an outside identity provider (Keycloak, Authentik, Entra ID...).
CREATE TABLE identities (
    issuer  TEXT    NOT NULL,
    subject TEXT    NOT NULL,
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (issuer, subject)
);

-- +goose Down
DROP TABLE identities;
DROP TABLE login_tokens;
DROP TABLE passkeys;
DROP TABLE sessions;
DROP TABLE users;
