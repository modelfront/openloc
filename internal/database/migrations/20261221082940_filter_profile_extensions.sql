-- +goose Up
-- The extra file endings of an org's file configurations: an upload whose
-- ending OpenLoc does not know (.arb, .pxml, .properties) is read with the
-- configuration that names it, in that configuration's format. An ending
-- belongs to at most one configuration per tenant (the primary key). Link
-- rows: a soft-deleted configuration's rows are deleted with it.
CREATE TABLE IF NOT EXISTS filter_profile_extensions (
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    extension text NOT NULL CHECK (extension ~ '^\.[a-z0-9][a-z0-9_-]{0,19}$'),
    filter_profile_id bigint NOT NULL REFERENCES filter_profiles(id) ON DELETE CASCADE,
    PRIMARY KEY (tenant_id, extension)
);
CREATE INDEX IF NOT EXISTS filter_profile_extensions_profile_idx ON filter_profile_extensions (filter_profile_id);

-- +goose Down
DROP TABLE IF EXISTS filter_profile_extensions;
