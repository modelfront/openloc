-- name: GetTrackerActor :one
-- The org and the member an issue call acts for, as the tracker stores them:
-- a live member only, with the membership's role.
SELECT t.name AS org_name, u.name AS user_name, u.email AS user_email, m.role
FROM memberships m
JOIN tenants t ON t.id = m.tenant_id
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id AND m.disabled_at IS NULL;

-- name: GetTrackerClientState :one
-- Internal: the server's one row; no row reads as the defaults.
SELECT events_after, refused_key_sha256, refused_code, refused_at
FROM tracker_client_state WHERE id;

-- name: SetTrackerRefusal :exec
-- Internal: the tracker refused the instance key with this hash.
INSERT INTO tracker_client_state (id, refused_key_sha256, refused_code, refused_at, updated_at)
VALUES (true, @key_sha256, @code, now(), now())
ON CONFLICT (id) DO UPDATE SET refused_key_sha256 = EXCLUDED.refused_key_sha256,
    refused_code = EXCLUDED.refused_code, refused_at = EXCLUDED.refused_at, updated_at = now();

-- name: ClearTrackerRefusal :exec
-- Internal: a call with the key succeeded.
UPDATE tracker_client_state SET refused_key_sha256 = NULL, refused_code = NULL, refused_at = NULL, updated_at = now()
WHERE id AND refused_key_sha256 IS NOT NULL;

-- name: SetTrackerEventsAfter :exec
-- Internal: the last event id read. Never moves back.
INSERT INTO tracker_client_state (id, events_after, updated_at) VALUES (true, @events_after, now())
ON CONFLICT (id) DO UPDATE SET events_after = GREATEST(tracker_client_state.events_after, EXCLUDED.events_after),
    updated_at = now();

-- name: TrackerEventTold :one
-- Internal: whether users were told of an event already.
SELECT EXISTS (SELECT 1 FROM tracker_event_receipts WHERE event_id = @event_id) AS told;

-- name: RecordTrackerEvent :exec
-- Internal: users were told of an event.
INSERT INTO tracker_event_receipts (event_id) VALUES (@event_id) ON CONFLICT (event_id) DO NOTHING;

-- name: PruneTrackerEventReceipts :exec
-- Internal: receipts older than the tracker keeps a read event.
DELETE FROM tracker_event_receipts WHERE received_at < now() - interval '30 days';

-- name: GetTrackerEventTenant :one
-- Internal: an event's org, when it still exists here.
SELECT id FROM tenants WHERE id = @tenant_id;

-- name: TrackerMemberIsLive :one
-- Whether an event's reporter is still a live member of the event's org.
SELECT EXISTS (
    SELECT 1 FROM memberships WHERE tenant_id = @tenant_id AND user_id = @user_id AND disabled_at IS NULL
) AS live;

-- name: ListTrackerTenantManagerIDs :many
-- The org's owners, admins and project managers: the bell of a resolved issue.
SELECT user_id FROM memberships
WHERE tenant_id = @tenant_id AND role IN ('owner', 'admin', 'project_manager') AND disabled_at IS NULL
ORDER BY user_id;

-- name: CollapseTrackerOutbox :exec
-- Internal: member changes of a deleted org need no call. Org ids are never
-- reused, and an org delete's own member deletes may be written after it.
DELETE FROM tracker_outbox m
WHERE m.kind <> 'org_deleted' AND EXISTS (
    SELECT 1 FROM tracker_outbox o WHERE o.kind = 'org_deleted' AND o.tenant_id = m.tenant_id);

-- name: ListTrackerOutbox :many
-- Internal: the oldest changes still to send. A removal or an org delete the
-- tracker refused @parked_after times is parked: skipped until someone resets
-- its attempts.
SELECT id, kind, tenant_id, user_id, role, attempts FROM tracker_outbox
WHERE kind = 'member_role' OR attempts < @parked_after::int
ORDER BY id LIMIT @max_rows;

-- name: CountTrackerOutboxParked :one
-- Internal: the parked removals and org deletes, for the metrics.
SELECT count(*) FROM tracker_outbox WHERE kind <> 'member_role' AND attempts >= @parked_after::int;

-- name: DeleteTrackerOutbox :exec
-- Internal: the change reached the tracker, or never can.
DELETE FROM tracker_outbox WHERE id = @id;

-- name: BumpTrackerOutboxAttempts :one
-- Internal: the tracker did not take the change; it is tried again next time.
UPDATE tracker_outbox SET attempts = attempts + 1 WHERE id = @id RETURNING attempts;

-- name: PruneTrackerOutbox :exec
-- Internal: role changes a server without tracker access never sent, past the
-- life of an instance key: the actor of the next call carries the role. A
-- removal or an org delete is never pruned: only it makes the tracker forget.
DELETE FROM tracker_outbox WHERE kind = 'member_role' AND created_at < now() - interval '30 days';

-- name: DeleteTrackerOutboxRoles :exec
-- Internal: a server that names no tracker sends no role change; its
-- removals and org deletes wait for one, since only they make it forget.
DELETE FROM tracker_outbox WHERE kind = 'member_role';
