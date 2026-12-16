-- ── AI vendors (OpenAI / Claude / extensions) ──

-- name: ListAIVendors :many
SELECT id, tenant_id, provider, created_at, updated_at
FROM ai_vendors
WHERE tenant_id = $1
ORDER BY provider;

-- name: GetAIVendor :one
SELECT * FROM ai_vendors
WHERE tenant_id = $1 AND provider = $2;

-- name: UpsertAIVendor :one
-- Ensure a vendor row exists for (tenant, provider); returns it. Creating a
-- token calls this first so the vendor is present.
INSERT INTO ai_vendors (tenant_id, provider)
VALUES ($1, $2)
ON CONFLICT (tenant_id, provider) DO UPDATE SET updated_at = now()
RETURNING *;

-- name: DeleteAIVendor :exec
DELETE FROM ai_vendors WHERE tenant_id = $1 AND provider = $2;

-- ── Vendor tokens (many API keys per vendor) ──

-- name: ListVendorTokens :many
-- All tokens for a tenant's vendors, excluding the ciphertext (never surfaced).
-- key_last4 is a non-secret hint: the last 4 characters of the key.
SELECT t.id, t.vendor_id, t.connection_id, v.provider, t.name, c.base_url, t.key_last4, t.purpose,
       (t.license_key_encrypted IS NOT NULL)::bool AS has_license_key, t.created_at, t.updated_at,
       t.rejected_at, t.rejected_reason
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
JOIN ai_connections c ON c.id = t.connection_id
WHERE v.tenant_id = $1
ORDER BY v.provider, t.created_at, t.id;

-- name: GetVendorToken :one
-- Full token row incl. ciphertext + its vendor's provider + tenant (internal /
-- runtime use). Tenant-scoped via the vendor join.
-- base_url comes from the token's CONNECTION; the column
-- name is kept so runtime callers reading BaseUrl needed no change.
SELECT t.id, t.vendor_id, t.name, t.api_key_encrypted, t.created_at, t.updated_at, t.key_last4, t.connection_id, t.license_key_encrypted, t.purpose, t.rejected_at, t.rejected_reason, v.provider AS provider, v.tenant_id AS tenant_id, c.base_url AS base_url
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
JOIN ai_connections c ON c.id = t.connection_id
WHERE t.id = $1 AND v.tenant_id = $2;

-- name: GetEngineVendorToken :one
-- GetVendorToken for engines: an assistant key never runs an engine, so it
-- reads as no key here.
SELECT t.id, t.vendor_id, t.name, t.api_key_encrypted, t.created_at, t.updated_at, t.key_last4, t.connection_id, t.license_key_encrypted, t.purpose, t.rejected_at, t.rejected_reason, v.provider AS provider, v.tenant_id AS tenant_id, c.base_url AS base_url
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
JOIN ai_connections c ON c.id = t.connection_id
WHERE t.id = $1 AND v.tenant_id = $2 AND t.purpose = 'engine';

-- name: GetFirstVendorToken :one
-- Oldest engine key for a (tenant, provider) vendor — used by seed and demo
-- data. Includes ciphertext.
SELECT t.id, t.vendor_id, t.name, t.api_key_encrypted, t.created_at, t.updated_at, t.key_last4, t.connection_id, t.license_key_encrypted, t.purpose, t.rejected_at, t.rejected_reason, c.base_url AS base_url
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
JOIN ai_connections c ON c.id = t.connection_id
WHERE v.tenant_id = $1 AND v.provider = $2 AND t.purpose = 'engine'
ORDER BY t.created_at, t.id
LIMIT 1;

-- name: CreateVendorToken :one
INSERT INTO ai_vendor_tokens (vendor_id, name, api_key_encrypted, connection_id, key_last4, license_key_encrypted, purpose)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, vendor_id, name, api_key_encrypted, created_at, updated_at, key_last4, connection_id, license_key_encrypted, purpose, rejected_at, rejected_reason;

-- name: UpdateVendorToken :one
-- license_key_encrypted is written as given: the handler passes the stored
-- value to keep it and NULL to clear it. key_checked is true when the handler
-- checked the key live just now or moved it to another connection: a
-- rejection recorded earlier no longer holds. A rename alone keeps it.
UPDATE ai_vendor_tokens
SET name = @name, api_key_encrypted = @api_key_encrypted, connection_id = @connection_id, key_last4 = @key_last4,
    license_key_encrypted = @license_key_encrypted, updated_at = now(),
    rejected_at     = CASE WHEN @key_checked::bool THEN NULL ELSE rejected_at END,
    rejected_reason = CASE WHEN @key_checked::bool THEN '' ELSE rejected_reason END
WHERE id = @id AND vendor_id = @vendor_id
RETURNING id, vendor_id, name, api_key_encrypted, created_at, updated_at, key_last4, connection_id, license_key_encrypted, purpose, rejected_at, rejected_reason;

-- name: MarkVendorTokenRejected :exec
-- The provider refused this key. api_key_encrypted is the key the call was
-- made with: a key replaced while the call ran is left alone.
UPDATE ai_vendor_tokens t
SET rejected_at = now(), rejected_reason = @reason
FROM ai_vendors v
WHERE v.id = t.vendor_id AND t.id = @id AND v.tenant_id = @tenant_id
  AND t.api_key_encrypted = @api_key_encrypted;

-- name: ClearVendorTokenRejected :exec
-- The provider accepted this key. Writes only when a rejection is recorded,
-- so a passing call costs one indexed read.
UPDATE ai_vendor_tokens t
SET rejected_at = NULL, rejected_reason = ''
FROM ai_vendors v
WHERE v.id = t.vendor_id AND t.id = @id AND v.tenant_id = @tenant_id
  AND t.api_key_encrypted = @api_key_encrypted AND t.rejected_at IS NOT NULL;

