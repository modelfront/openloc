-- +goose Up
-- A thread that a vendor's member starts is that vendor's own until one of
-- its people shares it with the client. shared_at lives on a thread's first
-- comment and counts only where vendor_tenant_id is set: NULL there means
-- internal to that vendor, a time means shared since then. Replies follow
-- their thread.
--
-- The default makes a row written without the column shared: every thread
-- that exists when this runs, which the client already reads, and the threads
-- a server that does not know the column writes. An internal thread is
-- written with an explicit NULL. now() is not volatile, so the default only
-- touches the catalog.
ALTER TABLE segment_comments ADD COLUMN shared_at timestamptz DEFAULT now();

-- Whether a viewer sees a thread, from its first comment's vendor and shared
-- time: any thread a vendor did not start, any shared one, and a vendor's own.
-- p_viewer_vendor is the vendor the viewer acts for, NULL for the client's
-- own people.
-- +goose StatementBegin
CREATE FUNCTION segment_comment_thread_visible(p_thread_vendor bigint, p_shared_at timestamptz, p_viewer_vendor bigint)
RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
  SELECT p_thread_vendor IS NULL OR p_shared_at IS NOT NULL
      OR p_thread_vendor IS NOT DISTINCT FROM p_viewer_vendor
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION segment_comment_thread_visible(bigint, timestamptz, bigint);
ALTER TABLE segment_comments DROP COLUMN shared_at;
