-- +goose Up
-- The language a signed-in user chose; '' means follow the cookie and browser.
ALTER TABLE users ADD COLUMN locale TEXT NOT NULL DEFAULT '' CHECK (length(locale) <= 35);

-- +goose Down
ALTER TABLE users DROP COLUMN locale;
