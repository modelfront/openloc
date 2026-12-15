-- +goose Up
-- This server's connection to the Store: one row or none. The secret is
-- encrypted like the AI vendor keys; the key is a 30-day token the store
-- checks, never this server.
CREATE TABLE app_store_connection (
    id                boolean     PRIMARY KEY DEFAULT true CHECK (id),
    instance_id       text        NOT NULL,
    secret_encrypted  text        NOT NULL,
    plan              text        NOT NULL,
    instance_key      text        NOT NULL,
    key_expires_at    timestamptz NOT NULL,
    company           text        NOT NULL,
    admin_email       text        NOT NULL,
    connected_by      bigint      REFERENCES users (id) ON DELETE SET NULL,
    connected_at      timestamptz NOT NULL DEFAULT now(),
    last_report_at    timestamptz,
    -- The store's refusal of the last report (revoked, unknown), or NULL.
    last_error        text
);

-- +goose Down
DROP TABLE app_store_connection;
