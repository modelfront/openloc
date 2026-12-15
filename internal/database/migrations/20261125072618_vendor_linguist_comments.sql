-- +goose Up
-- A client's switch for one of its vendor orgs: on, the vendor's linguists
-- may write comments the client reads (reply in a thread the client reads,
-- share a thread). Off, only the vendor's admins and project managers may;
-- what a linguist writes stays with the vendor. Set by the client's owners
-- and admins on its Vendors list. Meaningful on a vendor org's row only. Off
-- by default. A constant default only touches the catalog.
ALTER TABLE tenants
    ADD COLUMN linguist_comments_allowed boolean NOT NULL DEFAULT false;

-- A reply only its author's vendor reads, in a thread others read too: what
-- a vendor's linguist writes in a thread the client reads while the switch
-- above is off. Meaningful on a reply written for a vendor
-- (vendor_tenant_id set). A constant default only touches the catalog.
-- deploy-safe: a row written without the column is read by everyone who reads its thread, as every reply is on the code that does not know it.
ALTER TABLE segment_comments
    ADD COLUMN vendor_only boolean NOT NULL DEFAULT false;

-- Whether a viewer reads one comment: its thread is visible to them
-- (segment_comment_thread_visible), and the comment is not one only another
-- vendor's people read. p_viewer_vendor is the vendor the viewer acts for,
-- NULL for the client's own people.
-- +goose StatementBegin
CREATE FUNCTION segment_comment_visible(p_thread_vendor bigint, p_shared_at timestamptz,
                                        p_comment_vendor bigint, p_vendor_only boolean, p_viewer_vendor bigint)
RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
  SELECT segment_comment_thread_visible(p_thread_vendor, p_shared_at, p_viewer_vendor)
     AND (NOT p_vendor_only OR p_comment_vendor IS NOT DISTINCT FROM p_viewer_vendor)
$$;
-- +goose StatementEnd

-- A deleted first comment stays in its thread, as a placeholder, while the
-- thread has a live reply the viewer reads.
-- +goose StatementBegin
CREATE FUNCTION segment_comment_has_live_reply(p_comment_id bigint, p_viewer_vendor bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT EXISTS (
    SELECT 1 FROM segment_comments r
    WHERE r.parent_id = p_comment_id AND r.deleted_at IS NULL
      AND (NOT r.vendor_only OR r.vendor_tenant_id IS NOT DISTINCT FROM p_viewer_vendor)
  )
$$;
-- +goose StatementEnd

-- +goose Down
-- Without the column every reader of a thread reads all its replies. The
-- replies only a vendor reads are soft-deleted first, so that they do not
-- become the client's to read; they stay deleted when Up runs again.
UPDATE segment_comments SET deleted_at = now(), updated_at = now()
WHERE vendor_only AND deleted_at IS NULL;
DROP FUNCTION segment_comment_has_live_reply(bigint, bigint);
DROP FUNCTION segment_comment_visible(bigint, timestamptz, bigint, boolean, bigint);
ALTER TABLE segment_comments
    DROP COLUMN vendor_only;
ALTER TABLE tenants
    DROP COLUMN linguist_comments_allowed;
