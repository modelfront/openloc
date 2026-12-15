-- +goose Up
-- A task (one job step) may go to a vendor organization of the project's org.
-- With assigned_to NULL it waits in the vendor's queue; with assigned_to set,
-- the vendor dispatched it to one of its own members. The workflow service
-- checks that the vendor belongs to the project's org.
ALTER TABLE job_step_assignments
  ADD COLUMN vendor_tenant_id bigint REFERENCES tenants(id) ON DELETE SET NULL;
CREATE INDEX idx_jsa_vendor ON job_step_assignments (vendor_tenant_id, status)
  WHERE vendor_tenant_id IS NOT NULL;

-- A workflow step's default may name a vendor instead of a person; new and
-- advancing tasks of that step then go to the vendor's queue.
ALTER TABLE workflow_steps
  ADD COLUMN default_vendor_tenant_id bigint REFERENCES tenants(id) ON DELETE SET NULL;
ALTER TABLE workflow_steps
  ADD CONSTRAINT workflow_steps_one_default
  CHECK (default_assignee IS NULL OR default_vendor_tenant_id IS NULL);

-- +goose Down
ALTER TABLE workflow_steps DROP CONSTRAINT IF EXISTS workflow_steps_one_default;
ALTER TABLE workflow_steps DROP COLUMN IF EXISTS default_vendor_tenant_id;
DROP INDEX IF EXISTS idx_jsa_vendor;
ALTER TABLE job_step_assignments DROP COLUMN IF EXISTS vendor_tenant_id;
