-- name: ListReportFeatureUses :many
-- Internal: the Store report while the server counts feature use — how
-- often each organization used each feature on @day, and its
-- successful MCP tool calls that are a use (feature_use) in
-- [day_start, day_end) as @mcp_feature. Counts only.
SELECT f.tenant_id, f.feature, f.uses
FROM feature_use_daily f
WHERE f.day = @day::date
UNION ALL
SELECT tn.id AS tenant_id, @mcp_feature::text AS feature, c.uses
FROM tenants tn
CROSS JOIN LATERAL (
    SELECT count(*)::bigint AS uses
    FROM mcp_tool_calls m
    WHERE m.tenant_id = tn.id AND m.outcome = 'ok' AND m.feature_use
      AND m.created_at >= @day_start::timestamptz AND m.created_at < @day_end::timestamptz
) c
WHERE tn.kind = 'customer' AND c.uses > 0;

-- name: ListReportActiveUsers :many
-- Internal: the Store report while the server counts feature use — per
-- organization, the number of different people with a counted call on @day
-- or a successful MCP tool call in [day_start, day_end). Never who they are.
SELECT a.tenant_id, count(*)::bigint AS users
FROM (
    SELECT u.tenant_id, u.user_id
    FROM feature_active_users u
    WHERE u.day = @day::date
    UNION
    SELECT tn.id, m.user_id
    FROM tenants tn
    JOIN mcp_tool_calls m ON m.tenant_id = tn.id AND m.outcome = 'ok' AND m.user_id IS NOT NULL
     AND m.created_at >= @day_start::timestamptz AND m.created_at < @day_end::timestamptz
    WHERE tn.kind = 'customer'
) a
GROUP BY a.tenant_id;

-- name: ListReportSteps :many
-- Internal: the Store report while the server counts feature use — per
-- organization, whether it sends its feature use (no setting is on), when it
-- made its first project, its first file, its first confirmed segment, its
-- first key of a language model provider (@providers) and its first invite,
-- and how many segments it confirmed, keys it added and invites it sent, in
-- total and on @day. Deleted projects count, so a delete keeps the date. The
-- counts come from app_store_usage_daily, so they start on the day the server
-- began recording them; a key or invite removed after the day it was
-- recorded still counts. The first confirmed
-- day is the first day with a confirmed segment, or before that column, with
-- new human words.
SELECT tn.id AS tenant_id,
       COALESCE(fs.send, true)::boolean AS send,
       pr.first_at AS first_project_at,
       fi.first_at AS first_file_at,
       us.first_confirmed_day,
       ak.first_at AS first_ai_key_at,
       inv.first_at AS first_invite_at,
       COALESCE(us.confirmed, 0)::bigint AS confirmed_total,
       COALESCE(us.confirmed_day, 0)::bigint AS confirmed_day,
       COALESCE(us.keys, 0)::bigint AS ai_keys_total,
       COALESCE(us.keys_day, 0)::bigint AS ai_keys_day,
       COALESCE(us.invites, 0)::bigint AS invites_total,
       COALESCE(us.invites_day, 0)::bigint AS invites_day
FROM tenants tn
LEFT JOIN feature_use_settings fs ON fs.tenant_id = tn.id
LEFT JOIN (
    SELECT p.tenant_id, min(p.created_at)::timestamptz AS first_at
    FROM projects p
    GROUP BY p.tenant_id
) pr ON pr.tenant_id = tn.id
LEFT JOIN (
    SELECT p.tenant_id, min(f.created_at)::timestamptz AS first_at
    FROM files f JOIN projects p ON p.id = f.project_id
    GROUP BY p.tenant_id
) fi ON fi.tenant_id = tn.id
LEFT JOIN (
    SELECT d.tenant_id,
           LEAST(min(d.day) FILTER (WHERE d.segments_confirmed > 0),
                 min(d.day) FILTER (WHERE d.new_human_words > 0))::date AS first_confirmed_day,
           sum(d.segments_confirmed) AS confirmed,
           sum(d.segments_confirmed) FILTER (WHERE d.day = @day::date) AS confirmed_day,
           sum(d.ai_keys_added) AS keys,
           sum(d.ai_keys_added) FILTER (WHERE d.day = @day::date) AS keys_day,
           sum(d.invites_sent) AS invites,
           sum(d.invites_sent) FILTER (WHERE d.day = @day::date) AS invites_day
    FROM app_store_usage_daily d
    GROUP BY d.tenant_id
) us ON us.tenant_id = tn.id
LEFT JOIN (
    SELECT v.tenant_id, min(t.created_at)::timestamptz AS first_at
    FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
    WHERE v.provider = ANY(@providers::text[])
    GROUP BY v.tenant_id
) ak ON ak.tenant_id = tn.id
LEFT JOIN (
    SELECT i.tenant_id, min(i.created_at)::timestamptz AS first_at
    FROM invites i
    GROUP BY i.tenant_id
) inv ON inv.tenant_id = tn.id
WHERE tn.kind = 'customer' AND tn.status = 'approved';

-- name: DeleteActiveUsersBefore :exec
-- Internal: the active people of the days before @day, which no report
-- reads again.
DELETE FROM feature_active_users WHERE day < @day::date;

-- name: GetFeatureUseSetting :one
-- Whether the organization sends its feature use; no row is on.
SELECT COALESCE((SELECT s.send FROM feature_use_settings s WHERE s.tenant_id = @tenant_id), true)::boolean AS send;

-- name: SetFeatureUseSetting :exec
-- Only a real change writes: an on with no row stays no row, and the same
-- value saved again keeps changed_at, so the day's steps still count.
INSERT INTO feature_use_settings (tenant_id, send, changed_at)
SELECT @tenant_id, @send::boolean, now()
WHERE NOT @send::boolean OR EXISTS (SELECT 1 FROM feature_use_settings s WHERE s.tenant_id = @tenant_id)
ON CONFLICT (tenant_id) DO UPDATE SET send = EXCLUDED.send, changed_at = EXCLUDED.changed_at
WHERE feature_use_settings.send IS DISTINCT FROM EXCLUDED.send;

-- name: ForgetTenantFeatureUse :exec
-- The organization's counted feature use and active people, and its recorded
-- step counts, when it stops sending them.
WITH active AS (
    DELETE FROM feature_active_users u WHERE u.tenant_id = @tenant_id::bigint
), steps AS (
    UPDATE app_store_usage_daily a SET segments_confirmed = 0, ai_keys_added = 0, invites_sent = 0
    WHERE a.tenant_id = @tenant_id::bigint
      AND (a.segments_confirmed <> 0 OR a.ai_keys_added <> 0 OR a.invites_sent <> 0)
)
DELETE FROM feature_use_daily f WHERE f.tenant_id = @tenant_id::bigint;

-- name: DeleteOffFeatureUse :exec
-- Internal: the counted feature use and active people of every organization
-- whose setting is off, for the daily cleanup.
WITH off AS (
    SELECT s.tenant_id FROM feature_use_settings s WHERE NOT s.send
), active AS (
    DELETE FROM feature_active_users u USING off WHERE u.tenant_id = off.tenant_id
)
DELETE FROM feature_use_daily f USING off WHERE f.tenant_id = off.tenant_id;
