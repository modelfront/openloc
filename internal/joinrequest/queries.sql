-- name: UpsertJoinRequest :one
-- Internal: a person asks to join an organization. A new request, or one
-- asked more than 24 hours ago, is (re)opened and returned; a request asked
-- less than 24 hours ago returns no row, so its admins hear of it only once.
INSERT INTO org_join_requests (tenant_id, user_id) VALUES (@tenant_id, @user_id)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET requested_at = now(), dismissed_at = NULL
WHERE org_join_requests.requested_at < now() - interval '24 hours'
RETURNING *;

-- name: GetJoinRequestForUser :one
-- Internal: the person's own request to join the organization of a domain,
-- dismissed or not: the person is never told of a dismiss.
SELECT r.requested_at FROM org_join_requests r
JOIN tenants t ON t.id = r.tenant_id
WHERE r.user_id = @user_id AND t.domain = @domain;

-- name: ListOpenJoinRequestsPage :many
-- One page of an organization's open requests, newest first: not dismissed,
-- from people who have no pending invite (a member's request is gone: joining
-- deletes it). q matches the email or the name as plain text. total counts
-- every match.
SELECT r.id, r.requested_at, u.id AS user_id, u.email, u.name, count(*) OVER () AS total
FROM org_join_requests r
JOIN users u ON u.id = r.user_id
WHERE r.tenant_id = @tenant_id AND r.dismissed_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM invites i
      WHERE i.tenant_id = r.tenant_id AND i.email = u.email AND i.accepted_at IS NULL
  )
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(u.email), lower(sqlc.narg('q')::text)) > 0
       OR strpos(lower(u.name), lower(sqlc.narg('q')::text)) > 0)
ORDER BY r.requested_at DESC, r.id DESC
LIMIT @lim OFFSET @off;

-- name: DismissJoinRequest :execrows
-- An owner or admin dismisses one open request of their organization.
UPDATE org_join_requests SET dismissed_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND dismissed_at IS NULL;

-- name: ListTenantAdminContacts :many
-- Internal: the organization's active owners and admins with an enabled
-- membership, with their addresses: who hears of a join request.
SELECT u.id, u.email FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id AND u.is_active = true AND m.role IN ('admin', 'owner')
  AND m.disabled_at IS NULL
ORDER BY u.id;
