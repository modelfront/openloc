-- +goose Up
-- Integrations installed once for the whole server: the pre-installed ones
-- the image holds. Server-wide by design, so no tenant_id. The zip itself is
-- in object storage under storage_key, so every pod can load every version.
CREATE TABLE server_extensions (
    ext_id         text PRIMARY KEY,
    name           text NOT NULL,
    version        text NOT NULL,
    api_version    integer NOT NULL,
    capabilities   text[] NOT NULL,
    manifest       jsonb NOT NULL,
    -- SHA-256 of the WASM module; it keys the compile cache, as
    -- extensions.sha256 does.
    sha256         text NOT NULL,
    -- SHA-256 of the signed zip, as integrations.lock names it.
    zip_sha256     text NOT NULL,
    storage_key    text NOT NULL,
    developer_key  text NOT NULL,
    developer_name text NOT NULL DEFAULT '',
    icon           bytea,
    installed_at   timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE server_extensions;
