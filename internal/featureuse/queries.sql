-- name: AddFeatureUses :exec
-- Internal: the feature-use buffer's flush, one row per (organization, UTC
-- day, feature), added to what the day holds. An organization deleted since
-- the call is skipped. A row is written only on a shared server (@shared) or
-- while its organization's setting is not off, so counts a pod buffered
-- against a stale setting never land after the switch went off.
INSERT INTO feature_use_daily (tenant_id, day, feature, uses)
SELECT u.tenant_id, u.day, u.feature, u.uses
FROM (
    SELECT unnest(@tenant_ids::bigint[]) AS tenant_id, unnest(@days::date[]) AS day,
           unnest(@features::text[]) AS feature, unnest(@uses::bigint[]) AS uses
) u
WHERE EXISTS (SELECT 1 FROM tenants t WHERE t.id = u.tenant_id)
  AND (@shared::boolean OR COALESCE((SELECT s.send FROM feature_use_settings s WHERE s.tenant_id = u.tenant_id), true))
ON CONFLICT (tenant_id, day, feature) DO UPDATE SET uses = feature_use_daily.uses + EXCLUDED.uses;

-- name: AddFeatureActiveUsers :exec
-- Internal: the feature-use buffer's flush, the people with a counted call
-- per organization and UTC day. An organization or person deleted since the
-- call is skipped. A row is written only on a shared server (@shared) or
-- while its organization's setting is not off, so counts a pod buffered
-- against a stale setting never land after the switch went off.
INSERT INTO feature_active_users (tenant_id, day, user_id)
SELECT u.tenant_id, u.day, u.user_id
FROM (
    SELECT unnest(@tenant_ids::bigint[]) AS tenant_id, unnest(@days::date[]) AS day,
           unnest(@user_ids::bigint[]) AS user_id
) u
WHERE EXISTS (SELECT 1 FROM tenants t WHERE t.id = u.tenant_id)
  AND EXISTS (SELECT 1 FROM users p WHERE p.id = u.user_id)
  AND (@shared::boolean OR COALESCE((SELECT s.send FROM feature_use_settings s WHERE s.tenant_id = u.tenant_id), true))
ON CONFLICT DO NOTHING;
