-- +goose Up
-- +goose StatementBegin

-- Whether the manager-run "Save to TM" action also writes segments an AI step
-- approved (status auto_approved). Off by default: machine-approved text in a
-- TM degrades later matches. Job completion never writes them either way.
ALTER TABLE settings_profiles
  ADD COLUMN tm_save_auto_approved boolean NOT NULL DEFAULT false;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE settings_profiles DROP COLUMN IF EXISTS tm_save_auto_approved;
-- +goose StatementEnd
