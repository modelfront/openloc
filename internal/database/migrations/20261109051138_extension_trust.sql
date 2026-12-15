-- +goose Up
-- Who built an extension and who vouches for it. The trust level comes only
-- from a trusted marketplace counter-signature; anything else is sideloaded.
-- developer_key is the base64 Ed25519 key that signed the zip, NULL when
-- unsigned; an update must carry the same key.
ALTER TABLE extensions
    ADD COLUMN tier text NOT NULL DEFAULT 'sideloaded'
        CHECK (tier IN ('official', 'verified', 'community', 'sideloaded')),
    ADD COLUMN developer_key text;

-- The trust levels an organization lets its owners and admins install. No
-- row means the default in internal/extension (community off).
CREATE TABLE extension_policies (
    tenant_id     bigint PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    allowed_tiers text[] NOT NULL
        CHECK (allowed_tiers <@ ARRAY['official', 'verified', 'community', 'sideloaded']::text[]),
    updated_by    bigint REFERENCES users(id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE extension_policies;
ALTER TABLE extensions DROP COLUMN developer_key, DROP COLUMN tier;
