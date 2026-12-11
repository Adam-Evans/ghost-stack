-- +goose Up
CREATE TABLE todos (
    id    INTEGER PRIMARY KEY,
    title TEXT    NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    done  BOOLEAN NOT NULL DEFAULT FALSE
);

-- +goose Down
DROP TABLE todos;
