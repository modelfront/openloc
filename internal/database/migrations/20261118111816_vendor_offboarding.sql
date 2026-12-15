-- +goose Up
-- Offboarding a vendor without deleting anything.
-- disabled_reason says why a vendor org membership is disabled: 'inactive'
-- (the 90-day sweep) or 'offboarded' (a vendor admin turned it off). The
-- client may enable a vendor admin only when it is not 'offboarded'. No CHECK
-- pairs it with disabled_at: pods of the previous release still disable and
-- enable without it during a rolling deploy.
ALTER TABLE memberships
    ADD COLUMN disabled_reason text
        CHECK (disabled_reason IN ('inactive', 'offboarded'));
UPDATE memberships SET disabled_reason = 'inactive' WHERE disabled_at IS NOT NULL;

-- vendor_disabled_at: the client turned the whole vendor org off. Its people
-- cannot use it until the client enables it again; nothing is deleted.
-- deploy-safe: the CHECK reads only the new column, which the old code never writes
ALTER TABLE tenants
    ADD COLUMN vendor_disabled_at timestamptz,
    ADD CONSTRAINT tenants_vendor_disabled_kind
        CHECK (vendor_disabled_at IS NULL OR kind = 'vendor');

-- +goose Down
ALTER TABLE tenants
    DROP CONSTRAINT IF EXISTS tenants_vendor_disabled_kind,
    DROP COLUMN IF EXISTS vendor_disabled_at;
ALTER TABLE memberships
    DROP COLUMN IF EXISTS disabled_reason;
