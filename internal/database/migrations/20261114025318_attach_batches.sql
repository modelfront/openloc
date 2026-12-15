-- +goose Up
-- A batch of assistant uploads added to one project in the background, one
-- file at a time, in the name of the user who sent them.
CREATE TABLE attach_batches (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    project_id  bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    -- The sender's role when the batch was made, and whether they were a
    -- platform operator signed in as the org: an impersonation token has no
    -- membership row to read the role from later.
    role        text NOT NULL,
    impersonated boolean NOT NULL DEFAULT false,
    run_analysis boolean NOT NULL DEFAULT false,
    status      text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    error       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- Touched per file, so the sweep can tell a running batch from a lost one.
    updated_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX attach_batches_open ON attach_batches (updated_at) WHERE status IN ('queued', 'running');
CREATE INDEX attach_batches_finished ON attach_batches (finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE attach_batch_files (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    batch_id    bigint NOT NULL REFERENCES attach_batches(id) ON DELETE CASCADE,
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    position    int NOT NULL,
    -- No foreign key: the upload is purged after it expires, the row stays.
    upload_id   uuid NOT NULL,
    filename    text NOT NULL,
    size_bytes  bigint NOT NULL DEFAULT 0,
    xlsx_layout jsonb,
    status      text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'added', 'failed')),
    attempts    int NOT NULL DEFAULT 0,
    file_id     bigint REFERENCES files(id) ON DELETE SET NULL,
    warnings    text[] NOT NULL DEFAULT '{}',
    error       text NOT NULL DEFAULT '',
    UNIQUE (batch_id, position),
    UNIQUE (batch_id, upload_id)
);

-- +goose Down
DROP TABLE attach_batch_files;
DROP TABLE attach_batches;
