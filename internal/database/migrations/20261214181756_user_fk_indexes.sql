-- +goose NO TRANSACTION
-- +goose Up
-- An index on every column that references users(id). Erasing a person
-- deletes their users row, and each foreign key check (SET NULL, CASCADE or
-- NO ACTION) looks up the referencing rows; without an index that lookup reads
-- the whole table, once per foreign key and once per person.
--
-- Nullable columns get a partial index on the non-null rows: the lookup is
-- always for one user id, and most rows hold NULL. The guard test in
-- internal/database keeps every new foreign key to users indexed.
--
-- CONCURRENTLY keeps writes flowing while each index builds, and cannot run
-- inside a transaction. A failed concurrent build leaves an invalid index
-- behind, so each one is dropped first: a re-run after a partial failure
-- builds it again.

DROP INDEX CONCURRENTLY IF EXISTS idx_analyses_created_by;
CREATE INDEX CONCURRENTLY idx_analyses_created_by ON analyses (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_app_store_connection_connected_by;
CREATE INDEX CONCURRENTLY idx_app_store_connection_connected_by ON app_store_connection (connected_by) WHERE connected_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_attach_batches_user_id;
CREATE INDEX CONCURRENTLY idx_attach_batches_user_id ON attach_batches (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_chat_conversations_user_id;
CREATE INDEX CONCURRENTLY idx_chat_conversations_user_id ON chat_conversations (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_chat_uploads_user_id;
CREATE INDEX CONCURRENTLY idx_chat_uploads_user_id ON chat_uploads (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_cms_connections_created_by;
CREATE INDEX CONCURRENTLY idx_cms_connections_created_by ON cms_connections (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_cms_runs_triggered_by;
CREATE INDEX CONCURRENTLY idx_cms_runs_triggered_by ON cms_runs (triggered_by) WHERE triggered_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_dashboard_charts_created_by;
CREATE INDEX CONCURRENTLY idx_dashboard_charts_created_by ON dashboard_charts (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_dashboard_charts_share_created_by;
CREATE INDEX CONCURRENTLY idx_dashboard_charts_share_created_by ON dashboard_charts (share_created_by) WHERE share_created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_dashboards_created_by;
CREATE INDEX CONCURRENTLY idx_dashboards_created_by ON dashboards (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_dashboards_owner_id;
CREATE INDEX CONCURRENTLY idx_dashboards_owner_id ON dashboards (owner_id) WHERE owner_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_extension_policies_updated_by;
CREATE INDEX CONCURRENTLY idx_extension_policies_updated_by ON extension_policies (updated_by) WHERE updated_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_extensions_created_by;
CREATE INDEX CONCURRENTLY idx_extensions_created_by ON extensions (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_filter_profile_defaults_updated_by;
CREATE INDEX CONCURRENTLY idx_filter_profile_defaults_updated_by ON filter_profile_defaults (updated_by) WHERE updated_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_filter_profiles_created_by;
CREATE INDEX CONCURRENTLY idx_filter_profiles_created_by ON filter_profiles (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_get_started_member_user_id;
CREATE INDEX CONCURRENTLY idx_get_started_member_user_id ON get_started_member (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_hosted_papers_acceptances_user_id;
CREATE INDEX CONCURRENTLY idx_hosted_papers_acceptances_user_id ON hosted_papers_acceptances (user_id) WHERE user_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_invites_invited_by;
CREATE INDEX CONCURRENTLY idx_invites_invited_by ON invites (invited_by);

DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_assignments_vendor_ready_by;
CREATE INDEX CONCURRENTLY idx_job_step_assignments_vendor_ready_by ON job_step_assignments (vendor_ready_by) WHERE vendor_ready_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_assignments_vendor_returned_from;
CREATE INDEX CONCURRENTLY idx_job_step_assignments_vendor_returned_from ON job_step_assignments (vendor_returned_from) WHERE vendor_returned_from IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_assignments_vendor_sent_by;
CREATE INDEX CONCURRENTLY idx_job_step_assignments_vendor_sent_by ON job_step_assignments (vendor_sent_by) WHERE vendor_sent_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_parts_completed_by;
CREATE INDEX CONCURRENTLY idx_job_step_parts_completed_by ON job_step_parts (completed_by) WHERE completed_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_mcp_tool_calls_user_id;
CREATE INDEX CONCURRENTLY idx_mcp_tool_calls_user_id ON mcp_tool_calls (user_id) WHERE user_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_oauth_auth_codes_user_id;
CREATE INDEX CONCURRENTLY idx_oauth_auth_codes_user_id ON oauth_auth_codes (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_pinned_dashboards_user_id;
CREATE INDEX CONCURRENTLY idx_pinned_dashboards_user_id ON pinned_dashboards (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_portal_text_usage_user_id;
CREATE INDEX CONCURRENTLY idx_portal_text_usage_user_id ON portal_text_usage (user_id) WHERE user_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_portal_user_prefs_user_id;
CREATE INDEX CONCURRENTLY idx_portal_user_prefs_user_id ON portal_user_prefs (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_project_events_actor_id;
CREATE INDEX CONCURRENTLY idx_project_events_actor_id ON project_events (actor_id) WHERE actor_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_projects_created_by;
CREATE INDEX CONCURRENTLY idx_projects_created_by ON projects (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_qa_results_ignored_by;
CREATE INDEX CONCURRENTLY idx_qa_results_ignored_by ON qa_results (ignored_by) WHERE ignored_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_resolved_by;
CREATE INDEX CONCURRENTLY idx_segment_comments_resolved_by ON segment_comments (resolved_by) WHERE resolved_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_user_id;
CREATE INDEX CONCURRENTLY idx_segment_comments_user_id ON segment_comments (user_id) WHERE user_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_segmentation_profiles_created_by;
CREATE INDEX CONCURRENTLY idx_segmentation_profiles_created_by ON segmentation_profiles (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_shared_org_access_ai_credit_on_by;
CREATE INDEX CONCURRENTLY idx_shared_org_access_ai_credit_on_by ON shared_org_access (ai_credit_on_by) WHERE ai_credit_on_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_shared_org_terms_accepted_by;
CREATE INDEX CONCURRENTLY idx_shared_org_terms_accepted_by ON shared_org_terms (accepted_by) WHERE accepted_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_sign_in_rules_created_by;
CREATE INDEX CONCURRENTLY idx_sign_in_rules_created_by ON sign_in_rules (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_spellcheck_dictionary_created_by;
CREATE INDEX CONCURRENTLY idx_spellcheck_dictionary_created_by ON spellcheck_dictionary (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_store_terms_acceptances_user_id;
CREATE INDEX CONCURRENTLY idx_store_terms_acceptances_user_id ON store_terms_acceptances (user_id) WHERE user_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_task_view_snapshots_edited_by;
CREATE INDEX CONCURRENTLY idx_task_view_snapshots_edited_by ON task_view_snapshots (edited_by) WHERE edited_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_task_view_tasks_completed_by;
CREATE INDEX CONCURRENTLY idx_task_view_tasks_completed_by ON task_view_tasks (completed_by) WHERE completed_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_task_views_cancelled_by;
CREATE INDEX CONCURRENTLY idx_task_views_cancelled_by ON task_views (cancelled_by) WHERE cancelled_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_task_views_created_by;
CREATE INDEX CONCURRENTLY idx_task_views_created_by ON task_views (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_term_created_by;
CREATE INDEX CONCURRENTLY idx_term_created_by ON term (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_term_updated_by;
CREATE INDEX CONCURRENTLY idx_term_updated_by ON term (updated_by) WHERE updated_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_term_bases_created_by;
CREATE INDEX CONCURRENTLY idx_term_bases_created_by ON term_bases (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_term_concept_created_by;
CREATE INDEX CONCURRENTLY idx_term_concept_created_by ON term_concept (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_term_concept_updated_by;
CREATE INDEX CONCURRENTLY idx_term_concept_updated_by ON term_concept (updated_by) WHERE updated_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_tm_collections_created_by;
CREATE INDEX CONCURRENTLY idx_tm_collections_created_by ON tm_collections (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_tm_import_conflicts_resolved_by;
CREATE INDEX CONCURRENTLY idx_tm_import_conflicts_resolved_by ON tm_import_conflicts (resolved_by) WHERE resolved_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_tm_profiles_created_by;
CREATE INDEX CONCURRENTLY idx_tm_profiles_created_by ON tm_profiles (created_by) WHERE created_by IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_translation_memory_history_changed_by_user_id;
CREATE INDEX CONCURRENTLY idx_translation_memory_history_changed_by_user_id ON translation_memory_history (changed_by_user_id) WHERE changed_by_user_id IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_user_language_pairs_user_id;
CREATE INDEX CONCURRENTLY idx_user_language_pairs_user_id ON user_language_pairs (user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_workflow_definition_steps_default_assignee;
CREATE INDEX CONCURRENTLY idx_workflow_definition_steps_default_assignee ON workflow_definition_steps (default_assignee) WHERE default_assignee IS NOT NULL;

DROP INDEX CONCURRENTLY IF EXISTS idx_workflow_steps_default_assignee;
CREATE INDEX CONCURRENTLY idx_workflow_steps_default_assignee ON workflow_steps (default_assignee) WHERE default_assignee IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_analyses_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_app_store_connection_connected_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_attach_batches_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_chat_conversations_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_chat_uploads_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_cms_connections_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_cms_runs_triggered_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_dashboard_charts_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_dashboard_charts_share_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_dashboards_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_dashboards_owner_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_extension_policies_updated_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_extensions_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_filter_profile_defaults_updated_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_filter_profiles_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_get_started_member_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_hosted_papers_acceptances_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_invites_invited_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_assignments_vendor_ready_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_assignments_vendor_returned_from;
DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_assignments_vendor_sent_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_job_step_parts_completed_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_mcp_tool_calls_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_oauth_auth_codes_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_pinned_dashboards_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_portal_text_usage_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_portal_user_prefs_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_project_events_actor_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_projects_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_qa_results_ignored_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_resolved_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_segmentation_profiles_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_shared_org_access_ai_credit_on_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_shared_org_terms_accepted_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_sign_in_rules_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_spellcheck_dictionary_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_store_terms_acceptances_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_task_view_snapshots_edited_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_task_view_tasks_completed_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_task_views_cancelled_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_task_views_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_term_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_term_updated_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_term_bases_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_term_concept_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_term_concept_updated_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_collections_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_import_conflicts_resolved_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_profiles_created_by;
DROP INDEX CONCURRENTLY IF EXISTS idx_translation_memory_history_changed_by_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_user_language_pairs_user_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_workflow_definition_steps_default_assignee;
DROP INDEX CONCURRENTLY IF EXISTS idx_workflow_steps_default_assignee;
