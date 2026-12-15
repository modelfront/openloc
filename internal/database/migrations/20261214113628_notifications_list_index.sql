-- +goose NO TRANSACTION
-- +goose Up
-- The indexes ListNotifications and ListUnreadNotifications page by: one
-- member's notifications in one organization, newest id first. Without them
-- a page reads every row of the member's, or walks the whole table.
--
-- CONCURRENTLY builds an index while reads and writes go on, outside a
-- transaction. A failed concurrent build leaves an invalid index behind, so
-- each is dropped first: a re-run builds it again.
DROP INDEX CONCURRENTLY IF EXISTS idx_notifications_user_tenant_id;
CREATE INDEX CONCURRENTLY idx_notifications_user_tenant_id
    ON notifications (user_id, tenant_id, id DESC);

DROP INDEX CONCURRENTLY IF EXISTS idx_notifications_user_tenant_unread_id;
CREATE INDEX CONCURRENTLY idx_notifications_user_tenant_unread_id
    ON notifications (user_id, tenant_id, id DESC) WHERE read = false;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_notifications_user_tenant_unread_id;
DROP INDEX CONCURRENTLY IF EXISTS idx_notifications_user_tenant_id;
