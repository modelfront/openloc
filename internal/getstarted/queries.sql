-- name: GetStartedFacts :one
-- What the Start card reads for one person in one organization: the
-- assistant's key (its vendor, and whether the vendor refused it; of each
-- vendor the oldest key, which the chat uses, a working one first), whether the organization added an
-- integration (a content connection, an extension of its own, or an engine
-- key that is not a language model's, which belongs to Set up AI), has a
-- project that is not a draft or invited anybody, whether its first project is
-- done (project_done: the assistant or an AI tool made one, one is older than the
-- assistant's first key and its credit's last turn-on, or project_done_at), whether the person has a
-- live MCP connection (the rows ListOAuthConnections lists), and the
-- remembered clicks. mcp_done_at is the person's skip of Connect MCP.
WITH assistant AS (
    SELECT k.provider, k.rejected
    FROM (SELECT DISTINCT ON (v.id) v.provider, t.rejected_at IS NOT NULL AS rejected, t.created_at, t.id
          FROM ai_vendor_tokens t
          JOIN ai_vendors v ON v.id = t.vendor_id
          WHERE v.tenant_id = @tenant_id AND t.purpose = 'assistant'
          ORDER BY v.id, t.created_at, t.id) k
    ORDER BY k.rejected, k.created_at, k.id
    LIMIT 1),
assistant_since AS (
    SELECT LEAST(
        (SELECT min(t.created_at) FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
         WHERE v.tenant_id = @tenant_id AND t.purpose = 'assistant'),
        (SELECT COALESCE(a.ai_credit_assistant_on_at, a.ai_credit_on_at) FROM shared_org_access a
         WHERE a.tenant_id = @tenant_id AND a.ai_credit_on)) AS at)
SELECT
    COALESCE((SELECT a.provider FROM assistant a), '')::text AS assistant_provider,
    COALESCE((SELECT a.rejected FROM assistant a), false)::boolean AS assistant_key_rejected,
    (EXISTS (SELECT 1 FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
             WHERE v.tenant_id = @tenant_id AND t.purpose = 'engine'
               AND NOT v.provider = ANY(@llm_providers::text[]))
     OR EXISTS (SELECT 1 FROM cms_connections c WHERE c.tenant_id = @tenant_id AND c.deleted_at IS NULL)
     OR EXISTS (SELECT 1 FROM extensions e WHERE e.tenant_id = @tenant_id AND e.deleted_at IS NULL))::boolean AS integrations_added,
    EXISTS (SELECT 1 FROM projects p WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.status <> 'draft')::boolean AS has_project,
    EXISTS (SELECT 1 FROM projects p
            LEFT JOIN get_started_org o ON o.tenant_id = p.tenant_id
            WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.status <> 'draft'
              AND (p.created_via = 'mcp' OR o.project_done_at IS NOT NULL
                   OR p.created_at < (SELECT s.at FROM assistant_since s)))::boolean AS project_done,
    (EXISTS (SELECT 1 FROM memberships m WHERE m.tenant_id = @tenant_id OFFSET 1)
     OR EXISTS (SELECT 1 FROM invites i WHERE i.tenant_id = @tenant_id))::boolean AS team_invited,
    COALESCE((SELECT o.invite_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS invite_skipped,
    COALESCE((SELECT o.store_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS store_skipped,
    COALESCE((SELECT o.translation_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS translation_skipped,
    COALESCE((SELECT o.project_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS project_skipped,
    COALESCE((SELECT o.integrations_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS integrations_skipped,
    EXISTS (SELECT 1 FROM oauth_tokens ot WHERE ot.user_id = @user_id AND ot.tenant_id = @tenant_id
            AND ot.revoked_at IS NULL AND ot.refresh_expires_at > now())::boolean AS mcp_connected,
    COALESCE((SELECT m.mcp_done_at IS NOT NULL FROM get_started_member m WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id), false)::boolean AS mcp_skipped,
    COALESCE((SELECT m.hidden_at IS NOT NULL FROM get_started_member m WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id), false)::boolean AS hidden;

-- name: SkipGetStartedStep :exec
-- Remembers the organization's "Skip for now" on one step: 'store',
-- 'integrations', 'invite' or 'project', or on the key for translation in
-- Set up AI: 'translation'. A second click keeps the first time.
INSERT INTO get_started_org (tenant_id, store_skipped_at, integrations_skipped_at, invite_skipped_at, translation_skipped_at, project_skipped_at)
VALUES (@tenant_id,
        CASE WHEN @step::text = 'store' THEN now() END,
        CASE WHEN @step::text = 'integrations' THEN now() END,
        CASE WHEN @step::text = 'invite' THEN now() END,
        CASE WHEN @step::text = 'translation' THEN now() END,
        CASE WHEN @step::text = 'project' THEN now() END)
ON CONFLICT (tenant_id) DO UPDATE
SET store_skipped_at = COALESCE(get_started_org.store_skipped_at, EXCLUDED.store_skipped_at),
    integrations_skipped_at = COALESCE(get_started_org.integrations_skipped_at, EXCLUDED.integrations_skipped_at),
    invite_skipped_at = COALESCE(get_started_org.invite_skipped_at, EXCLUDED.invite_skipped_at),
    translation_skipped_at = COALESCE(get_started_org.translation_skipped_at, EXCLUDED.translation_skipped_at),
    project_skipped_at = COALESCE(get_started_org.project_skipped_at, EXCLUDED.project_skipped_at);

-- name: MarkGetStartedProjectDone :exec
-- The organization's project step is done with any live project from now on.
INSERT INTO get_started_org (tenant_id, project_done_at) VALUES (@tenant_id, now())
ON CONFLICT (tenant_id) DO UPDATE SET project_done_at = COALESCE(get_started_org.project_done_at, EXCLUDED.project_done_at);

-- name: SkipGetStartedMCP :exec
-- One person's "Skip for now" on Connect MCP, in one organization.
INSERT INTO get_started_member (tenant_id, user_id, mcp_done_at)
VALUES (@tenant_id, @user_id, now())
ON CONFLICT (tenant_id, user_id) DO UPDATE
SET mcp_done_at = COALESCE(get_started_member.mcp_done_at, EXCLUDED.mcp_done_at);

-- name: SetGetStartedHidden :exec
-- One person hides the card in one organization, or shows it again.
INSERT INTO get_started_member (tenant_id, user_id, hidden_at)
VALUES (@tenant_id, @user_id, CASE WHEN @hidden::boolean THEN now() END)
ON CONFLICT (tenant_id, user_id) DO UPDATE
SET hidden_at = CASE WHEN @hidden::boolean THEN COALESCE(get_started_member.hidden_at, now()) END;
