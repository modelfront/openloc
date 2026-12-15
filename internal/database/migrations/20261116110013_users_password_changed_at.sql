-- +goose Up
-- When the user last set a password. A session token issued before it is
-- refused, so a password reset ends every other session.
ALTER TABLE users ADD COLUMN password_changed_at timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN password_changed_at;
