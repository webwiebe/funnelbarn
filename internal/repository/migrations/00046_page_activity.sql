-- +goose Up
-- What a visitor did on a view: scrolling, visible time, clicks, the links
-- that left the site and the forms used (specs/014).
ALTER TABLE page_visits ADD COLUMN scroll_depth INTEGER;
ALTER TABLE page_visits ADD COLUMN visible_ms INTEGER;
ALTER TABLE page_visits ADD COLUMN clicks INTEGER;

CREATE TABLE page_actions (
    event_id TEXT    PRIMARY KEY,
    visit_id INTEGER NOT NULL REFERENCES page_visits(id) ON DELETE CASCADE,
    kind     TEXT    NOT NULL,
    value    TEXT    NOT NULL
);
CREATE INDEX idx_page_actions_visit ON page_actions (visit_id);

-- +goose Down
DROP TABLE page_actions;
ALTER TABLE page_visits DROP COLUMN clicks;
ALTER TABLE page_visits DROP COLUMN visible_ms;
ALTER TABLE page_visits DROP COLUMN scroll_depth;
