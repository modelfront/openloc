-- name: ListExtensions :many
SELECT * FROM extensions
WHERE tenant_id = $1 AND deleted_at IS NULL
ORDER BY name, ext_id;

-- name: GetExtension :one
SELECT * FROM extensions
WHERE tenant_id = $1 AND ext_id = $2 AND deleted_at IS NULL;

-- name: GetExtensionIcon :one
SELECT icon, version, store_signed FROM extensions
WHERE tenant_id = $1 AND ext_id = $2 AND deleted_at IS NULL;

-- name: UpsertExtension :one
-- Install, or replace the live extension with the same ext_id. A live
-- extension signed by a developer is replaced only by a zip signed with the
-- same key; otherwise no row is returned.
INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, created_by, icon, tier, developer_key, store_signed, store_signed_sha256, description)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $9, $15)
ON CONFLICT (tenant_id, ext_id) WHERE deleted_at IS NULL DO UPDATE
SET name = EXCLUDED.name, description = EXCLUDED.description, version = EXCLUDED.version, api_version = EXCLUDED.api_version,
    capabilities = EXCLUDED.capabilities, manifest = EXCLUDED.manifest,
    storage_key = EXCLUDED.storage_key, sha256 = EXCLUDED.sha256, icon = EXCLUDED.icon,
    tier = EXCLUDED.tier, developer_key = EXCLUDED.developer_key, store_signed = EXCLUDED.store_signed,
    store_signed_sha256 = EXCLUDED.store_signed_sha256,
    updated_at = now()
WHERE extensions.developer_key IS NULL OR extensions.developer_key = EXCLUDED.developer_key
RETURNING *;

-- name: UpdateExtensionDetails :one
-- The name, description and logo an owner or admin gives an integration
-- they uploaded. A NULL icon keeps the saved one. An integration the Store
-- signed is named by the Store's listing, so it is never changed here.
UPDATE extensions
SET name = @name, description = @description, icon = COALESCE(sqlc.narg(icon), icon), updated_at = now()
WHERE tenant_id = @tenant_id AND ext_id = @ext_id AND deleted_at IS NULL AND NOT store_signed
RETURNING *;

-- name: SaveCatalogListings :exec
-- Internal: the Store catalog is server-wide, so it renames every
-- organization's integration from the Store, and no other: one uploaded by
-- hand keeps the name its organization gave it. An empty name or summary
-- keeps the saved one.
UPDATE extensions e
SET name = COALESCE(NULLIF(c.name, ''), e.name), description = COALESCE(NULLIF(c.summary, ''), e.description)
FROM ROWS FROM (unnest(@ext_ids::text[]), unnest(@names::text[]), unnest(@summaries::text[])) AS c(ext_id, name, summary)
WHERE e.ext_id = c.ext_id AND e.store_signed AND e.deleted_at IS NULL
  AND (e.name, e.description) IS DISTINCT FROM (COALESCE(NULLIF(c.name, ''), e.name), COALESCE(NULLIF(c.summary, ''), e.description));

-- name: SaveServerCatalogListings :exec
-- Internal: pre-installed integrations are server-wide, not tenant data.
UPDATE server_extensions e
SET name = COALESCE(NULLIF(c.name, ''), e.name), description = COALESCE(NULLIF(c.summary, ''), e.description)
FROM ROWS FROM (unnest(@ext_ids::text[]), unnest(@names::text[]), unnest(@summaries::text[])) AS c(ext_id, name, summary)
WHERE e.ext_id = c.ext_id
  AND (e.name, e.description) IS DISTINCT FROM (COALESCE(NULLIF(c.name, ''), e.name), COALESCE(NULLIF(c.summary, ''), e.description));

-- name: RemoveExtension :one
-- Soft-deletes the extension and hard-deletes its vendor row in one
-- statement; the row's keys and endpoints cascade with it. Engine rows on
-- those keys keep their place with token_id set to NULL, so they read as
-- having no key. Returns the number of extensions removed.
WITH removed AS (
    UPDATE extensions SET deleted_at = now(), updated_at = now()
    WHERE extensions.tenant_id = $1 AND ext_id = $2 AND deleted_at IS NULL
    RETURNING extensions.tenant_id, ext_id
), vendor AS (
    DELETE FROM ai_vendors v
    USING removed r
    WHERE v.tenant_id = r.tenant_id AND v.provider = 'ext:' || r.ext_id
    RETURNING v.id
)
SELECT count(*) FROM removed;

