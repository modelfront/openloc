-- +goose Up
-- A person changes their own email after proving the new address. A session
-- issued before email_changed_at is refused, as one issued before
-- password_changed_at.
ALTER TABLE users ADD COLUMN email_changed_at timestamptz;

-- The change disables every membership ('email_changed') until someone in
-- the org enables it; previous_email is the address the org knew, shown to
-- whoever enables, and cleared on enable.
-- deploy-safe: the old code never writes 'email_changed' and ignores the new column.
ALTER TABLE memberships DROP CONSTRAINT memberships_disabled_reason_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_disabled_reason_check
    CHECK (disabled_reason IN ('inactive', 'offboarded', 'email_changed'));
ALTER TABLE memberships ADD COLUMN previous_email text;

-- One-hour links that prove the new address. token_hash is SHA-256 hex of the
-- raw token; the plaintext is emailed once and never stored.
CREATE TABLE email_change_tokens (
    id          bigserial PRIMARY KEY,
    user_id     bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    new_email   text NOT NULL,
    token_hash  text NOT NULL UNIQUE,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX email_change_tokens_user_id_idx ON email_change_tokens (user_id);

-- +goose Down
-- Refused while a membership waits to be enabled after an email change: the
-- code before this migration has no rule to enable it (no role ranks above an
-- owner), and enabling it here would skip the check of the new address. Enable
-- or disable those members in the app first.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM memberships WHERE disabled_reason = 'email_changed') THEN
        RAISE EXCEPTION 'memberships are waiting to be enabled after an email change: enable or disable them in the app first';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE email_change_tokens;
ALTER TABLE memberships DROP COLUMN previous_email;
ALTER TABLE memberships DROP CONSTRAINT memberships_disabled_reason_check;
ALTER TABLE memberships ADD CONSTRAINT memberships_disabled_reason_check
    CHECK (disabled_reason IN ('inactive', 'offboarded'));
ALTER TABLE users DROP COLUMN email_changed_at;
