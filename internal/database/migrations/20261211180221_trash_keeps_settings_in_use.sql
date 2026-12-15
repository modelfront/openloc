-- +goose Up
-- A project in Trash still uses its settings: the in-use checks of shared
-- resources (TMs, MT and AI routers, QA profiles, TM profiles) count it, so
-- nothing it uses is deleted before it is restored or purged.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION settings_profile_live(profile_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT NOT EXISTS (
        SELECT 1 FROM projects
        WHERE settings_profile_id = profile_id AND deleted_at IS NOT NULL
          AND (purge_after IS NULL OR purge_after <= now())
    )
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION settings_profile_live(profile_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT NOT EXISTS (
        SELECT 1 FROM projects
        WHERE settings_profile_id = profile_id AND deleted_at IS NOT NULL
    )
$$;
-- +goose StatementEnd
