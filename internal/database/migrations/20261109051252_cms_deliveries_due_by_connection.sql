-- +goose Up
-- The delivery sweep starts from the connections whose connector is
-- installed and reads each one's due rows through this index, so the rows of
-- an uninstalled connector, which wait until it is uploaded again, are never
-- read. It replaces the index on next_attempt_at alone.
CREATE INDEX cms_deliveries_due_by_connection ON cms_deliveries (connection_id, next_attempt_at) WHERE status = 'pending';
DROP INDEX cms_deliveries_due;

-- +goose Down
CREATE INDEX cms_deliveries_due ON cms_deliveries (next_attempt_at) WHERE status = 'pending';
DROP INDEX cms_deliveries_due_by_connection;
