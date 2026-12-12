-- +goose Up
-- The optional CMS: pages are a list of immutable revisions; publishing points
-- a page at one of them and lists the languages it is complete in.
CREATE TABLE cms_pages (
    id                    INTEGER PRIMARY KEY,
    created_at            INTEGER NOT NULL, -- unix seconds
    published_revision_id INTEGER REFERENCES cms_revisions (id)
);

-- doc is the page as JSON (see internal/cms); revisions are never changed.
CREATE TABLE cms_revisions (
    id               INTEGER PRIMARY KEY,
    page_id          INTEGER NOT NULL REFERENCES cms_pages (id) ON DELETE CASCADE,
    base_revision_id INTEGER REFERENCES cms_revisions (id),
    author_email     TEXT    NOT NULL CHECK (length(author_email) <= 254),
    created_at       INTEGER NOT NULL,
    doc              TEXT    NOT NULL CHECK (json_valid(doc) AND length(doc) <= 262144)
);
CREATE INDEX cms_revisions_page ON cms_revisions (page_id, id);

-- +goose StatementBegin
CREATE TRIGGER cms_revisions_immutable BEFORE UPDATE ON cms_revisions
BEGIN
    SELECT RAISE(ABORT, 'cms revisions are immutable');
END;
-- +goose StatementEnd

-- One row per language a published page is complete in: what readers can reach.
CREATE TABLE cms_live (
    lang    TEXT    NOT NULL,
    slug    TEXT    NOT NULL,
    page_id INTEGER NOT NULL REFERENCES cms_pages (id) ON DELETE CASCADE,
    PRIMARY KEY (lang, slug)
);
CREATE INDEX cms_live_page ON cms_live (page_id);

-- +goose Down
DROP TABLE cms_live;
DROP TRIGGER cms_revisions_immutable;
DROP TABLE cms_revisions;
DROP TABLE cms_pages;
