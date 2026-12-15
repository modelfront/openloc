-- +goose Up
-- A later step sending the job back to a task a vendor did is the vendor's
-- own business from there: these columns are its record of the return.
-- vendor_returned_at marks the task as sent back. A return from outside the
-- vendor takes the task off its member (vendor_returned_from remembers who had
-- it) and keeps why in vendor_return_reason (empty when no reason was given;
-- NULL marks a return by the vendor's own people), for the vendor's admins and
-- project managers; vendor_return_note is what they pass on to the member
-- they give the task to, and what one of the vendor's own people wrote when
-- they sent it back themselves. Columns with no default only touch the catalog.
ALTER TABLE job_step_assignments
    ADD COLUMN vendor_returned_at TIMESTAMPTZ,
    ADD COLUMN vendor_returned_from BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN vendor_return_reason TEXT,
    ADD COLUMN vendor_return_note TEXT;

-- A return belongs to the round of work it started: when the task's status or
-- vendor changes (delivered, sent back again, reset, taken from the vendor),
-- the return ends with it. Every update path is covered, so no query has to
-- remember to clear it.
-- +goose StatementBegin
CREATE FUNCTION jsa_end_vendor_return() RETURNS trigger AS $$
BEGIN
    NEW.vendor_returned_at := NULL;
    NEW.vendor_returned_from := NULL;
    NEW.vendor_return_reason := NULL;
    NEW.vendor_return_note := NULL;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER jsa_end_vendor_return
    BEFORE UPDATE OF status, vendor_tenant_id ON job_step_assignments
    FOR EACH ROW
    WHEN (OLD.vendor_returned_at IS NOT NULL
          AND NEW.vendor_returned_at IS NOT DISTINCT FROM OLD.vendor_returned_at
          AND (OLD.status IS DISTINCT FROM NEW.status
               OR OLD.vendor_tenant_id IS DISTINCT FROM NEW.vendor_tenant_id))
    EXECUTE FUNCTION jsa_end_vendor_return();

-- +goose Down
DROP TRIGGER IF EXISTS jsa_end_vendor_return ON job_step_assignments;
DROP FUNCTION IF EXISTS jsa_end_vendor_return();
ALTER TABLE job_step_assignments
    DROP COLUMN vendor_return_note,
    DROP COLUMN vendor_return_reason,
    DROP COLUMN vendor_returned_from,
    DROP COLUMN vendor_returned_at;
