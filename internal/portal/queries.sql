-- Customer portal. Every query is tenant-scoped; the "my" queries also scope
-- by the caller's user id.

-- name: ListPortalOrgSetups :many
-- The org's published setups with their template's name, languages and MT
-- router, and what its workflow is made of: how many steps, whether one is
-- Pre-translation, whether one needs a person (any type but 'ai' and
-- 'pretranslate', as stepdef.IsAutomated), and whether one runs on its own.
SELECT s.template_id, s.label, s.is_default, s.position,
       t.name AS template_name, t.source_language, t.target_languages,
       sp.mt_router_id, r.name AS mt_router_name,
       (SELECT count(*) FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id)::int AS step_count,
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id AND ws.step_type = 'pretranslate')::bool AS has_pretranslate,
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id AND ws.step_type NOT IN ('ai', 'pretranslate'))::bool AS has_human,
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id AND ws.step_type IN ('ai', 'pretranslate'))::bool AS has_automated
FROM portal_org_setups s
JOIN templates t ON t.id = s.template_id AND t.tenant_id = s.tenant_id
JOIN settings_profiles sp ON sp.id = t.settings_profile_id
LEFT JOIN mt_routers r ON r.id = sp.mt_router_id AND r.deleted_at IS NULL
WHERE s.tenant_id = @tenant_id
ORDER BY s.position, lower(s.label), s.template_id;

-- name: DeletePortalOrgSetups :exec
DELETE FROM portal_org_setups WHERE tenant_id = $1;

-- name: InsertPortalOrgSetup :exec
INSERT INTO portal_org_setups (tenant_id, template_id, label, is_default, position)
VALUES (@tenant_id, @template_id, @label, @is_default, @position);

-- name: GetPortalUserPref :one
SELECT last_template_id FROM portal_user_prefs
WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: UpsertPortalUserPref :exec
INSERT INTO portal_user_prefs (tenant_id, user_id, last_template_id)
VALUES (@tenant_id, @user_id, @last_template_id)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET last_template_id = EXCLUDED.last_template_id;

-- name: ListMyPortalProjects :many
-- One keyset page of the caller's portal requests, newest first (id DESC).
-- Caller passes limit+1 to detect a next page.
SELECT * FROM projects
WHERE tenant_id = @tenant_id AND created_by = @user_id
  AND created_via = 'portal' AND deleted_at IS NULL AND status <> 'draft'
  AND (@cursor::bigint = 0 OR id < @cursor)
ORDER BY id DESC
LIMIT @lim;

-- name: GetMyPortalProject :one
SELECT * FROM projects
WHERE id = @id AND tenant_id = @tenant_id AND created_by = @user_id
  AND created_via = 'portal' AND deleted_at IS NULL;

-- name: ListPortalProjectJobs :many
-- Internal: the caller resolved the project with GetMyPortalProject first.
SELECT j.id, j.file_id, j.target_language, j.status, j.current_step, j.error_message,
       j.translated_count, j.total_count, j.mt_skip_reason, j.word_count,
       f.name AS file_name, f.format AS file_format
FROM jobs j
JOIN files f ON f.id = j.file_id
WHERE f.project_id = @project_id
ORDER BY j.target_language, j.id;

-- name: ListPortalProjectJobsBatch :many
-- Internal: the jobs of several portal projects the caller already resolved
-- tenant- and owner-scoped (the list page).
SELECT f.project_id, j.id, j.file_id, j.target_language, j.status, j.current_step, j.error_message,
       j.translated_count, j.total_count, j.mt_skip_reason, j.word_count,
       f.name AS file_name, f.format AS file_format
FROM jobs j
JOIN files f ON f.id = j.file_id
WHERE f.project_id = ANY(@project_ids::bigint[])
ORDER BY f.project_id, j.target_language, j.id;

