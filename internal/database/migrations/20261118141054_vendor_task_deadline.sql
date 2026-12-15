-- +goose Up
-- A vendor's own due date for a client task: the date its linguist works to,
-- never later than the client's deadline. The vendor's own record; the client
-- never sees it.
ALTER TABLE job_step_assignments ADD COLUMN vendor_deadline TIMESTAMPTZ;

-- NOT VALID: checked on every new and changed row, without scanning the
-- table under this ALTER's lock (every existing row holds NULL).
-- 20261119064457_vendor_task_validate validates it without blocking reads or
-- writes.
-- deploy-safe: the release before this one never writes vendor_deadline, so
-- every row it writes holds NULL there and passes the CHECK.
ALTER TABLE job_step_assignments
    ADD CONSTRAINT jsa_vendor_deadline_needs_vendor
        CHECK (vendor_deadline IS NULL OR vendor_tenant_id IS NOT NULL) NOT VALID;

-- The vendor's date follows the client's task on every write path, so no
-- query has to remember it: it ends when the task leaves the vendor, and it
-- moves back to the client's deadline when the client sets one earlier. The
-- vendor's own write is refused before it gets here (vendorwork), so only a
-- client's change is ever moved by this trigger.
-- +goose StatementBegin
CREATE FUNCTION jsa_fit_vendor_deadline() RETURNS trigger AS $$
BEGIN
    IF NEW.vendor_tenant_id IS NULL
       OR (TG_OP = 'UPDATE' AND NEW.vendor_tenant_id IS DISTINCT FROM OLD.vendor_tenant_id) THEN
        NEW.vendor_deadline := NULL;
    ELSIF NEW.deadline IS NOT NULL AND NEW.vendor_deadline > NEW.deadline THEN
        NEW.vendor_deadline := NEW.deadline;
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER jsa_fit_vendor_deadline
    BEFORE INSERT OR UPDATE OF deadline, vendor_deadline, vendor_tenant_id ON job_step_assignments
    FOR EACH ROW
    WHEN (NEW.vendor_deadline IS NOT NULL)
    EXECUTE FUNCTION jsa_fit_vendor_deadline();

-- +goose Down
DROP TRIGGER IF EXISTS jsa_fit_vendor_deadline ON job_step_assignments;
DROP FUNCTION IF EXISTS jsa_fit_vendor_deadline();
ALTER TABLE job_step_assignments
    DROP CONSTRAINT IF EXISTS jsa_vendor_deadline_needs_vendor,
    DROP COLUMN IF EXISTS vendor_deadline;