-- name: ClearConnectionTokensRejected :exec
-- The connection's endpoint changed, so what its keys' last calls said no
-- longer holds.
UPDATE ai_vendor_tokens t
SET rejected_at = NULL, rejected_reason = ''
FROM ai_vendors v
WHERE v.id = t.vendor_id AND t.connection_id = @connection_id AND v.tenant_id = @tenant_id
  AND t.rejected_at IS NOT NULL;

-- name: DeleteVendorToken :exec
DELETE FROM ai_vendor_tokens WHERE id = $1 AND vendor_id = $2;

-- ── AI connections (vendor + endpoint; tokens attach to one) ──

-- name: ListAIConnections :many
-- Every connection for a tenant, with its vendor and a live token count so the
-- UI can show "configured but no key yet" without a second round trip.
SELECT c.id, c.vendor_id, v.provider, c.name, c.base_url, c.created_at, c.updated_at,
       (SELECT count(*)::int FROM ai_vendor_tokens t WHERE t.connection_id = c.id) AS token_count
FROM ai_connections c
JOIN ai_vendors v ON v.id = c.vendor_id
WHERE v.tenant_id = $1
ORDER BY v.provider, c.created_at, c.id;

-- name: GetAIConnection :one
SELECT c.*, v.provider AS provider, v.tenant_id AS tenant_id
FROM ai_connections c
JOIN ai_vendors v ON v.id = c.vendor_id
WHERE c.id = $1 AND v.tenant_id = $2;

-- name: CreateAIConnection :one
INSERT INTO ai_connections (vendor_id, name, base_url)
VALUES ($1, $2, $3)
RETURNING *;

-- name: UpdateAIConnection :one
UPDATE ai_connections
SET name = $3, base_url = $4, updated_at = now()
WHERE id = $1 AND vendor_id = $2
RETURNING *;

-- name: DeleteAIConnection :exec
DELETE FROM ai_connections WHERE id = $1 AND vendor_id = $2;

-- name: CountTokensForConnection :one
-- Delete guard: tokens FK to the connection ON DELETE RESTRICT, so a clean 409
-- beats an opaque 500.
SELECT count(*)::int AS count FROM ai_vendor_tokens WHERE connection_id = $1;

-- name: GetChatVendorToken :one
-- The key the assistant (the built-in chat) uses for a vendor: its oldest
-- assistant key. Engine keys never serve the assistant.
SELECT t.id, t.vendor_id, t.name, t.api_key_encrypted, t.created_at, t.updated_at, t.key_last4, t.connection_id, t.license_key_encrypted, t.purpose, t.rejected_at, t.rejected_reason, c.base_url AS base_url
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
JOIN ai_connections c ON c.id = t.connection_id
WHERE v.tenant_id = $1 AND v.provider = $2 AND t.purpose = 'assistant'
ORDER BY t.created_at, t.id
LIMIT 1;

-- name: ListVendorTokenKeys :many
-- Internal: includes ciphertext. Every key for one (tenant, provider): engine
-- keys first, then assistant keys, oldest first. The model catalog, shared by
-- engines and the assistant, tries them in that order and stops at the first
-- that answers, so one dead key can't hide a vendor the tenant can reach.
SELECT t.id, t.api_key_encrypted, c.base_url
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
JOIN ai_connections c ON c.id = t.connection_id
WHERE v.tenant_id = $1 AND v.provider = $2
ORDER BY t.purpose = 'assistant', t.created_at, t.id;

-- ── Azure deployments (per connection) ──

-- name: ListAIDeployments :many
-- Every deployment on a tenant's connections, in the order the admin listed
-- them.
SELECT d.connection_id, d.name, d.base_model
FROM ai_deployments d
JOIN ai_connections c ON c.id = d.connection_id
JOIN ai_vendors v ON v.id = c.vendor_id
WHERE v.tenant_id = $1
ORDER BY d.connection_id, d.sort_order, d.id;

-- name: GetAIDeployment :one
-- One deployment by name on one connection, tenant-scoped through the vendor.
SELECT d.name, d.base_model
FROM ai_deployments d
JOIN ai_connections c ON c.id = d.connection_id
JOIN ai_vendors v ON v.id = c.vendor_id
WHERE d.connection_id = @connection_id AND d.name = @name AND v.tenant_id = @tenant_id;

-- name: DeleteAIDeploymentsForConnection :exec
-- Internal: the connection is tenant-checked by the caller. Deployments are
-- replaced as a set inside the connection's save transaction.
DELETE FROM ai_deployments WHERE connection_id = $1;

-- name: InsertAIDeployment :exec
-- Internal: the connection is tenant-checked by the caller.
INSERT INTO ai_deployments (connection_id, name, base_model, sort_order)
VALUES ($1, $2, $3, $4);

-- name: ListDeploymentsInUse :many
-- Deployment names on a connection that a live AI engine row runs through one
-- of the connection's keys. A deployment in this list cannot be removed.
SELECT DISTINCT r.model
FROM ai_engine_rows r
JOIN ai_engines e ON e.id = r.engine_id
JOIN ai_vendor_tokens t ON t.id = r.token_id
JOIN ai_vendors v ON v.id = t.vendor_id
WHERE t.connection_id = @connection_id AND v.tenant_id = @tenant_id
  AND e.deleted_at IS NULL;

-- name: ListEngineModelsForToken :many
-- The models live AI engine rows run on one key. Moving an Azure key to
-- another connection must keep every one of them listed there.
SELECT DISTINCT r.model
FROM ai_engine_rows r
JOIN ai_engines e ON e.id = r.engine_id
WHERE r.token_id = @token_id AND e.tenant_id = @tenant_id AND e.deleted_at IS NULL;
