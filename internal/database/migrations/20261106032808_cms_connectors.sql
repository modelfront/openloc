-- +goose Up
-- Content connectors: a connection binds an installed cms_connector extension
-- to one place in an external content system (a repository, a CMS space).
-- A sync lists the items there, fetches the new and changed ones and creates
-- one project from the connection's template; finished jobs are pushed back.
CREATE TABLE cms_connections (
    id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id             bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    ext_id                text NOT NULL,
    name                  text NOT NULL,
    -- The access token, encrypted with the AI secrets key; never returned to
    -- the browser. key_last4 lets the admin tell keys apart.
    token_encrypted       text NOT NULL,
    key_last4             text NOT NULL DEFAULT '',
    base_url              text NOT NULL DEFAULT '',
    -- Values of the manifest's config fields, checked at save.
    config                jsonb NOT NULL DEFAULT '{}',
    template_id           bigint REFERENCES templates(id) ON DELETE SET NULL,
    source_language       text NOT NULL,
    target_languages      text[] NOT NULL,
    -- 0 = sync only on request.
    sync_interval_minutes integer NOT NULL DEFAULT 0
        CHECK (sync_interval_minutes = 0 OR sync_interval_minutes BETWEEN 15 AND 10080),
    next_sync_at          timestamptz,
    last_sync_at          timestamptz,
    last_error            text NOT NULL DEFAULT '',
    -- Set while a sync runs, so one connection never syncs twice at once; a
    -- claim older than the sync timeout is abandoned and may be taken over.
    sync_started_at       timestamptz,
    -- Whoever saved the connection last: syncs run as them, so projects
    -- are created in their name.
    created_by            bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    deleted_at            timestamptz
);
CREATE UNIQUE INDEX cms_connections_tenant_name_live ON cms_connections (tenant_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX cms_connections_due ON cms_connections (next_sync_at) WHERE deleted_at IS NULL AND next_sync_at IS NOT NULL;

-- The last version of each item a sync took in: change detection.
CREATE TABLE cms_items (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id     bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    connection_id bigint NOT NULL REFERENCES cms_connections(id) ON DELETE CASCADE,
    external_id   text NOT NULL,
    path          text NOT NULL,
    version       text NOT NULL,
    file_id       bigint REFERENCES files(id) ON DELETE SET NULL,
    synced_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (connection_id, external_id)
);

-- Which item each synced file came from, so delivery knows where its
-- translation goes.
CREATE TABLE cms_files (
    file_id       bigint PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
    tenant_id     bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    connection_id bigint NOT NULL REFERENCES cms_connections(id) ON DELETE CASCADE,
    project_id    bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    external_id   text NOT NULL,
    path          text NOT NULL,
    version       text NOT NULL
);
CREATE INDEX cms_files_project ON cms_files (project_id);

-- One row per job of a synced file, kept by the trigger below: a job that
-- completes gets a pending delivery; pending → delivered | failed; a job that
-- is reopened goes to reopened and back to pending when it completes again.
CREATE TABLE cms_deliveries (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id       bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    connection_id   bigint NOT NULL REFERENCES cms_connections(id) ON DELETE CASCADE,
    project_id      bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    job_id          bigint NOT NULL UNIQUE REFERENCES jobs(id) ON DELETE CASCADE,
    target_language text NOT NULL,
    status          text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'delivered', 'failed', 'reopened')),
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    -- Set when the sweep queues the row's group, so a group that waits in
    -- the queue is not queued again until this passes.
    queued_until    timestamptz,
    external_url    text NOT NULL DEFAULT '',
    error           text NOT NULL DEFAULT '',
    delivered_at    timestamptz,
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cms_deliveries_due ON cms_deliveries (next_attempt_at) WHERE status = 'pending';
CREATE INDEX cms_deliveries_pending_group ON cms_deliveries (project_id, target_language) WHERE status = 'pending';

-- A job's status change keeps its delivery in step, whichever code path
-- changed it: completed → pending (a new row, or a reopened one rearmed);
-- completed → anything else → reopened, so a reopened job is never pushed
-- before it completes again. Only jobs of synced files of live connections
-- have a delivery.
-- +goose StatementBegin
CREATE FUNCTION cms_job_status_changed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'completed' THEN
        INSERT INTO cms_deliveries (tenant_id, connection_id, project_id, job_id, target_language)
        SELECT f.tenant_id, f.connection_id, f.project_id, NEW.id, NEW.target_language
        FROM cms_files f
        JOIN cms_connections c ON c.id = f.connection_id AND c.deleted_at IS NULL
        WHERE f.file_id = NEW.file_id
        ON CONFLICT (job_id) DO UPDATE
        SET status = 'pending', attempts = 0, next_attempt_at = now(), queued_until = NULL,
            error = '', updated_at = now()
        WHERE cms_deliveries.status = 'reopened';
    ELSIF OLD.status = 'completed' THEN
        UPDATE cms_deliveries SET status = 'reopened', updated_at = now()
        WHERE job_id = NEW.id AND status IN ('pending', 'delivered', 'failed');
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER cms_job_status AFTER UPDATE OF status ON jobs
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION cms_job_status_changed();

-- The history of a connection: every sync and every delivery.
CREATE TABLE cms_runs (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id       bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    connection_id   bigint NOT NULL REFERENCES cms_connections(id) ON DELETE CASCADE,
    kind            text NOT NULL CHECK (kind IN ('sync', 'deliver')),
    status          text NOT NULL DEFAULT 'running'
        CHECK (status IN ('running', 'succeeded', 'no_changes', 'failed')),
    items_seen      integer NOT NULL DEFAULT 0,
    items_changed   integer NOT NULL DEFAULT 0,
    -- Items left out, as [{"path": …, "reason": …}].
    skipped         jsonb NOT NULL DEFAULT '[]',
    project_id      bigint REFERENCES projects(id) ON DELETE SET NULL,
    target_language text NOT NULL DEFAULT '',
    external_url    text NOT NULL DEFAULT '',
    error           text NOT NULL DEFAULT '',
    triggered_by    bigint REFERENCES users(id) ON DELETE SET NULL,
    started_at      timestamptz NOT NULL DEFAULT now(),
    finished_at     timestamptz
);
CREATE INDEX cms_runs_connection ON cms_runs (connection_id, id DESC);
CREATE INDEX cms_runs_running ON cms_runs (started_at) WHERE status = 'running';

-- +goose Down
DROP TRIGGER IF EXISTS cms_job_status ON jobs;
DROP FUNCTION IF EXISTS cms_job_status_changed();
DROP TABLE cms_runs;
DROP TABLE cms_deliveries;
DROP TABLE cms_files;
DROP TABLE cms_items;
DROP TABLE cms_connections;
