-- +goose Up
-- Per organization and UTC day, for the Store report while the server counts
-- its feature use: the segments a person confirmed for the first time, the
-- language model keys it added and the invites it sent. Days recorded before
-- these columns keep 0.
ALTER TABLE app_store_usage_daily
    ADD COLUMN segments_confirmed bigint NOT NULL DEFAULT 0,
    ADD COLUMN ai_keys_added      bigint NOT NULL DEFAULT 0,
    ADD COLUMN invites_sent       bigint NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE app_store_usage_daily
    DROP COLUMN invites_sent,
    DROP COLUMN ai_keys_added,
    DROP COLUMN segments_confirmed;
