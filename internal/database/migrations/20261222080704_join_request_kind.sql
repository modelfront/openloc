-- +goose Up
-- What the person asks for: a place in the team, or the translation portal.
-- One row per person and organization holds the newest request;
-- other_kind_requested_at is when they last asked for the other kind, so each
-- kind tells the admins at most once a day.
ALTER TABLE org_join_requests
    ADD COLUMN kind text NOT NULL DEFAULT 'team' CONSTRAINT org_join_requests_kind CHECK (kind IN ('team', 'portal')),
    ADD COLUMN other_kind_requested_at timestamptz;

-- +goose Down
ALTER TABLE org_join_requests DROP COLUMN other_kind_requested_at, DROP COLUMN kind;
