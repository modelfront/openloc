-- +goose Up
-- A content connection is made with a pasted secret ('key') or by signing in
-- to the vendor ('sign_in'): then token_encrypted holds the refresh token,
-- sign_in_login the sign-in address it came from, token_renewed_at the last
-- renewal (the daily keep-alive renews old ones), and sign_in_lost_at when
-- the vendor stopped accepting it.
ALTER TABLE cms_connections
    ADD COLUMN auth_kind text NOT NULL DEFAULT 'key' CHECK (auth_kind IN ('key', 'sign_in')),
    ADD COLUMN sign_in_login text NOT NULL DEFAULT '',
    ADD COLUMN token_renewed_at timestamptz,
    ADD COLUMN sign_in_lost_at timestamptz;

-- One sign-in in progress: the admin's form waits here until the vendor sends
-- the browser back. state_hash is the SHA-256 of the state sent to the
-- vendor; a row is used once and lives ten minutes.
CREATE TABLE cms_sign_in_states (
    state_hash text PRIMARY KEY,
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    ext_id text NOT NULL,
    connection_id bigint REFERENCES cms_connections(id) ON DELETE CASCADE,
    draft jsonb NOT NULL DEFAULT '{}'::jsonb,
    login text NOT NULL,
    verifier_encrypted text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX idx_cms_sign_in_states_tenant ON cms_sign_in_states (tenant_id);
CREATE INDEX idx_cms_sign_in_states_user ON cms_sign_in_states (user_id);
CREATE INDEX idx_cms_sign_in_states_connection ON cms_sign_in_states (connection_id);

-- +goose Down
DROP TABLE cms_sign_in_states;
ALTER TABLE cms_connections
    DROP COLUMN sign_in_lost_at,
    DROP COLUMN token_renewed_at,
    DROP COLUMN sign_in_login,
    DROP COLUMN auth_kind;
