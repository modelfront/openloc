-- +goose Up
-- Comment threads. A comment with a parent_id is a reply; its parent is the
-- first comment of the thread, on the same translation (one level: a reply
-- never has replies). Only that first comment carries the thread's resolved
-- state. resolved_by NULL on a resolved thread means the system resolved it
-- (an AI remark whose translation was cleared while people discussed it).
-- resolved_by_vendor_tenant_id is the vendor the resolver acted for, like
-- vendor_tenant_id for the author: the client sees the vendor's name.
-- Columns with no default only touch the catalog.
ALTER TABLE segment_comments
    ADD COLUMN parent_id bigint,
    ADD COLUMN resolved_at timestamptz,
    ADD COLUMN resolved_by bigint,
    ADD COLUMN resolved_by_vendor_tenant_id bigint;

-- A thread may point at words of the segment: the side, where they were
-- (UTF-16 offsets into the plain text, inline tags counting as nothing, as the
-- editor counts them) and the words themselves. The text can change after the
-- comment, so a reader finds the words again by the quote; the offsets say
-- which of several copies.
ALTER TABLE segment_comments
    ADD COLUMN anchor_side text,
    ADD COLUMN anchor_start integer,
    ADD COLUMN anchor_end integer,
    ADD COLUMN anchor_quote text;

-- NOT VALID: checked on every new and changed row, without scanning the
-- table under this ALTER's lock (every existing row holds NULLs). The next
-- migration validates them and builds the parent index, without blocking
-- reads or writes.
-- deploy-safe: every column these constraints check is added above, so a pod
-- serving the release before this one writes NULL in all of them, and all four
-- constraints hold on such a row.
ALTER TABLE segment_comments
    ADD CONSTRAINT segment_comments_parent_fk
        FOREIGN KEY (parent_id) REFERENCES segment_comments(id) ON DELETE CASCADE NOT VALID,
    ADD CONSTRAINT segment_comments_resolved_by_fk
        FOREIGN KEY (resolved_by) REFERENCES users(id) NOT VALID,
    ADD CONSTRAINT segment_comments_resolved_on_thread
        CHECK (parent_id IS NULL OR resolved_at IS NULL) NOT VALID,
    ADD CONSTRAINT segment_comments_anchor CHECK (
        (anchor_side IS NULL AND anchor_start IS NULL AND anchor_end IS NULL AND anchor_quote IS NULL)
        OR (parent_id IS NULL AND anchor_side IN ('source', 'target')
            AND anchor_start >= 0 AND anchor_end > anchor_start AND anchor_quote <> '')) NOT VALID;

-- A deleted first comment stays in its thread, as a placeholder, while the
-- thread has a live reply: a thread is shown when its first comment is live
-- or this is true.
-- +goose StatementBegin
CREATE FUNCTION segment_comment_has_live_reply(p_comment_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT EXISTS (
    SELECT 1 FROM segment_comments r
    WHERE r.parent_id = p_comment_id AND r.deleted_at IS NULL
  )
$$;
-- +goose StatementEnd

-- Where a notification opens in the app (a path, as /projects/1/jobs/2/edit?seg=3),
-- for the events that point inside a page: a mention or a reply in a comment
-- thread opens the editor at the segment. NULL opens what reference_type names.
ALTER TABLE notifications ADD COLUMN link_path text;

-- One email mute for comments: a mention, and a reply in a thread the person
-- wrote in. A constant default only touches the catalog.
ALTER TABLE notification_preferences ADD COLUMN email_comments boolean NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE notification_preferences DROP COLUMN IF EXISTS email_comments;
ALTER TABLE notifications DROP COLUMN IF EXISTS link_path;
-- Replies become standalone comments; resolved threads read as open.
DROP FUNCTION IF EXISTS segment_comment_has_live_reply(bigint);
ALTER TABLE segment_comments
    DROP CONSTRAINT IF EXISTS segment_comments_anchor,
    DROP CONSTRAINT IF EXISTS segment_comments_resolved_by_fk,
    DROP CONSTRAINT IF EXISTS segment_comments_parent_fk,
    DROP COLUMN IF EXISTS anchor_quote,
    DROP COLUMN IF EXISTS anchor_end,
    DROP COLUMN IF EXISTS anchor_start,
    DROP COLUMN IF EXISTS anchor_side,
    DROP CONSTRAINT IF EXISTS segment_comments_resolved_on_thread,
    DROP COLUMN IF EXISTS resolved_by_vendor_tenant_id,
    DROP COLUMN IF EXISTS resolved_by,
    DROP COLUMN IF EXISTS resolved_at,
    DROP COLUMN IF EXISTS parent_id;
