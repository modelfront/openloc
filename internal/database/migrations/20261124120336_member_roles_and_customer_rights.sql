-- +goose Up
-- A member has one main role (memberships.role). An owner, admin or project
-- manager who also translates holds linguist as an extra role: it shows their
-- languages, steps and domains, and nothing else depends on it.
ALTER TABLE memberships ADD COLUMN extra_roles text[] NOT NULL DEFAULT '{}'
    CHECK (extra_roles <@ ARRAY['linguist']::text[]);

-- Whether a customer may use portal workflows with a human step. NULL follows
-- the org's domain setting (tenants.domain_portal_human).
ALTER TABLE memberships ADD COLUMN portal_human boolean;

-- How the person joined: by an invitation or through the org's email domain.
-- NULL for a membership made before this column, where nobody recorded it.
ALTER TABLE memberships ADD COLUMN joined_via text CHECK (joined_via IN ('invite', 'domain'));

-- What everyone who joins through the org's email domain may do in the portal:
-- false is workflows without a human step only.
ALTER TABLE tenants ADD COLUMN domain_portal_human boolean NOT NULL DEFAULT false;

-- Best guess for the customers already there: on the org's domain, and no
-- accepted invitation for their address.
UPDATE memberships m
SET joined_via = 'domain'
FROM users u, tenants t
WHERE u.id = m.user_id
  AND t.id = m.tenant_id
  AND m.role = 'requester'
  AND t.domain IS NOT NULL
  AND lower(split_part(u.email, '@', 2)) = lower(t.domain)
  AND NOT EXISTS (
      SELECT 1 FROM invites i
      WHERE i.tenant_id = m.tenant_id AND lower(i.email) = lower(u.email) AND i.accepted_at IS NOT NULL
  );

-- +goose Down
ALTER TABLE tenants DROP COLUMN domain_portal_human;
ALTER TABLE memberships DROP COLUMN joined_via;
ALTER TABLE memberships DROP COLUMN portal_human;
ALTER TABLE memberships DROP COLUMN extra_roles;
