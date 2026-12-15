-- +goose Up
-- One row per organization of a shared server that ticked the hosted papers:
-- who, when, and the id and version of every paper of the tick
-- ([{"id", "version"}]). The first tick is kept; a later version asks nothing
-- again. An organization of a shared server with no row is held at sign-in.
CREATE TABLE hosted_papers_acceptances (
    tenant_id   bigint      PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    user_id     bigint      REFERENCES users (id) ON DELETE SET NULL,
    papers      jsonb       NOT NULL,
    accepted_at timestamptz NOT NULL DEFAULT now()
);

-- The papers the Store gives a shared server (storeapi.Paper); NULL: none.
ALTER TABLE app_store_connection ADD COLUMN papers jsonb;

-- The sign-up tick on the Store Terms, kept by the Store with its version,
-- becomes a Store Terms record like any other. shared_org_terms is no longer
-- read; it goes in a later migration.
INSERT INTO store_terms_acceptances (tenant_id, user_id, terms_version, accepted_at)
SELECT tenant_id, accepted_by, '', accepted_at FROM shared_org_terms
ON CONFLICT (tenant_id) DO NOTHING;

-- +goose Down
-- The copied Store Terms records stay: they are true either way.
ALTER TABLE app_store_connection DROP COLUMN papers;
DROP TABLE hosted_papers_acceptances;
