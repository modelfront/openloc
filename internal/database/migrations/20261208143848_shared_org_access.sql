-- +goose Up
-- On a server we host and share, the Store keeps a trial and a
-- plan per organization: its newest answer for each one. An expired or
-- revoked organization is read-only; delete_at is when its data goes.
CREATE TABLE shared_org_access (
    tenant_id          bigint      PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    plan               text        NOT NULL DEFAULT '',
    -- The plan's limits as the Store sends them (storeapi.Limits); NULL: none.
    limits             jsonb,
    -- Open text: the Store may add states.
    state              text        NOT NULL,
    reason             text        NOT NULL DEFAULT '',
    since              timestamptz,
    license_ends_at    timestamptz,
    access_ends_at     timestamptz,
    delete_at          timestamptz,
    -- The last trial email sent: '7_days', '2_days' or 'ended'; '' none.
    trial_notice       text        NOT NULL DEFAULT '',
    -- The last license email sent: '3_months', '2_months', '1_month' or
    -- '7_days'; '' none.
    license_notice     text        NOT NULL DEFAULT '',
    -- When the admins were told that delete_at is near.
    delete_warned_at   timestamptz,
    updated_at         timestamptz NOT NULL DEFAULT now()
);

-- The tick of the person who created an organization on a server we host and
-- share: they accepted the Store Terms for the whole organization. The Store
-- keeps which version of its Terms.
CREATE TABLE shared_org_terms (
    tenant_id    bigint      PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    accepted_by  bigint      REFERENCES users (id) ON DELETE SET NULL,
    accepted_at  timestamptz NOT NULL DEFAULT now()
);

-- The server's plan limits, as the Store sends them with its plan.
ALTER TABLE app_store_connection ADD COLUMN limits jsonb;

-- +goose Down
ALTER TABLE app_store_connection DROP COLUMN limits;
DROP TABLE shared_org_terms;
DROP TABLE shared_org_access;
