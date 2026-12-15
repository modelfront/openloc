-- +goose NO TRANSACTION
-- +goose Up
-- The second half of 20261118141054_vendor_task_deadline and
-- 20261118144449_vendor_task_answer: validate the constraints they added
-- NOT VALID, and build their indexes.
--
-- VALIDATE CONSTRAINT scans with a lock that lets reads and writes go on, and
-- CONCURRENTLY builds an index the same way; neither may run inside a
-- transaction with the ALTER that added the columns, which is why they are a
-- migration of their own. A failed concurrent build leaves an invalid index
-- behind, so each is dropped first: a re-run after a partial failure builds it
-- again.
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_deadline_needs_vendor;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_answer_values;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_sent_by_fk;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_declined_by_fk;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_answer_with_vendor;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_proposed_deadline;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_decline_reason;
ALTER TABLE job_step_assignments VALIDATE CONSTRAINT jsa_vendor_person_accepted;

-- The deadline scan finds a linguist's reminder by the vendor's date too.
DROP INDEX CONCURRENTLY IF EXISTS idx_jsa_vendor_deadline;
CREATE INDEX CONCURRENTLY idx_jsa_vendor_deadline ON job_step_assignments (vendor_deadline)
    WHERE vendor_deadline IS NOT NULL;

-- The vendor's "To answer" list.
DROP INDEX CONCURRENTLY IF EXISTS idx_jsa_vendor_unanswered;
CREATE INDEX CONCURRENTLY idx_jsa_vendor_unanswered ON job_step_assignments (vendor_tenant_id)
    WHERE vendor_answer IN ('waiting', 'proposed');

-- +goose Down
-- A validated constraint stays valid; only the indexes go.
DROP INDEX CONCURRENTLY IF EXISTS idx_jsa_vendor_unanswered;
DROP INDEX CONCURRENTLY IF EXISTS idx_jsa_vendor_deadline;
