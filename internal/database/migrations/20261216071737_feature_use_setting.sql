-- +goose Up
-- Whether an organization's feature use goes in the daily Store report, on a
-- server the Store does not share. No row is on. A server the Store shares
-- always counts and does not read it. changed_at: when it last changed; the
-- daily run counts no steps for that day.
CREATE TABLE feature_use_settings (
    tenant_id  bigint      PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    send       boolean     NOT NULL DEFAULT true,
    changed_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE feature_use_settings;
