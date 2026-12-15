-- +goose Up
-- The saved Store connection gets its first state when it has none.
INSERT INTO app_store_access_history (instance_id, state, since)
SELECT c.instance_id, 'active', c.connected_at
FROM app_store_connection c
WHERE NOT EXISTS (SELECT 1 FROM app_store_access_history h WHERE h.instance_id = c.instance_id);

-- +goose Down
-- The history is append-only, and the row does no harm. A second Up adds none.
SELECT 1;
