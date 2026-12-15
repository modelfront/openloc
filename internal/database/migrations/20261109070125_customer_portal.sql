-- +goose Up
-- Customer portal: self-service MT for the org's own employees.

-- The role a person joining through the org's open-registration domain gets.
ALTER TABLE tenants
    ADD COLUMN domain_join_role text NOT NULL DEFAULT 'project_manager'
        CHECK (domain_join_role IN ('project_manager', 'linguist', 'requester'));

-- The Raw MT templates an admin publishes to the portal. A setup's id is its
-- template id; the template's languages are the setup's.
CREATE TABLE portal_org_setups (
    tenant_id   bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    template_id bigint NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
    label       text   NOT NULL CHECK (length(btrim(label)) > 0),
    is_default  boolean NOT NULL DEFAULT false,
    position    integer NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, template_id)
);
CREATE UNIQUE INDEX portal_org_setups_one_default ON portal_org_setups (tenant_id) WHERE is_default;

-- The setup each user last translated with.
CREATE TABLE portal_user_prefs (
    tenant_id        bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id          bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    last_template_id bigint REFERENCES templates(id) ON DELETE SET NULL,
    PRIMARY KEY (tenant_id, user_id)
);

-- Where a project was made: the app (and API) or the portal.
ALTER TABLE projects
    ADD COLUMN created_via text NOT NULL DEFAULT 'app' CHECK (created_via IN ('app', 'portal'));
CREATE INDEX projects_portal_by_creator ON projects (tenant_id, created_by, id DESC)
    WHERE created_via = 'portal' AND deleted_at IS NULL;

-- One row per language of a text translated in the portal without a
-- project: who asked, the pair and the size. The text itself is never kept.
CREATE TABLE portal_text_usage (
    id              bigserial PRIMARY KEY,
    tenant_id       bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id         bigint REFERENCES users(id) ON DELETE SET NULL,
    template_id     bigint REFERENCES templates(id) ON DELETE SET NULL,
    source_language text NOT NULL,
    target_language text NOT NULL,
    words           integer NOT NULL,
    characters      integer NOT NULL,
    segments        integer NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_portal_text_usage_tenant_created ON portal_text_usage (tenant_id, created_at);

-- +goose Down
-- The code before this migration lets unknown roles through its linguist
-- gates, so requesters become linguists (the most restricted role it knows).
UPDATE memberships SET role = 'linguist' WHERE role = 'requester';
UPDATE invites SET role = 'linguist' WHERE role = 'requester';
DROP TABLE IF EXISTS portal_text_usage;
DROP INDEX IF EXISTS projects_portal_by_creator;
ALTER TABLE projects DROP COLUMN IF EXISTS created_via;
DROP TABLE IF EXISTS portal_user_prefs;
DROP TABLE IF EXISTS portal_org_setups;
ALTER TABLE tenants DROP COLUMN IF EXISTS domain_join_role;
