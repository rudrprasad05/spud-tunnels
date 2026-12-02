-- +goose Up
CREATE TABLE app_metadata (
    application_key TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE app_metadata;
