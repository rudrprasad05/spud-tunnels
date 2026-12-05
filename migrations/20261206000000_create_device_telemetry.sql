-- +goose Up
CREATE TABLE device_latest_telemetry (
    network_id TEXT NOT NULL,
    device_id TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL,
    telemetry JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (network_id, device_id)
);

CREATE TABLE device_metric_samples (
    id BIGSERIAL PRIMARY KEY,
    network_id TEXT NOT NULL,
    device_id TEXT NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL,
    cpu_usage_percent DOUBLE PRECISION,
    cpu_frequency_mhz DOUBLE PRECISION,
    memory_used_bytes BIGINT,
    memory_available_bytes BIGINT,
    memory_usage_percent DOUBLE PRECISION,
    storage_used_bytes BIGINT,
    storage_available_bytes BIGINT,
    storage_usage_percent DOUBLE PRECISION,
    cpu_temperature_celsius DOUBLE PRECISION,
    fan_rpm DOUBLE PRECISION,
    telemetry JSONB NOT NULL
);

CREATE INDEX device_metric_samples_lookup
    ON device_metric_samples (network_id, device_id, recorded_at);

-- +goose Down
DROP TABLE device_metric_samples;
DROP TABLE device_latest_telemetry;
