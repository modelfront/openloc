-- name: MarkOrgPeopleForErase :execrows
-- Internal: every organization delete, before anything is deleted: when it
-- is closed, and again when its delete starts. Lists the people of the
-- organization, its test organization and its vendor organizations who
-- belong to no other organization (the demo organization and organizations
-- being deleted aside, with the test and vendor organizations of one),
-- except the given addresses. Nobody unless the organization is marked
-- 'deleting'.
WITH orgs AS (
    SELECT t.id FROM tenants t
    WHERE (t.id = @tenant_id OR t.test_of = @tenant_id OR t.client_tenant_id = @tenant_id)
      AND EXISTS (SELECT 1 FROM tenants d WHERE d.id = @tenant_id AND d.status = 'deleting')
)
INSERT INTO tenant_delete_people (tenant_id, user_id)
SELECT DISTINCT @tenant_id::bigint, m.user_id
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id IN (SELECT id FROM orgs)
  AND lower(u.email) <> ALL(@keep_emails::text[])
  AND NOT EXISTS (
      SELECT 1 FROM memberships o JOIN tenants ot ON ot.id = o.tenant_id
      WHERE o.user_id = m.user_id AND ot.kind <> 'demo' AND NOT tenant_being_deleted(ot.id)
        AND ot.id NOT IN (SELECT id FROM orgs)
  )
ON CONFLICT DO NOTHING;

-- name: ListOrgPeopleToErase :many
-- Internal: tenantdelete's last step, after the organization's row is gone.
SELECT user_id FROM tenant_delete_people WHERE tenant_id = $1 ORDER BY user_id;

-- name: ListLeftOrgPeopleToErase :many
-- Internal: the tenant-delete sweep. Organizations whose row is gone while
-- people listed with them are not erased yet.
SELECT DISTINCT p.tenant_id FROM tenant_delete_people p
WHERE NOT EXISTS (SELECT 1 FROM tenants t WHERE t.id = p.tenant_id)
ORDER BY p.tenant_id;

-- name: ClearPersonToErase :exec
-- Internal: tenantdelete's last step, once a person is erased or kept.
DELETE FROM tenant_delete_people WHERE tenant_id = $1 AND user_id = $2;

-- name: LockPersonToErase :exec
-- Internal: tenantdelete's last step. Holds the person's row until the erase
-- commits, so a membership added meanwhile waits and is seen, never lost.
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: HasOrgMembership :one
-- Internal: whether a person belongs to an organization other than the demo
-- one and those being deleted (with the test and vendor organizations of
-- one), so their account must stay.
SELECT EXISTS (
    SELECT 1 FROM memberships m JOIN tenants t ON t.id = m.tenant_id
    WHERE m.user_id = $1 AND t.kind <> 'demo' AND NOT tenant_being_deleted(t.id)
)::bool;

-- name: IsInOrgBeingDeleted :one
-- Internal: whether a person still belongs to an organization being deleted
-- (or to the test or vendor organization of one). Their erase waits for it,
-- so its work no longer holds their row.
SELECT EXISTS (
    SELECT 1 FROM memberships m
    WHERE m.user_id = $1 AND tenant_being_deleted(m.tenant_id)
)::bool;

-- name: DeleteUserRow :exec
-- Internal: erase a person. Their own rows go by cascade; rows that stay
-- (authorship) lose the link.
DELETE FROM users WHERE id = $1;

-- name: StubErasedUser :exec
-- Internal: erase a person whose old work in another organization still
-- points at their row. Every personal column is cleared and sign-in is
-- impossible; the row is left only for that work.
UPDATE users SET
    email = 'deleted-' || id || '@deleted.invalid',
    name = 'Deleted user',
    password_hash = '',
    is_active = false,
    deactivated_at = now(),
    last_tenant_id = NULL,
    date_format = NULL,
    time_format = NULL,
    time_zone = NULL,
    password_changed_at = now(),
    email_changed_at = NULL,
    totp_secret_encrypted = NULL,
    totp_pending_secret_encrypted = NULL,
    totp_enabled_at = NULL,
    totp_last_step = 0,
    totp_failed_attempts = 0,
    totp_locked_until = NULL
WHERE id = $1;
