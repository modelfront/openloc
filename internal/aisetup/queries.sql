-- The AI translation setup the server makes for an organization: the template
-- a first project starts from, and the two AI engines it runs.

-- name: GetAISetupTemplate :one
-- The organization's "AI translation" template, and the state of the engines
-- the setup made. stuck_row_ids: engine rows that are not on the trial AI
-- credit and cannot run, because their key was deleted, its vendor rejected
-- it, or it is an Azure key whose connection lists no deployment. on_credit:
-- one runs on the credit.
SELECT sqlc.embed(t),
       ARRAY(SELECT r.id FROM ai_engine_rows r
             LEFT JOIN ai_vendor_tokens k ON k.id = r.token_id
             LEFT JOIN ai_vendors v ON v.id = k.vendor_id
             WHERE r.engine_id IN (o.ai_mt_engine_id, o.ai_review_engine_id)
               AND r.system_prompt_id IS NOT NULL AND r.provider IS DISTINCT FROM 'trial-ai-credit'
               AND (k.id IS NULL OR k.rejected_at IS NOT NULL
                    OR (v.provider = 'azure' AND NOT EXISTS (SELECT 1 FROM ai_deployments d WHERE d.connection_id = k.connection_id))))::bigint[] AS stuck_row_ids,
       EXISTS (SELECT 1 FROM ai_engine_rows r
               WHERE r.engine_id IN (o.ai_mt_engine_id, o.ai_review_engine_id)
                 AND r.provider = 'trial-ai-credit')::bool AS on_credit
FROM get_started_org o
JOIN templates t ON t.id = o.ai_template_id AND t.tenant_id = o.tenant_id
WHERE o.tenant_id = @tenant_id;

-- name: LockAISetup :exec
-- The organization's setup row, made when missing and locked, so two requests
-- at once make one setup.
INSERT INTO get_started_org (tenant_id) VALUES (@tenant_id)
ON CONFLICT (tenant_id) DO UPDATE SET tenant_id = EXCLUDED.tenant_id;

-- name: MarkAISetupOwed :exec
-- The organization's setup is still to be made; Sweep makes it.
INSERT INTO get_started_org (tenant_id, ai_setup_owed_at) VALUES (@tenant_id, now())
ON CONFLICT (tenant_id) DO UPDATE SET ai_setup_owed_at = COALESCE(get_started_org.ai_setup_owed_at, EXCLUDED.ai_setup_owed_at);

-- name: ClearAISetupOwed :exec
UPDATE get_started_org SET ai_setup_owed_at = NULL WHERE tenant_id = @tenant_id AND ai_setup_owed_at IS NOT NULL;

-- name: ListTenantsOwedAISetup :many
-- Internal: the organizations whose setup is still to be made.
SELECT tenant_id FROM get_started_org WHERE ai_setup_owed_at IS NOT NULL ORDER BY tenant_id;

-- name: SetAISetup :exec
UPDATE get_started_org
SET ai_template_id = @template_id::bigint,
    ai_mt_engine_id = @mt_engine_id::bigint,
    ai_review_engine_id = sqlc.narg(review_engine_id)::bigint
WHERE tenant_id = @tenant_id;

-- name: ListTranslationKeys :many
-- The organization's engine keys an AI engine can translate with: of a
-- language model vendor, or of its own language model integration. Oldest
-- first. rejected: its vendor refused it. ready: it can run; an Azure key's
-- models are the deployments its connection lists.
SELECT t.id, t.connection_id, v.provider,
       (t.rejected_at IS NOT NULL)::bool AS rejected,
       (t.rejected_at IS NULL AND (v.provider <> 'azure'
        OR EXISTS (SELECT 1 FROM ai_deployments d WHERE d.connection_id = t.connection_id)))::bool AS ready
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
WHERE v.tenant_id = @tenant_id AND t.purpose = 'engine'
  AND (v.provider = ANY(@llm_providers::text[])
       OR EXISTS (SELECT 1 FROM extensions e
                  WHERE e.tenant_id = v.tenant_id AND e.deleted_at IS NULL
                    AND 'ext:' || e.ext_id = v.provider AND 'ai_engine' = ANY(e.capabilities)))
ORDER BY t.created_at, t.id;

-- name: ListTenantsWithWaitingEngines :many
-- Internal: the organizations with engines on the trial AI credit and a key
-- that can take them over (ready, in ListTranslationKeys); with tenant_id,
-- only that one.
SELECT DISTINCT e.tenant_id
FROM ai_engine_rows r
JOIN ai_engines e ON e.id = r.engine_id AND e.deleted_at IS NULL
WHERE r.token_id IS NULL AND r.system_prompt_id IS NOT NULL AND r.provider = 'trial-ai-credit'
  AND (sqlc.narg('tenant_id')::bigint IS NULL OR e.tenant_id = sqlc.narg('tenant_id')::bigint)
  AND EXISTS (SELECT 1 FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
              WHERE v.tenant_id = e.tenant_id AND t.purpose = 'engine' AND t.rejected_at IS NULL
                AND (v.provider <> 'azure' OR EXISTS (SELECT 1 FROM ai_deployments d WHERE d.connection_id = t.connection_id))
                AND (v.provider = ANY(@llm_providers::text[])
                     OR EXISTS (SELECT 1 FROM extensions x
                                WHERE x.tenant_id = v.tenant_id AND x.deleted_at IS NULL
                                  AND 'ext:' || x.ext_id = v.provider AND 'ai_engine' = ANY(x.capabilities))))
ORDER BY e.tenant_id;

-- name: RunAISetupEnginesOn :execrows
-- Points the organization's engines that run on the trial AI credit, and the
-- rows in @stuck_row_ids, at what @provider names: a key and its model, or the
-- credit, which has no key.
UPDATE ai_engine_rows r
SET token_id = sqlc.narg('token_id')::bigint, model = @model::text,
    provider = @provider::text, settings = '{}'::jsonb
FROM ai_engines e
WHERE r.engine_id = e.id AND e.tenant_id = @tenant_id AND e.deleted_at IS NULL
  AND r.system_prompt_id IS NOT NULL
  AND ((r.token_id IS NULL AND r.provider = 'trial-ai-credit') OR r.id = ANY(@stuck_row_ids::bigint[]));
