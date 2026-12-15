-- +goose Up
-- The organizations whose trial, given by staff in the Store, waits for an
-- owner or admin to start it. Each report's answer on a server we host and
-- share replaces the list.
CREATE TABLE shared_trial_waiting (
    tenant_id bigint PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE shared_trial_waiting;