-- name: GetExtensionPolicy :one
SELECT allowed_tiers FROM extension_policies WHERE tenant_id = $1;

-- name: UpsertExtensionPolicy :one
INSERT INTO extension_policies (tenant_id, allowed_tiers, updated_by)
VALUES ($1, $2, $3)
ON CONFLICT (tenant_id) DO UPDATE
SET allowed_tiers = EXCLUDED.allowed_tiers, updated_by = EXCLUDED.updated_by, updated_at = now()
RETURNING allowed_tiers;

-- name: GetServerExtension :one
-- Internal: pre-installed integrations are server-wide, not tenant data.
SELECT * FROM server_extensions WHERE ext_id = $1;

-- name: ListServerExtensions :many
-- Internal: pre-installed integrations are server-wide, not tenant data.
SELECT * FROM server_extensions ORDER BY ext_id;

-- name: InsertServerExtension :one
-- Internal: pre-installed integrations are server-wide, not tenant data.
-- Returns no row when another pod installed the id first.
INSERT INTO server_extensions (ext_id, name, version, api_version, capabilities, manifest, sha256, zip_sha256, storage_key, developer_key, developer_name, icon, description)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (ext_id) DO NOTHING
RETURNING *;

-- name: ReplaceServerExtension :one
-- Internal: pre-installed integrations are server-wide, not tenant data.
-- Replaces the row only while it still holds the zip the caller read, so of
-- two pods only one replaces it; the other gets no row and reads again.
UPDATE server_extensions
SET name = @name, version = @version, api_version = @api_version, capabilities = @capabilities,
    manifest = @manifest, sha256 = @sha256, zip_sha256 = @zip_sha256, storage_key = @storage_key,
    developer_key = @developer_key, developer_name = @developer_name, icon = @icon,
    description = @description, updated_at = now()
WHERE ext_id = @ext_id AND zip_sha256 = @old_zip_sha256
RETURNING *;

-- name: ListMTEnginesForCheck :many
-- Internal: `server integrations check` reads every organization's MT
-- engines, to count them per provider; it prints the organization and engine
-- ids of a failed call, no names.
SELECT e.id AS engine_id, e.tenant_id, e.engine_type, e.settings, e.api_key, e.api_url, e.token_id,
       t.api_key_encrypted AS token_key_encrypted,
       t.license_key_encrypted AS token_license_key_encrypted,
       c.base_url AS token_base_url
FROM mt_engines e
JOIN tenants tn ON tn.id = e.tenant_id AND tn.status <> 'deleting'
LEFT JOIN ai_vendor_tokens t ON t.id = e.token_id
LEFT JOIN ai_connections c ON c.id = t.connection_id
WHERE e.deleted_at IS NULL
ORDER BY e.tenant_id, e.id;

-- name: ListAIEngineRowsForCheck :many
-- Internal: `server integrations check` reads every organization's AI
-- engine rows, to count them per provider; it prints the organization and
-- engine ids of a failed call, no names. The provider is the one of the
-- row's key, else the row's own.
SELECT ae.id AS engine_id, ae.tenant_id, COALESCE(v.provider, r.provider, '')::text AS provider, r.token_id,
       t.api_key_encrypted AS token_key_encrypted,
       t.license_key_encrypted AS token_license_key_encrypted,
       c.base_url AS token_base_url
FROM ai_engine_rows r
JOIN ai_engines ae ON ae.id = r.engine_id AND ae.deleted_at IS NULL
JOIN tenants tn ON tn.id = ae.tenant_id AND tn.status <> 'deleting'
LEFT JOIN ai_vendor_tokens t ON t.id = r.token_id
LEFT JOIN ai_vendors v ON v.id = t.vendor_id
LEFT JOIN ai_connections c ON c.id = t.connection_id
ORDER BY ae.tenant_id, r.id;

-- name: ListExtensionsToMarkStoreSigned :many
-- Internal: every organization's live integrations whose Store mark was not
-- decided for the zip they hold, for MarkStoreSigned (at server start and
-- every hour).
SELECT id, ext_id, storage_key, sha256 FROM extensions
WHERE store_signed_sha256 IS DISTINCT FROM sha256 AND deleted_at IS NULL
ORDER BY id;

-- name: MarkExtensionStoreSigned :exec
-- Internal: the sha256 guard skips a row whose zip was replaced meanwhile.
UPDATE extensions SET store_signed = $3, store_signed_sha256 = sha256
WHERE id = $1 AND sha256 = $2 AND deleted_at IS NULL;