-- name: ListPortalTMWords :many
-- Internal: per file of a request the caller resolved with GetMyPortalProject
-- first, the words whose translation came from the TM, over every target
-- language. It reads every TM-filled segment of the request, so it runs when
-- one request that is not running is read, never on the polled list.
SELECT j.file_id, COALESCE(SUM(s.word_count), 0)::int AS tm_words
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN segments s ON s.file_id = j.file_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
WHERE f.project_id = @project_id AND t.origin = 'tm'
GROUP BY j.file_id;

-- name: GetMyPortalDraft :one
-- The caller's latest portal draft: files stored, languages not picked yet.
SELECT * FROM projects
WHERE tenant_id = @tenant_id AND created_by = @user_id
  AND created_via = 'portal' AND status = 'draft' AND deleted_at IS NULL
ORDER BY id DESC
LIMIT 1;

-- name: ListPortalProjectFiles :many
-- Internal: the files of a request the caller resolved with GetMyPortalProject
-- first, with their source words (a draft's files have no jobs yet): the
-- rows every language shares, not the rows a split or join made for one.
SELECT f.id, f.name, f.format,
       (SELECT COALESCE(SUM(s.word_count), 0)::int FROM segments s
        WHERE s.file_id = f.id AND s.target_language IS NULL) AS word_count
FROM files f
WHERE f.project_id = @project_id
ORDER BY f.id;

-- name: ListPortalSetupEngines :many
-- The engines behind each published setup: its MT router's default and rule
-- engines, and those of the AI router of each of its workflow steps. An MT
-- engine's provider is its type; an AI engine's is each of its rows'
-- providers. Switched-off and deleted engines and routers are left out.
SELECT DISTINCT s.template_id, x.provider::text AS provider, x.name::text AS name
FROM portal_org_setups s
JOIN templates t ON t.id = s.template_id AND t.tenant_id = s.tenant_id
JOIN settings_profiles sp ON sp.id = t.settings_profile_id
CROSS JOIN LATERAL (
  SELECT me.engine_type AS provider, me.name
  FROM mt_routers r
  JOIN mt_engines me ON me.tenant_id = r.tenant_id
  WHERE r.id = sp.mt_router_id AND r.tenant_id = s.tenant_id AND r.deleted_at IS NULL
    AND me.deleted_at IS NULL AND me.enabled
    AND (me.id = r.default_mt_engine_id
         OR me.id IN (SELECT rr.mt_engine_id FROM mt_router_rules rr WHERE rr.router_id = r.id))
  UNION
  SELECT ar.provider, ae.name
  FROM mt_routers r
  JOIN ai_engines ae ON ae.tenant_id = r.tenant_id
  JOIN ai_engine_rows ar ON ar.engine_id = ae.id
  WHERE r.id = sp.mt_router_id AND r.tenant_id = s.tenant_id AND r.deleted_at IS NULL
    AND ae.deleted_at IS NULL AND ae.enabled AND ar.provider IS NOT NULL
    AND (ae.id = r.default_ai_engine_id
         OR ae.id IN (SELECT rr.ai_engine_id FROM mt_router_rules rr WHERE rr.router_id = r.id))
  UNION
  SELECT ar.provider, ae.name
  FROM workflow_steps ws
  JOIN ai_routers air ON air.id = ws.ai_router_id AND air.tenant_id = s.tenant_id AND air.deleted_at IS NULL
  JOIN ai_engines ae ON ae.tenant_id = air.tenant_id
  JOIN ai_engine_rows ar ON ar.engine_id = ae.id
  WHERE ws.settings_profile_id = sp.id
    AND ae.deleted_at IS NULL AND ae.enabled AND ar.provider IS NOT NULL
    AND (ae.id = air.default_engine_id
         OR ae.id IN (SELECT rr.engine_id FROM ai_router_rules rr WHERE rr.router_id = air.id))
) x
WHERE s.tenant_id = @tenant_id
ORDER BY 1, 2, 3;

-- name: ListPortalCandidateTemplates :many
-- The templates an admin may publish as setups: every template with a
-- workflow, with the same workflow facts as ListPortalOrgSetups. One whose
-- Pre-translation step has no MT router is refused when it is saved.
SELECT t.id AS template_id, t.name, t.source_language, t.target_languages,
       sp.mt_router_id, r.name AS mt_router_name,
       (SELECT count(*) FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id)::int AS step_count,
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id AND ws.step_type = 'pretranslate')::bool AS has_pretranslate,
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id AND ws.step_type NOT IN ('ai', 'pretranslate'))::bool AS has_human,
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id AND ws.step_type IN ('ai', 'pretranslate'))::bool AS has_automated
FROM templates t
JOIN settings_profiles sp ON sp.id = t.settings_profile_id
LEFT JOIN mt_routers r ON r.id = sp.mt_router_id AND r.deleted_at IS NULL
WHERE t.tenant_id = @tenant_id
  AND EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id)
