-- +goose Up
-- The built-in issue tracker's tables go: issues live in the tracker service.
-- Their attachment files go too. Every key still stored or still queued joins
-- the upload purge queue, whose hourly sweep deletes the file.
INSERT INTO chat_upload_blob_purges (storage_key)
SELECT storage_key FROM issue_attachments
UNION
SELECT storage_key FROM issue_attachment_blob_purges
ON CONFLICT (storage_key) DO NOTHING;

DROP FUNCTION issue_blocked(bigint, text);
-- deploy-safe: no code reads the view.
DROP VIEW issue_blocker_states;
-- deploy-safe: no code reads these tables but the hourly file purge (issue_attachment_blob_purges); a run that fails on an old pod during the rollout ends quietly on its retry.
DROP TABLE issue_blockers, issue_watchers, issue_edits, issue_slack_blanks, issue_slack_messages,
    issue_captures, issue_attachment_blob_purges, issue_attachments, issue_comments, issues;
DROP FUNCTION queue_issue_attachment_blob_purge();
DROP FUNCTION queue_issue_slack_blank();
DROP FUNCTION reopen_orphaned_issue_duplicates();
DROP FUNCTION reopen_issue_duplicates(bigint[]);

-- +goose Down
-- Restores the tables, view and functions empty; the rows and their files do
-- not come back.
CREATE TABLE issue_attachment_blob_purges (
    storage_key text NOT NULL,
    queued_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE issue_attachments (
    id bigint NOT NULL,
    issue_id bigint NOT NULL,
    comment_id bigint,
    filename text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL,
    storage_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT issue_attachments_filename_check CHECK (((char_length(filename) >= 1) AND (char_length(filename) <= 255))),
    CONSTRAINT issue_attachments_size_bytes_check CHECK ((size_bytes >= 0))
);

ALTER TABLE issue_attachments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME issue_attachments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE issue_blockers (
    id bigint NOT NULL,
    issue_id bigint NOT NULL,
    blocking_issue_id bigint,
    reason text,
    added_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT issue_blockers_check CHECK (((blocking_issue_id IS NULL) <> (reason IS NULL))),
    CONSTRAINT issue_blockers_check1 CHECK ((blocking_issue_id <> issue_id)),
    CONSTRAINT issue_blockers_reason_check CHECK (((char_length(reason) >= 1) AND (char_length(reason) <= 500)))
);

CREATE TABLE issues (
    id bigint NOT NULL,
    tenant_id bigint NOT NULL,
    reporter_id bigint NOT NULL,
    kind text NOT NULL,
    severity text,
    title text NOT NULL,
    description text NOT NULL,
    status text DEFAULT 'open'::text NOT NULL,
    context jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_activity_by text DEFAULT 'reporter'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    resolved_at timestamp with time zone,
    deleted_at timestamp with time zone,
    assignee_id bigint,
    priority text,
    tags text[] DEFAULT '{}'::text[] NOT NULL,
    duplicate_of_id bigint,
    confirmed_at timestamp with time zone,
    import_key text,
    chat_verification text,
    chat_verification_note text,
    chat_verification_token_id text,
    filed_title text NOT NULL,
    areas text[] DEFAULT '{other}'::text[] NOT NULL,
    CONSTRAINT issues_areas_check CHECK (((cardinality(areas) > 0) AND (areas <@ ARRAY['editor'::text, 'tm'::text, 'terminology'::text, 'mt'::text, 'ai_engines'::text, 'qa'::text, 'workflow'::text, 'project_settings'::text, 'general_settings'::text, 'dashboards'::text, 'integrations'::text, 'api'::text, 'projects'::text, 'tasks'::text, 'chat'::text, 'mcp'::text, 'other'::text]))),
    CONSTRAINT issues_chat_verification_check CHECK ((chat_verification = ANY (ARRAY['verified'::text, 'not_reproduced'::text, 'unverified'::text]))),
    CONSTRAINT issues_chat_verification_note_check CHECK (((char_length(chat_verification_note) >= 1) AND (char_length(chat_verification_note) <= 300))),
    CONSTRAINT issues_chat_verification_pair_check CHECK (((chat_verification_note IS NULL) OR (chat_verification IS NOT NULL))),
    CONSTRAINT issues_chat_verification_token_id_check CHECK (((char_length(chat_verification_token_id) >= 1) AND (char_length(chat_verification_token_id) <= 64))),
    CONSTRAINT issues_check CHECK (((kind = 'bug'::text) = (severity IS NOT NULL))),
    CONSTRAINT issues_confirmed_check CHECK (((confirmed_at IS NULL) OR (status = 'resolved'::text))),
    CONSTRAINT issues_description_check CHECK (((char_length(description) >= 1) AND (char_length(description) <= 10000))),
    CONSTRAINT issues_duplicate_check CHECK ((((duplicate_of_id IS NULL) OR (status = 'duplicate'::text)) AND (duplicate_of_id <> id))),
    CONSTRAINT issues_filed_title_check CHECK (((char_length(filed_title) >= 1) AND (char_length(filed_title) <= 200))),
    CONSTRAINT issues_import_key_check CHECK (((char_length(import_key) >= 1) AND (char_length(import_key) <= 200))),
    CONSTRAINT issues_kind_check CHECK ((kind = ANY (ARRAY['bug'::text, 'enhancement'::text, 'feature_request'::text]))),
    CONSTRAINT issues_last_activity_by_check CHECK ((last_activity_by = ANY (ARRAY['reporter'::text, 'operator'::text]))),
    CONSTRAINT issues_priority_check CHECK ((priority = ANY (ARRAY['low'::text, 'medium'::text, 'high'::text]))),
    CONSTRAINT issues_severity_check CHECK ((severity = ANY (ARRAY['minor'::text, 'major'::text, 'critical'::text, 'blocker'::text]))),
    CONSTRAINT issues_status_check CHECK ((status = ANY (ARRAY['open'::text, 'in_progress'::text, 'needs_info'::text, 'resolved'::text, 'wont_fix'::text, 'duplicate'::text]))),
    CONSTRAINT issues_title_check CHECK (((char_length(title) >= 1) AND (char_length(title) <= 200))),
    CONSTRAINT issues_verification_token_check CHECK (((chat_verification_token_id IS NULL) OR (chat_verification IS NOT NULL)))
);

CREATE VIEW issue_blocker_states AS
 SELECT b.id,
    b.issue_id,
    b.blocking_issue_id,
    b.reason,
    b.added_by,
    b.created_at,
    t.id AS target_id,
    COALESCE(((b.reason IS NOT NULL) OR ((l.deleted_at IS NULL) AND (t.deleted_at IS NULL) AND (t.status = ANY (ARRAY['open'::text, 'in_progress'::text, 'needs_info'::text])) AND (lt.status <> 'deleting'::text) AND (tt.status <> 'deleting'::text) AND (t.id <> b.issue_id))), false) AS active
   FROM ((((issue_blockers b
     LEFT JOIN issues l ON ((l.id = b.blocking_issue_id)))
     LEFT JOIN tenants lt ON ((lt.id = l.tenant_id)))
     LEFT JOIN issues t ON ((t.id =
        CASE
            WHEN (l.status = 'duplicate'::text) THEN l.duplicate_of_id
            ELSE l.id
        END)))
     LEFT JOIN tenants tt ON ((tt.id = t.tenant_id)));

ALTER TABLE issue_blockers ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME issue_blockers_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE issue_captures (
    issue_id bigint NOT NULL,
    trail jsonb,
    recording jsonb,
    CONSTRAINT issue_captures_check CHECK (((trail IS NOT NULL) OR (recording IS NOT NULL)))
);

CREATE TABLE issue_comments (
    id bigint NOT NULL,
    issue_id bigint NOT NULL,
    author_id bigint,
    author_side text NOT NULL,
    body text,
    status text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    internal boolean DEFAULT false NOT NULL,
    field text,
    from_value text,
    to_value text,
    reply_to_id bigint,
    CONSTRAINT issue_comments_author_side_check CHECK ((author_side = ANY (ARRAY['reporter'::text, 'operator'::text]))),
    CONSTRAINT issue_comments_body_check CHECK (((body IS NULL) OR ((char_length(body) >= 1) AND (char_length(body) <= 10000)))),
    CONSTRAINT issue_comments_field_check CHECK ((field = ANY (ARRAY['assignee'::text, 'priority'::text, 'severity'::text, 'area'::text, 'tags'::text, 'duplicate'::text, 'confirmed'::text, 'kind'::text, 'edit'::text, 'blocked_by'::text, 'block_reason'::text, 'blocker_status'::text]))),
    CONSTRAINT issue_comments_from_value_check CHECK ((char_length(from_value) <= 1000)),
    CONSTRAINT issue_comments_internal_field_check CHECK (((field IS NULL) OR (internal = ((field = ANY (ARRAY['priority'::text, 'severity'::text, 'area'::text, 'tags'::text, 'blocked_by'::text, 'block_reason'::text, 'blocker_status'::text])) OR ((field = 'kind'::text) AND (author_side = 'operator'::text)))))),
    CONSTRAINT issue_comments_internal_side_check CHECK (((NOT internal) OR (author_side = 'operator'::text) OR (field = ANY (ARRAY['severity'::text, 'area'::text])))),
    CONSTRAINT issue_comments_status_check CHECK (((status IS NULL) OR (status = ANY (ARRAY['open'::text, 'in_progress'::text, 'needs_info'::text, 'resolved'::text, 'wont_fix'::text, 'duplicate'::text])))),
    CONSTRAINT issue_comments_to_value_check CHECK ((char_length(to_value) <= 1000))
);

ALTER TABLE issue_comments ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME issue_comments_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

CREATE TABLE issue_edits (
    comment_id bigint NOT NULL,
    title_edited boolean NOT NULL,
    description_edited boolean NOT NULL,
    title_from text,
    title_to text,
    description_from text,
    description_to text,
    texts_removed_at timestamp with time zone,
    texts_removed_by bigint,
    CONSTRAINT issue_edits_check CHECK ((title_edited OR description_edited)),
    CONSTRAINT issue_edits_check1 CHECK (((title_from IS NULL) = (title_to IS NULL))),
    CONSTRAINT issue_edits_check2 CHECK (((description_from IS NULL) = (description_to IS NULL))),
    CONSTRAINT issue_edits_check3 CHECK (
CASE
    WHEN (texts_removed_at IS NULL) THEN ((title_edited = (title_from IS NOT NULL)) AND (description_edited = (description_from IS NOT NULL)))
    ELSE ((title_from IS NULL) AND (description_from IS NULL))
END),
    CONSTRAINT issue_edits_description_from_check CHECK (((char_length(description_from) >= 1) AND (char_length(description_from) <= 10000))),
    CONSTRAINT issue_edits_description_to_check CHECK (((char_length(description_to) >= 1) AND (char_length(description_to) <= 10000))),
    CONSTRAINT issue_edits_title_from_check CHECK (((char_length(title_from) >= 1) AND (char_length(title_from) <= 200))),
    CONSTRAINT issue_edits_title_to_check CHECK (((char_length(title_to) >= 1) AND (char_length(title_to) <= 200)))
);

CREATE TABLE issue_slack_blanks (
    issue_id bigint NOT NULL,
    channel text NOT NULL,
    ts text NOT NULL,
    queued_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE issue_slack_messages (
    issue_id bigint NOT NULL,
    channel text NOT NULL,
    ts text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE issue_watchers (
    issue_id bigint NOT NULL,
    user_id bigint NOT NULL,
    added_by bigint,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE issues ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY (
    SEQUENCE NAME issues_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);

ALTER TABLE ONLY issue_attachment_blob_purges
    ADD CONSTRAINT issue_attachment_blob_purges_pkey PRIMARY KEY (storage_key);

ALTER TABLE ONLY issue_attachments
    ADD CONSTRAINT issue_attachments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY issue_attachments
    ADD CONSTRAINT issue_attachments_storage_key_key UNIQUE (storage_key);

ALTER TABLE ONLY issue_blockers
    ADD CONSTRAINT issue_blockers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY issue_captures
    ADD CONSTRAINT issue_captures_pkey PRIMARY KEY (issue_id);

ALTER TABLE ONLY issue_comments
    ADD CONSTRAINT issue_comments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY issue_edits
    ADD CONSTRAINT issue_edits_pkey PRIMARY KEY (comment_id);

ALTER TABLE ONLY issue_slack_blanks
    ADD CONSTRAINT issue_slack_blanks_pkey PRIMARY KEY (issue_id);

ALTER TABLE ONLY issue_slack_messages
    ADD CONSTRAINT issue_slack_messages_pkey PRIMARY KEY (issue_id);

ALTER TABLE ONLY issue_watchers
    ADD CONSTRAINT issue_watchers_pkey PRIMARY KEY (issue_id, user_id);

ALTER TABLE ONLY issues
    ADD CONSTRAINT issues_pkey PRIMARY KEY (id);

CREATE INDEX issue_attachments_issue_idx ON issue_attachments USING btree (issue_id, id);

CREATE INDEX issue_blockers_added_by_idx ON issue_blockers USING btree (added_by) WHERE (added_by IS NOT NULL);

CREATE INDEX issue_blockers_blocking_idx ON issue_blockers USING btree (blocking_issue_id) WHERE (blocking_issue_id IS NOT NULL);

CREATE INDEX issue_blockers_issue_idx ON issue_blockers USING btree (issue_id);

CREATE UNIQUE INDEX issue_blockers_link_idx ON issue_blockers USING btree (issue_id, blocking_issue_id) WHERE (blocking_issue_id IS NOT NULL);

CREATE INDEX issue_comments_author_created_idx ON issue_comments USING btree (author_id, created_at) WHERE (author_side = 'reporter'::text);

CREATE INDEX issue_comments_issue_idx ON issue_comments USING btree (issue_id, created_at, id) WHERE (deleted_at IS NULL);

CREATE INDEX issue_comments_reply_to_idx ON issue_comments USING btree (reply_to_id) WHERE (reply_to_id IS NOT NULL);

CREATE INDEX issue_edits_texts_removed_by_idx ON issue_edits USING btree (texts_removed_by) WHERE (texts_removed_by IS NOT NULL);

CREATE INDEX issue_watchers_user_idx ON issue_watchers USING btree (user_id);

CREATE INDEX issues_areas_idx ON issues USING gin (areas) WHERE (deleted_at IS NULL);

CREATE INDEX issues_assignee_idx ON issues USING btree (assignee_id) WHERE (assignee_id IS NOT NULL);

CREATE INDEX issues_created_idx ON issues USING btree (created_at DESC, id DESC) WHERE (deleted_at IS NULL);

CREATE INDEX issues_description_trgm_idx ON issues USING gin (description gin_trgm_ops) WHERE (deleted_at IS NULL);

CREATE INDEX issues_duplicate_of_idx ON issues USING btree (duplicate_of_id) WHERE (duplicate_of_id IS NOT NULL);

CREATE UNIQUE INDEX issues_import_key_idx ON issues USING btree (tenant_id, import_key) WHERE (import_key IS NOT NULL);

CREATE INDEX issues_orphaned_duplicates_idx ON issues USING btree (id) WHERE ((status = 'duplicate'::text) AND (duplicate_of_id IS NULL) AND (deleted_at IS NULL));

CREATE INDEX issues_reporter_idx ON issues USING btree (tenant_id, reporter_id, id DESC) WHERE (deleted_at IS NULL);

CREATE INDEX issues_status_idx ON issues USING btree (status, id DESC) WHERE (deleted_at IS NULL);

CREATE INDEX issues_tags_idx ON issues USING gin (tags) WHERE (deleted_at IS NULL);

CREATE INDEX issues_tenant_created_idx ON issues USING btree (tenant_id, created_at DESC, id DESC) WHERE (deleted_at IS NULL);

CREATE INDEX issues_tenant_updated_idx ON issues USING btree (tenant_id, updated_at DESC, id DESC) WHERE (deleted_at IS NULL);

CREATE INDEX issues_title_trgm_idx ON issues USING gin (title gin_trgm_ops) WHERE (deleted_at IS NULL);

CREATE INDEX issues_updated_idx ON issues USING btree (updated_at DESC, id DESC) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX issues_verification_token_idx ON issues USING btree (chat_verification_token_id) WHERE (chat_verification_token_id IS NOT NULL);

-- +goose StatementBegin
CREATE FUNCTION queue_issue_attachment_blob_purge()
 RETURNS trigger
 LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO issue_attachment_blob_purges (storage_key)
    VALUES (OLD.storage_key)
    ON CONFLICT (storage_key) DO NOTHING;
    RETURN OLD;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION reopen_issue_duplicates(ids bigint[])
 RETURNS void
 LANGUAGE plpgsql
AS $$
BEGIN
    WITH reopened AS (
        UPDATE issues SET status = 'open', duplicate_of_id = NULL, last_activity_by = 'reporter',
            resolved_at = NULL, updated_at = now()
        WHERE id = ANY(ids) AND status = 'duplicate' AND deleted_at IS NULL
        RETURNING id
    )
    INSERT INTO issue_comments (issue_id, author_side, status)
    SELECT id, 'operator', 'open' FROM reopened;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION reopen_orphaned_issue_duplicates()
 RETURNS trigger
 LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM reopen_issue_duplicates(ARRAY(
        SELECT id FROM issues
        WHERE status = 'duplicate' AND duplicate_of_id IS NULL AND deleted_at IS NULL));
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION queue_issue_slack_blank()
 RETURNS trigger
 LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO issue_slack_blanks (issue_id, channel, ts)
    VALUES (OLD.issue_id, OLD.channel, OLD.ts)
    ON CONFLICT (issue_id) DO NOTHING;
    RETURN OLD;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION issue_blocked(issue_id bigint, status text)
 RETURNS boolean
 LANGUAGE sql
 STABLE
AS $$
    SELECT status IN ('open', 'in_progress', 'needs_info')
       AND EXISTS (SELECT 1 FROM issue_blocker_states s WHERE s.issue_id = $1 AND s.active)
$$;
-- +goose StatementEnd

CREATE TRIGGER issue_attachments_queue_blob_purge AFTER DELETE ON issue_attachments FOR EACH ROW EXECUTE FUNCTION queue_issue_attachment_blob_purge();

CREATE TRIGGER issue_slack_messages_queue_blank AFTER DELETE ON issue_slack_messages FOR EACH ROW EXECUTE FUNCTION queue_issue_slack_blank();

CREATE TRIGGER issues_reopen_orphaned_duplicates AFTER DELETE ON issues FOR EACH STATEMENT EXECUTE FUNCTION reopen_orphaned_issue_duplicates();

ALTER TABLE ONLY issue_attachments
    ADD CONSTRAINT issue_attachments_comment_id_fkey FOREIGN KEY (comment_id) REFERENCES issue_comments(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_attachments
    ADD CONSTRAINT issue_attachments_issue_id_fkey FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_blockers
    ADD CONSTRAINT issue_blockers_added_by_fkey FOREIGN KEY (added_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY issue_blockers
    ADD CONSTRAINT issue_blockers_blocking_issue_id_fkey FOREIGN KEY (blocking_issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_blockers
    ADD CONSTRAINT issue_blockers_issue_id_fkey FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_captures
    ADD CONSTRAINT issue_captures_issue_id_fkey FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_comments
    ADD CONSTRAINT issue_comments_author_id_fkey FOREIGN KEY (author_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY issue_comments
    ADD CONSTRAINT issue_comments_issue_id_fkey FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_comments
    ADD CONSTRAINT issue_comments_reply_to_id_fkey FOREIGN KEY (reply_to_id) REFERENCES issue_comments(id) ON DELETE SET NULL;

ALTER TABLE ONLY issue_edits
    ADD CONSTRAINT issue_edits_comment_id_fkey FOREIGN KEY (comment_id) REFERENCES issue_comments(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_edits
    ADD CONSTRAINT issue_edits_texts_removed_by_fkey FOREIGN KEY (texts_removed_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY issue_slack_messages
    ADD CONSTRAINT issue_slack_messages_issue_id_fkey FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_watchers
    ADD CONSTRAINT issue_watchers_added_by_fkey FOREIGN KEY (added_by) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY issue_watchers
    ADD CONSTRAINT issue_watchers_issue_id_fkey FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE;

ALTER TABLE ONLY issue_watchers
    ADD CONSTRAINT issue_watchers_user_id_fkey FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY issues
    ADD CONSTRAINT issues_assignee_id_fkey FOREIGN KEY (assignee_id) REFERENCES users(id) ON DELETE SET NULL;

ALTER TABLE ONLY issues
    ADD CONSTRAINT issues_duplicate_of_id_fkey FOREIGN KEY (duplicate_of_id) REFERENCES issues(id) ON DELETE SET NULL;

ALTER TABLE ONLY issues
    ADD CONSTRAINT issues_reporter_id_fkey FOREIGN KEY (reporter_id) REFERENCES users(id) ON DELETE CASCADE;

ALTER TABLE ONLY issues
    ADD CONSTRAINT issues_tenant_id_fkey FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE CASCADE;
