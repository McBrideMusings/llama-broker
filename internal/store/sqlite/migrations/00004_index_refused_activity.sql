-- +goose Up
CREATE INDEX idx_activity_refused
    ON activity (id)
    WHERE (CASE WHEN json_valid(metadata_json) THEN json_extract(metadata_json, '$.refused') IS NOT NULL ELSE 0 END) = 1;

-- +goose Down
DROP INDEX idx_activity_refused;
