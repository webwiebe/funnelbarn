-- +goose Up
-- One row per page view, derived from events by the writer (specs/014).
CREATE TABLE page_visits (
    id               INTEGER PRIMARY KEY,
    event_id         TEXT    NOT NULL UNIQUE,
    project_id       TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment      TEXT    NOT NULL,
    session_id       TEXT    NOT NULL,
    page_view_id     TEXT    NOT NULL DEFAULT '',
    user_id_hash     TEXT    NOT NULL DEFAULT '',
    page             TEXT    NOT NULL,
    occurred_at      DATETIME NOT NULL,
    day              TEXT    NOT NULL,
    source           TEXT    NOT NULL DEFAULT '',
    utm_source       TEXT    NOT NULL DEFAULT '',
    utm_medium       TEXT    NOT NULL DEFAULT '',
    utm_campaign     TEXT    NOT NULL DEFAULT '',
    previous_page    TEXT    NOT NULL DEFAULT '',
    next_page        TEXT    NOT NULL DEFAULT '',
    device           TEXT    NOT NULL DEFAULT '',
    browser          TEXT    NOT NULL DEFAULT '',
    os               TEXT    NOT NULL DEFAULT '',
    country          TEXT    NOT NULL DEFAULT '',
    connection_class TEXT    NOT NULL DEFAULT '',
    color_scheme     TEXT    NOT NULL DEFAULT '',
    is_entry         INTEGER NOT NULL,
    is_exit          INTEGER NOT NULL,
    returning_visit  INTEGER NOT NULL DEFAULT 0,
    engaged          INTEGER NOT NULL DEFAULT 0,
    ttfb_ms          INTEGER,
    fcp_ms           INTEGER,
    lcp_ms           INTEGER
);
CREATE INDEX idx_page_visits_page ON page_visits (project_id, page, day, environment);
CREATE INDEX idx_page_visits_session ON page_visits (project_id, session_id, occurred_at);
CREATE INDEX idx_page_visits_view ON page_visits (project_id, page_view_id) WHERE page_view_id <> '';
CREATE INDEX idx_page_visits_user ON page_visits (project_id, user_id_hash) WHERE user_id_hash <> '';
CREATE INDEX idx_page_visits_occurred ON page_visits (occurred_at);

-- Totals per page per day. The page list reads only this table.
CREATE TABLE page_daily (
    project_id       TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment      TEXT    NOT NULL,
    day              TEXT    NOT NULL,
    page             TEXT    NOT NULL,
    device           TEXT    NOT NULL,
    views            INTEGER NOT NULL,
    visits           INTEGER NOT NULL,
    returning_visits INTEGER NOT NULL,
    entries          INTEGER NOT NULL,
    exits            INTEGER NOT NULL,
    engaged          INTEGER NOT NULL,
    bounces          INTEGER NOT NULL,
    PRIMARY KEY (project_id, day, page, environment, device)
);
CREATE INDEX idx_page_daily_day ON page_daily (day);

-- Page days whose totals must be recomputed.
CREATE TABLE page_dirty (
    project_id  TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment TEXT NOT NULL,
    day         TEXT NOT NULL,
    page        TEXT NOT NULL,
    PRIMARY KEY (project_id, day, page, environment)
);

-- The last event the indexer has read.
CREATE TABLE page_cursor (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    last_rowid INTEGER NOT NULL,
    event_id   TEXT    NOT NULL
);

-- +goose Down
DROP TABLE page_cursor;
DROP TABLE page_dirty;
DROP TABLE page_daily;
DROP TABLE page_visits;
