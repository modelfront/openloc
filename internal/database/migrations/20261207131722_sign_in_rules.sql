-- +goose Up
-- Two-step sign-in with an authenticator app (TOTP). The secrets are
-- encrypted with AI_SECRETS_KEY. totp_pending_secret_encrypted holds a setup
-- that is not confirmed yet; totp_secret_encrypted and totp_enabled_at are
-- set together once the person enters a first code. totp_last_step is the
-- last 30-second step a code was accepted for, so one code works only once.
-- totp_failed_attempts counts wrong codes since the last right one; from the
-- fifth on, totp_locked_until refuses every code for a while (shared by every
-- server, so guessing a code takes years).
-- deploy-safe: the code on master never writes these new columns, so its rows keep both NULL and pass the CHECK.
ALTER TABLE users
    ADD COLUMN totp_secret_encrypted text,
    ADD COLUMN totp_pending_secret_encrypted text,
    ADD COLUMN totp_enabled_at timestamptz,
    ADD COLUMN totp_last_step bigint NOT NULL DEFAULT 0,
    ADD COLUMN totp_failed_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN totp_locked_until timestamptz,
    ADD CONSTRAINT users_totp_enabled_has_secret
        CHECK ((totp_enabled_at IS NULL) = (totp_secret_encrypted IS NULL));

-- One-time backup codes for two-step sign-in, stored as SHA-256 hashes.
-- A new set replaces the old one; turning two-step sign-in off removes them.
CREATE TABLE user_recovery_codes (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  text NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_recovery_codes_user_idx ON user_recovery_codes (user_id);

-- How people must sign in to reach an organization. tenant_id is the
-- organization that sets the rule (never a vendor org). scope: 'org' covers
-- everyone who reaches the organization, its vendor orgs' members included;
-- 'team' its members who are not customers; 'customers' its customers;
-- 'vendor' the members of one vendor org (vendor_tenant_id).
-- requirement: '2fa' (two-step sign-in, or Google or Microsoft), or one
-- sign-in provider: 'google' or 'microsoft'.
CREATE TABLE sign_in_rules (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id        bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    scope            text NOT NULL CHECK (scope IN ('org', 'team', 'customers', 'vendor')),
    vendor_tenant_id bigint REFERENCES tenants(id) ON DELETE CASCADE,
    requirement      text NOT NULL CHECK (requirement IN ('2fa', 'google', 'microsoft')),
    created_by       bigint REFERENCES users(id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz,
    CHECK ((scope = 'vendor') = (vendor_tenant_id IS NOT NULL))
);
CREATE UNIQUE INDEX sign_in_rules_scope_uniq
    ON sign_in_rules (tenant_id, scope, COALESCE(vendor_tenant_id, 0))
    WHERE deleted_at IS NULL;
CREATE INDEX sign_in_rules_vendor_idx
    ON sign_in_rules (vendor_tenant_id)
    WHERE deleted_at IS NULL AND vendor_tenant_id IS NOT NULL;

-- The requirements of the rules that cover a member of an organization (a
-- vendor org's member: its client's 'org' rule and the rule for that vendor
-- org), sorted, no duplicates; empty when none does or there is no
-- membership. The per-request tenant gate and the sign-in checks all read it.
-- +goose StatementBegin
CREATE FUNCTION sign_in_requirements(p_tenant_id bigint, p_user_id bigint) RETURNS text[]
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(array_agg(DISTINCT r.requirement ORDER BY r.requirement), '{}')
    FROM tenants t
    JOIN memberships m ON m.tenant_id = t.id AND m.user_id = p_user_id
    JOIN sign_in_rules r ON r.deleted_at IS NULL
        AND r.tenant_id = COALESCE(t.client_tenant_id, t.id)
        AND (r.scope = 'org'
             OR (t.client_tenant_id IS NULL AND r.scope = 'team' AND m.role <> 'requester')
             OR (t.client_tenant_id IS NULL AND r.scope = 'customers' AND m.role = 'requester')
             OR (r.scope = 'vendor' AND r.vendor_tenant_id = t.id))
    WHERE t.id = p_tenant_id
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION sign_in_requirements(bigint, bigint);
DROP TABLE sign_in_rules;
DROP TABLE user_recovery_codes;
ALTER TABLE users
    DROP CONSTRAINT users_totp_enabled_has_secret,
    DROP COLUMN totp_locked_until,
    DROP COLUMN totp_failed_attempts,
    DROP COLUMN totp_last_step,
    DROP COLUMN totp_enabled_at,
    DROP COLUMN totp_pending_secret_encrypted,
    DROP COLUMN totp_secret_encrypted;
