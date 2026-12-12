-- +goose Up
-- Images uploaded to the CMS. The files live in the media folder, named by
-- the hash of the re-encoded original; this table says which exist.
CREATE TABLE cms_media (
    hash        TEXT    PRIMARY KEY CHECK (length(hash) = 64),
    format      TEXT    NOT NULL CHECK (format IN ('jpeg', 'png')),
    width       INTEGER NOT NULL CHECK (width > 0),
    height      INTEGER NOT NULL CHECK (height > 0),
    bytes       INTEGER NOT NULL,
    uploaded_by TEXT    NOT NULL CHECK (length(uploaded_by) <= 254),
    created_at  INTEGER NOT NULL
);

-- +goose Down
DROP TABLE cms_media;
