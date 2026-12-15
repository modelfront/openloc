-- +goose Up
-- True for an organization being deleted, and for the test or vendor
-- organization of one: it goes with its parent. A platform admin's delete with
-- its people counts no such organization as one a person stays for.
-- +goose StatementBegin
CREATE FUNCTION tenant_being_deleted(org_id bigint) RETURNS boolean
LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM tenants t
        WHERE t.id = org_id AND (t.status = 'deleting' OR EXISTS (
            SELECT 1 FROM tenants p
            WHERE p.id IN (t.test_of, t.client_tenant_id) AND p.status = 'deleting'
        ))
    )
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS tenant_being_deleted(bigint);