ORDER BY lower(t.name), t.id;

-- name: ListPortalTemplateLabels :many
-- The label values of the org's templates that have a workflow, for the
-- settings page: Customer first, then Domain, then the org's own labels by
-- name. Soft-deleted definitions and values drop out, as in ListTemplateLabels.
SELECT tl.template_id, d.name AS label_name, d.system_key, v.value AS label_value
FROM template_labels tl
JOIN templates t ON t.id = tl.template_id
JOIN label_definitions d ON d.id = tl.label_definition_id AND d.deleted_at IS NULL
JOIN label_values v ON v.id = tl.label_value_id AND v.deleted_at IS NULL
WHERE t.tenant_id = @tenant_id AND d.tenant_id = @tenant_id
  AND EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = t.settings_profile_id)
ORDER BY tl.template_id,
         CASE d.system_key WHEN 'customer' THEN 0 WHEN 'domain' THEN 1 ELSE 2 END,
         lower(d.name), d.id;

-- name: InsertPortalTextUsage :exec
-- engine: 'mt' or 'ai', the kind of engine that made the text; NULL when the
-- translation memories covered all of it.
INSERT INTO portal_text_usage (tenant_id, user_id, template_id, source_language, target_language, words, characters, segments, engine)
VALUES (@tenant_id, @user_id, @template_id, @source_language, @target_language, @words, @characters, @segments, sqlc.narg(engine));

-- name: ReopenPortalProject :execrows
-- Internal: a completed request goes back in progress for new files. The
-- status predicate leaves any other state (a manager's hold) as it is.
UPDATE projects SET status = 'in_progress', updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND status = 'completed' AND deleted_at IS NULL;

-- name: RecompletePortalProject :execrows
-- Internal: a request reopened for files that were not stored is completed
-- again, unless its state changed since or a job is not finished (another
-- add stored files meanwhile).
UPDATE projects p SET status = 'completed', updated_at = now()
WHERE p.id = @id AND p.tenant_id = @tenant_id AND p.status = 'in_progress' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM jobs j JOIN files f ON f.id = j.file_id
    WHERE f.project_id = p.id AND j.status <> 'completed');

-- name: ClaimPortalNotice :execrows
-- The request's one ready notice: 1 for the caller that sends it, 0 when it
-- was sent already or a send is still storing files in it.
UPDATE projects SET portal_notified_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND created_via = 'portal' AND portal_notified_at IS NULL
  AND portal_sends_open = 0;

-- name: OpenPortalSend :exec
-- A send starts storing files in the request: its notice waits for it.
UPDATE projects SET portal_sends_open = portal_sends_open + 1, portal_send_opened_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND created_via = 'portal';

-- name: ClosePortalSend :exec
-- The send has stored its files.
UPDATE projects SET portal_sends_open = GREATEST(portal_sends_open - 1, 0)
WHERE id = @id AND tenant_id = @tenant_id AND created_via = 'portal';

-- name: CloseStalePortalSends :many
-- Internal: the sweep closes the sends of every tenant whose process died
-- before it closed them, so their requests can tell their customers.
UPDATE projects SET portal_sends_open = 0
WHERE portal_sends_open > 0 AND portal_send_opened_at < @stale_before AND deleted_at IS NULL
RETURNING id, tenant_id;
