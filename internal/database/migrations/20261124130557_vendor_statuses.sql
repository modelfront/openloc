-- +goose Up
-- Vendor statuses: Testing, Active and On hold say whether a vendor org (set
-- by its client) or a vendor's member (set by the vendor's admins) takes new
-- work; Disabled and Archived stay the existing access switches
-- (tenants.vendor_disabled_at, memberships.disabled_at), with the kind of
-- switch beside them. Only vendor orgs and their members read these columns.
--
-- work_status: 'testing' and 'active' take new work, 'on_hold' does not.
-- on_hold_until: when a hold ends by itself: the vendor org or member is
-- then disabled (the hold sweep). status_before_hold: the status before the
-- hold, which an enable after it goes back to. status_note: why, for the
-- current status.
-- deploy-safe: new columns with defaults the old code never reads or writes
ALTER TABLE tenants
    ADD COLUMN vendor_work_status text NOT NULL DEFAULT 'active'
        CHECK (vendor_work_status IN ('testing', 'active', 'on_hold')),
    ADD COLUMN vendor_on_hold_until timestamptz,
    ADD COLUMN vendor_status_before_hold text
        CHECK (vendor_status_before_hold IN ('testing', 'active')),
    ADD COLUMN vendor_status_note text
        CHECK (char_length(vendor_status_note) <= 500),
    ADD COLUMN vendor_disabled_kind text
        CHECK (vendor_disabled_kind IN ('disabled', 'archived'));

-- deploy-safe: new columns with defaults the old code never reads or writes
ALTER TABLE memberships
    ADD COLUMN work_status text NOT NULL DEFAULT 'active'
        CHECK (work_status IN ('testing', 'active', 'on_hold')),
    ADD COLUMN on_hold_until timestamptz,
    ADD COLUMN status_before_hold text
        CHECK (status_before_hold IN ('testing', 'active')),
    ADD COLUMN status_note text
        CHECK (char_length(status_note) <= 500);

-- 'archived': a vendor's admins ended the relationship normally. Like
-- 'offboarded', only the vendor enables it again.
-- deploy-safe: the old code never writes 'archived'
ALTER TABLE memberships DROP CONSTRAINT memberships_disabled_reason_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_disabled_reason_check
    CHECK (disabled_reason IN ('inactive', 'offboarded', 'email_changed', 'archived'));

-- The sweep that ends holds, every 5 minutes, reads only the rows on hold with an end time.
CREATE INDEX tenants_vendor_hold_ends_idx ON tenants (vendor_on_hold_until)
    WHERE vendor_work_status = 'on_hold' AND vendor_on_hold_until IS NOT NULL;
CREATE INDEX memberships_hold_ends_idx ON memberships (on_hold_until)
    WHERE work_status = 'on_hold' AND on_hold_until IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS memberships_hold_ends_idx;
DROP INDEX IF EXISTS tenants_vendor_hold_ends_idx;
UPDATE memberships SET disabled_reason = 'offboarded' WHERE disabled_reason = 'archived';
ALTER TABLE memberships DROP CONSTRAINT memberships_disabled_reason_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_disabled_reason_check
    CHECK (disabled_reason IN ('inactive', 'offboarded', 'email_changed'));
ALTER TABLE memberships
    DROP COLUMN IF EXISTS status_note,
    DROP COLUMN IF EXISTS status_before_hold,
    DROP COLUMN IF EXISTS on_hold_until,
    DROP COLUMN IF EXISTS work_status;
ALTER TABLE tenants
    DROP COLUMN IF EXISTS vendor_disabled_kind,
    DROP COLUMN IF EXISTS vendor_status_note,
    DROP COLUMN IF EXISTS vendor_status_before_hold,
    DROP COLUMN IF EXISTS vendor_on_hold_until,
    DROP COLUMN IF EXISTS vendor_work_status;
