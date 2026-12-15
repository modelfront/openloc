-- +goose Up
-- +goose StatementBegin

-- Which steps of the client org's step library a person or a vendor org may
-- take. A row names a person in an org (user_id, the membership's tenant_id)
-- or a vendor org (vendor_tenant_id, its client's tenant_id), never both. No
-- rows means any step. These are link rows: a replace hard-deletes them.
CREATE TABLE assignee_step_limits (
    tenant_id          bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id            bigint,
    vendor_tenant_id   bigint REFERENCES tenants(id) ON DELETE CASCADE,
    step_definition_id bigint NOT NULL REFERENCES step_definitions(id) ON DELETE CASCADE,
    created_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT assignee_step_limits_one_owner CHECK ((user_id IS NULL) <> (vendor_tenant_id IS NULL)),
    CONSTRAINT assignee_step_limits_membership_fkey FOREIGN KEY (user_id, tenant_id)
        REFERENCES memberships (user_id, tenant_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_assignee_step_limits_user
    ON assignee_step_limits (tenant_id, user_id, step_definition_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX idx_assignee_step_limits_vendor
    ON assignee_step_limits (tenant_id, vendor_tenant_id, step_definition_id) WHERE vendor_tenant_id IS NOT NULL;
CREATE INDEX idx_assignee_step_limits_definition ON assignee_step_limits (step_definition_id);
CREATE INDEX idx_assignee_step_limits_vendor_org ON assignee_step_limits (vendor_tenant_id) WHERE vendor_tenant_id IS NOT NULL;

-- Which values of the client org's Domain label a person or a vendor org may
-- work on. Same owner rule as assignee_step_limits; no rows means any domain.
CREATE TABLE assignee_domain_limits (
    tenant_id        bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id          bigint,
    vendor_tenant_id bigint REFERENCES tenants(id) ON DELETE CASCADE,
    label_value_id   bigint NOT NULL REFERENCES label_values(id) ON DELETE CASCADE,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT assignee_domain_limits_one_owner CHECK ((user_id IS NULL) <> (vendor_tenant_id IS NULL)),
    CONSTRAINT assignee_domain_limits_membership_fkey FOREIGN KEY (user_id, tenant_id)
        REFERENCES memberships (user_id, tenant_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_assignee_domain_limits_user
    ON assignee_domain_limits (tenant_id, user_id, label_value_id) WHERE user_id IS NOT NULL;
CREATE UNIQUE INDEX idx_assignee_domain_limits_vendor
    ON assignee_domain_limits (tenant_id, vendor_tenant_id, label_value_id) WHERE vendor_tenant_id IS NOT NULL;
CREATE INDEX idx_assignee_domain_limits_value ON assignee_domain_limits (label_value_id);
CREATE INDEX idx_assignee_domain_limits_vendor_org ON assignee_domain_limits (vendor_tenant_id) WHERE vendor_tenant_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS assignee_domain_limits;
DROP TABLE IF EXISTS assignee_step_limits;
-- +goose StatementEnd
