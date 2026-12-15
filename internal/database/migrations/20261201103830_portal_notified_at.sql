-- +goose Up
-- When the customer of a portal request was told that every translation is
-- done or failed. Set once: a later edit or a file added afterwards sends no
-- second notice.
ALTER TABLE projects ADD COLUMN portal_notified_at timestamptz;
-- How many sends are storing files in the request right now. A send stores
-- its files one at a time, so the notice waits until none is open.
-- deploy-safe: a new column with a default; the code on master never reads it.
ALTER TABLE projects ADD COLUMN portal_sends_open integer NOT NULL DEFAULT 0;
-- When the latest send opened: a send whose process died never closes, and
-- the sweep closes it once it is far older than any send.
ALTER TABLE projects ADD COLUMN portal_send_opened_at timestamptz;

-- +goose Down
ALTER TABLE projects DROP COLUMN portal_send_opened_at;
ALTER TABLE projects DROP COLUMN portal_sends_open;
ALTER TABLE projects DROP COLUMN portal_notified_at;
