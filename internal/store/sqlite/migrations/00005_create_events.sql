-- +goose Up
CREATE TABLE events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    ts_first INTEGER NOT NULL,
    ts_last INTEGER NOT NULL,
    kind TEXT NOT NULL,
    tenant TEXT NOT NULL DEFAULT '',
    model_id TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    count INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX idx_events_first ON events (ts_first DESC, id DESC);
CREATE INDEX idx_events_fold ON events (kind, tenant, model_id, ts_first);

-- +goose Down
DROP TABLE events;
