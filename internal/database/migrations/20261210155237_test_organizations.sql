-- +goose Up
-- A test organization: one per organization, made on first use, for trying
-- OpenLoc. test_of is its organization. Its people are its organization's
-- people with the same roles: the trigger below copies every change of a
-- membership of the organization to the test organization.
ALTER TABLE tenants ADD COLUMN test_of bigint REFERENCES tenants(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX tenants_one_test ON tenants (test_of) WHERE test_of IS NOT NULL;
ALTER TABLE tenants ADD CONSTRAINT tenants_test_is_customer CHECK (test_of IS NULL OR kind = 'customer');

-- +goose StatementBegin
CREATE FUNCTION mirror_test_membership() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    -- Waits while a test organization is being made (EnsureTestOrg locks
    -- the organization's row FOR UPDATE), so the copy of the people and this
    -- change never miss each other. KEY SHARE: a plain update of the row
    -- does not wait.
    PERFORM 1 FROM tenants WHERE id = COALESCE(NEW.tenant_id, OLD.tenant_id) FOR KEY SHARE;
    IF TG_OP = 'DELETE' THEN
        DELETE FROM memberships m USING tenants t
        WHERE t.test_of = OLD.tenant_id AND m.tenant_id = t.id AND m.user_id = OLD.user_id;
        RETURN OLD;
    END IF;
    INSERT INTO memberships (user_id, tenant_id, role, extra_roles, portal_human, disabled_at, disabled_reason, joined_via)
    SELECT NEW.user_id, t.id, NEW.role, NEW.extra_roles, NEW.portal_human, NEW.disabled_at, NEW.disabled_reason, NEW.joined_via
    FROM tenants t WHERE t.test_of = NEW.tenant_id
    ON CONFLICT (user_id, tenant_id) DO UPDATE
    SET role = EXCLUDED.role, extra_roles = EXCLUDED.extra_roles, portal_human = EXCLUDED.portal_human,
        disabled_at = EXCLUDED.disabled_at, disabled_reason = EXCLUDED.disabled_reason;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER memberships_mirror_test
AFTER INSERT OR DELETE OR UPDATE OF role, extra_roles, portal_human, disabled_at, disabled_reason ON memberships
FOR EACH ROW EXECUTE FUNCTION mirror_test_membership();

-- The sign-in rules of an organization hold in its test organization too.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION sign_in_requirements(p_tenant_id bigint, p_user_id bigint) RETURNS text[]
LANGUAGE sql STABLE AS $$
    SELECT COALESCE(array_agg(DISTINCT r.requirement ORDER BY r.requirement), '{}')
    FROM tenants t
    JOIN memberships m ON m.tenant_id = t.id AND m.user_id = p_user_id
    JOIN sign_in_rules r ON r.deleted_at IS NULL
        AND r.tenant_id = COALESCE(t.client_tenant_id, t.test_of, t.id)
        AND (r.scope = 'org'
             OR (t.client_tenant_id IS NULL AND r.scope = 'team' AND m.role <> 'requester')
             OR (t.client_tenant_id IS NULL AND r.scope = 'customers' AND m.role = 'requester')
             OR (r.scope = 'vendor' AND r.vendor_tenant_id = t.id))
    WHERE t.id = p_tenant_id
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION sign_in_requirements(p_tenant_id bigint, p_user_id bigint) RETURNS text[]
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
DROP TRIGGER memberships_mirror_test ON memberships;
DROP FUNCTION mirror_test_membership();
DELETE FROM tenants WHERE test_of IS NOT NULL;
ALTER TABLE tenants DROP CONSTRAINT tenants_test_is_customer;
DROP INDEX tenants_one_test;
ALTER TABLE tenants DROP COLUMN test_of;
