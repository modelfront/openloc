-- +goose Up
-- A job whose bulk machine run used up the day's allowance of its plan: the
-- rest of the run, kept until the plan has room again. One row per job; a
-- later run that waits replaces it. payload is the run's task as the queue
-- takes it.
CREATE TABLE job_waits (
    job_id     bigint PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE,
    tenant_id  bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    task_type  text NOT NULL,
    payload    jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_job_waits_tenant ON job_waits (tenant_id, created_at);

-- +goose Down
DROP TABLE job_waits;
