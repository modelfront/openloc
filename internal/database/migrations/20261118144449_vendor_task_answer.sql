-- +goose Up
-- A vendor org answers each task its client sends it: it accepts it, declines
-- it with a reason (the task goes back to the client), or proposes another
-- deadline for the client to approve. Until it accepts, nobody at the vendor
-- works the task.
--   waiting   the task is with the vendor, no answer yet
--   proposed  the vendor proposed vendor_proposed_deadline; the client decides
--   accepted  the vendor took it on
--   declined  the vendor (vendor_declined_by) gave it back with
--             vendor_decline_reason; the task has no vendor until the client
--             assigns it again
ALTER TABLE job_step_assignments
    ADD COLUMN vendor_answer TEXT,
    ADD COLUMN vendor_sent_at TIMESTAMPTZ,
    ADD COLUMN vendor_sent_by BIGINT,
    ADD COLUMN vendor_proposed_deadline TIMESTAMPTZ,
    ADD COLUMN vendor_declined_by BIGINT,
    ADD COLUMN vendor_decline_reason TEXT;

-- Tasks already with a vendor were taken on before answers existed.
UPDATE job_step_assignments
SET vendor_answer = 'accepted', vendor_sent_at = created_at
WHERE vendor_tenant_id IS NOT NULL;

-- NOT VALID: checked on every new and changed row, without scanning the
-- table under this ALTER's lock. 20261119064457_vendor_task_validate
-- validates them without blocking reads or writes.
-- deploy-safe: the release before this one never writes the columns above;
-- the jsa_vendor_answer trigger below fills them on every row it writes, in
-- the shape these constraints ask for, and a person it gives a waiting task
-- accepts it. Only a task with a proposed deadline refuses a person, and only
-- this release can propose one.
ALTER TABLE job_step_assignments
    ADD CONSTRAINT jsa_vendor_answer_values
        CHECK (vendor_answer IN ('waiting', 'proposed', 'accepted', 'declined')) NOT VALID,
    ADD CONSTRAINT jsa_vendor_sent_by_fk
        FOREIGN KEY (vendor_sent_by) REFERENCES users(id) ON DELETE SET NULL NOT VALID,
    ADD CONSTRAINT jsa_vendor_declined_by_fk
        FOREIGN KEY (vendor_declined_by) REFERENCES tenants(id) ON DELETE SET NULL NOT VALID,
    ADD CONSTRAINT jsa_vendor_answer_with_vendor
        CHECK ((vendor_tenant_id IS NOT NULL) = COALESCE(vendor_answer IN ('waiting', 'proposed', 'accepted'), false)) NOT VALID,
    ADD CONSTRAINT jsa_vendor_proposed_deadline
        CHECK (COALESCE(vendor_answer = 'proposed', false) = (vendor_proposed_deadline IS NOT NULL)) NOT VALID,
    ADD CONSTRAINT jsa_vendor_decline_reason
        CHECK (COALESCE(vendor_answer = 'declined', false) = (vendor_decline_reason IS NOT NULL)) NOT VALID,
    -- Only an accepted task goes to one of the vendor's people.
    ADD CONSTRAINT jsa_vendor_person_accepted
        CHECK (vendor_tenant_id IS NULL OR assigned_to IS NULL OR vendor_answer = 'accepted') NOT VALID;

-- The answer belongs to the task as it was sent. Every path that puts a task
-- with a vendor (an assignment, a step's vendor default at upload, advance or
-- a workflow change) starts a new wait; every path that takes it away (the
-- client assigning someone else, the vendor org leaving) ends it. A declined
-- task keeps its decline until the client assigns it or it is completed.
-- vendor_sent_by is whoever assigned the task to the vendor (NULL when a
-- step's default put it there); only the assignment sets it.
-- A client changing the deadline of a task with a proposal asks the vendor
-- again, and a person given a waiting task accepts it (the vendor's Assign
-- also says so in History). No query has to remember any of it.
-- +goose StatementBegin
CREATE FUNCTION jsa_vendor_answer() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'INSERT' OR NEW.vendor_tenant_id IS DISTINCT FROM OLD.vendor_tenant_id THEN
        IF NEW.vendor_tenant_id IS NOT NULL THEN
            -- A task that already has one of the vendor's people was accepted.
            NEW.vendor_answer := CASE WHEN NEW.assigned_to IS NULL THEN 'waiting' ELSE 'accepted' END;
            NEW.vendor_sent_at := now();
            NEW.vendor_proposed_deadline := NULL;
            NEW.vendor_declined_by := NULL;
            NEW.vendor_decline_reason := NULL;
        ELSIF NEW.vendor_answer IS DISTINCT FROM 'declined' THEN
            NEW.vendor_answer := NULL;
            NEW.vendor_sent_at := NULL;
            NEW.vendor_sent_by := NULL;
            NEW.vendor_proposed_deadline := NULL;
            NEW.vendor_declined_by := NULL;
            NEW.vendor_decline_reason := NULL;
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.vendor_answer = 'declined' AND NEW.vendor_answer = 'declined'
       AND (NEW.assigned_to IS DISTINCT FROM OLD.assigned_to OR NEW.status = 'completed') THEN
        NEW.vendor_answer := NULL;
        NEW.vendor_sent_at := NULL;
        NEW.vendor_sent_by := NULL;
        NEW.vendor_declined_by := NULL;
        NEW.vendor_decline_reason := NULL;
    ELSIF OLD.vendor_answer = 'proposed' AND NEW.vendor_answer = 'proposed'
          AND NEW.deadline IS DISTINCT FROM OLD.deadline THEN
        NEW.vendor_answer := 'waiting';
        NEW.vendor_proposed_deadline := NULL;
    ELSIF OLD.vendor_answer = 'waiting' AND NEW.vendor_answer = 'waiting'
          AND OLD.assigned_to IS NULL AND NEW.assigned_to IS NOT NULL THEN
        NEW.vendor_answer := 'accepted';
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER jsa_vendor_answer
    BEFORE INSERT OR UPDATE OF vendor_tenant_id, assigned_to, status, deadline ON job_step_assignments
    FOR EACH ROW
    EXECUTE FUNCTION jsa_vendor_answer();

-- +goose Down
DROP TRIGGER IF EXISTS jsa_vendor_answer ON job_step_assignments;
DROP FUNCTION IF EXISTS jsa_vendor_answer();
ALTER TABLE job_step_assignments
    DROP CONSTRAINT IF EXISTS jsa_vendor_person_accepted,
    DROP CONSTRAINT IF EXISTS jsa_vendor_decline_reason,
    DROP CONSTRAINT IF EXISTS jsa_vendor_proposed_deadline,
    DROP CONSTRAINT IF EXISTS jsa_vendor_answer_with_vendor,
    DROP CONSTRAINT IF EXISTS jsa_vendor_declined_by_fk,
    DROP CONSTRAINT IF EXISTS jsa_vendor_sent_by_fk,
    DROP CONSTRAINT IF EXISTS jsa_vendor_answer_values,
    DROP COLUMN IF EXISTS vendor_decline_reason,
    DROP COLUMN IF EXISTS vendor_declined_by,
    DROP COLUMN IF EXISTS vendor_proposed_deadline,
    DROP COLUMN IF EXISTS vendor_sent_by,
    DROP COLUMN IF EXISTS vendor_sent_at,
    DROP COLUMN IF EXISTS vendor_answer;
