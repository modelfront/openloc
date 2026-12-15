-- +goose Up
-- When the user's session that approved a connected app began. A code and
-- every token pair of its family carry it, so a grant can be compared with
-- users.password_changed_at on the same clock as browser sessions. Existing
-- rows take their own creation time.
ALTER TABLE oauth_auth_codes ADD COLUMN granted_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE oauth_tokens ADD COLUMN granted_at timestamptz NOT NULL DEFAULT now();
UPDATE oauth_auth_codes SET granted_at = created_at;
UPDATE oauth_tokens SET granted_at = created_at;

-- +goose Down
ALTER TABLE oauth_tokens DROP COLUMN granted_at;
ALTER TABLE oauth_auth_codes DROP COLUMN granted_at;
