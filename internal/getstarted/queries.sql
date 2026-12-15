-- name: GetStartedFacts :one
-- What the Get started card reads for one person in one organization: the
-- assistant's key (its vendor), whether the organization added an
-- integration (an engine key, a content connection or an extension of its
-- own) or has a project that is not a draft, whether the person has a live
-- MCP connection (the rows ListOAuthConnections lists), and the remembered
-- clicks. mcp_done_at is the person's skip of Connect MCP.
SELECT
    COALESCE((SELECT v.provider
     FROM ai_vendor_tokens t
     JOIN ai_vendors v ON v.id = t.vendor_id
     WHERE v.tenant_id = @tenant_id AND t.purpose = 'assistant'
     ORDER BY t.created_at, t.id
     LIMIT 1), '')::text AS assistant_provider,
    (EXISTS (SELECT 1 FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
             WHERE v.tenant_id = @tenant_id AND t.purpose = 'engine')
     OR EXISTS (SELECT 1 FROM cms_connections c WHERE c.tenant_id = @tenant_id AND c.deleted_at IS NULL)
     OR EXISTS (SELECT 1 FROM extensions e WHERE e.tenant_id = @tenant_id AND e.deleted_at IS NULL))::boolean AS integrations_added,
    EXISTS (SELECT 1 FROM projects p WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.status <> 'draft')::boolean AS has_project,
    COALESCE((SELECT o.store_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS store_skipped,
    COALESCE((SELECT o.integrations_skipped_at IS NOT NULL FROM get_started_org o WHERE o.tenant_id = @tenant_id), false)::boolean AS integrations_skipped,
    EXISTS (SELECT 1 FROM oauth_tokens t WHERE t.user_id = @user_id AND t.tenant_id = @tenant_id
            AND t.revoked_at IS NULL AND t.refresh_expires_at > now())::boolean AS mcp_connected,
    COALESCE((SELECT m.mcp_done_at IS NOT NULL FROM get_started_member m WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id), false)::boolean AS mcp_skipped,
    COALESCE((SELECT m.hidden_at IS NOT NULL FROM get_started_member m WHERE m.tenant_id = @tenant_id AND m.user_id = @user_id), false)::boolean AS hidden;

-- name: SkipGetStartedStep :exec
-- Remembers the organization's "Skip for now" or "Nothing to install" on one
-- step: 'store' or 'integrations'. A second click keeps the first time.
INSERT INTO get_started_org (tenant_id, store_skipped_at, integrations_skipped_at)
VALUES (@tenant_id,
        CASE WHEN @step::text = 'store' THEN now() END,
        CASE WHEN @step::text = 'integrations' THEN now() END)
ON CONFLICT (tenant_id) DO UPDATE
SET store_skipped_at = COALESCE(get_started_org.store_skipped_at, EXCLUDED.store_skipped_at),
    integrations_skipped_at = COALESCE(get_started_org.integrations_skipped_at, EXCLUDED.integrations_skipped_at);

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
