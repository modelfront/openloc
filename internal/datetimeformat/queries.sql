-- name: GetDateTimeFormat :one
-- The organization's default and the person's own choice (NULL = follow the
-- organization). Scoped by the caller's tenant and user, both from the
-- session; an operator or a demo visitor has no membership, so none is joined.
SELECT t.date_format AS org_date_format,
       t.time_format AS org_time_format,
       t.time_zone AS org_time_zone,
       u.date_format AS user_date_format,
       u.time_format AS user_time_format,
       u.time_zone AS user_time_zone
FROM tenants t
LEFT JOIN users u ON u.id = @user_id
WHERE t.id = @tenant_id;

-- name: UpdateTenantDateTimeFormat :exec
-- A NULL time zone keeps the stored one.
UPDATE tenants
SET date_format = @date_format,
    time_format = @time_format,
    time_zone = COALESCE(sqlc.narg('time_zone'), time_zone)
WHERE id = @tenant_id;

-- name: UpdateUserDateTimeFormat :exec
-- NULL follows the organization the person is in. The time zone changes only
-- when set_time_zone is true; then NULL follows the organization too.
UPDATE users
SET date_format = sqlc.narg('date_format'),
    time_format = sqlc.narg('time_format'),
    time_zone = CASE WHEN @set_time_zone::boolean THEN sqlc.narg('time_zone') ELSE time_zone END
WHERE id = @user_id;
