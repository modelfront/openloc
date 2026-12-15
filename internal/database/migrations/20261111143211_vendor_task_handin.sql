-- +goose Up
-- A vendor's linguist completing a task hands it in to the vendor's admins and
-- project managers, who deliver it to the client. Until then the client's task
-- stays in progress; these columns are the vendor's own record of the hand-in.
ALTER TABLE job_step_assignments
    ADD COLUMN vendor_ready_at TIMESTAMPTZ,
    ADD COLUMN vendor_ready_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN vendor_ready_note TEXT;

-- A hand-in belongs to the task as it was handed in: when the task's status,
-- start, person or vendor changes (delivered, sent back by the client,
-- reopened, given to someone else), the hand-in ends with it. Every update
-- path is covered, so no query has to remember to clear it.
-- +goose StatementBegin
CREATE FUNCTION jsa_end_vendor_handin() RETURNS trigger AS $$
BEGIN
    NEW.vendor_ready_at := NULL;
    NEW.vendor_ready_by := NULL;
    NEW.vendor_ready_note := NULL;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER jsa_end_vendor_handin
    BEFORE UPDATE OF status, started_at, assigned_to, vendor_tenant_id ON job_step_assignments
    FOR EACH ROW
    WHEN (OLD.vendor_ready_at IS NOT NULL
          AND NEW.vendor_ready_at IS NOT DISTINCT FROM OLD.vendor_ready_at
          AND (OLD.status IS DISTINCT FROM NEW.status
               OR OLD.started_at IS DISTINCT FROM NEW.started_at
               OR OLD.assigned_to IS DISTINCT FROM NEW.assigned_to
               OR OLD.vendor_tenant_id IS DISTINCT FROM NEW.vendor_tenant_id))
    EXECUTE FUNCTION jsa_end_vendor_handin();

CREATE INDEX idx_jsa_vendor_ready ON job_step_assignments (vendor_tenant_id)
    WHERE vendor_ready_at IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_jsa_vendor_ready;
DROP TRIGGER IF EXISTS jsa_end_vendor_handin ON job_step_assignments;
DROP FUNCTION IF EXISTS jsa_end_vendor_handin();
ALTER TABLE job_step_assignments
    DROP COLUMN vendor_ready_note,
    DROP COLUMN vendor_ready_by,
    DROP COLUMN vendor_ready_at;
