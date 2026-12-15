-- +goose Up
-- One row per organization that accepted the OpenLoc Integration Store
-- Terms: who, when, and the version shown. The first acceptance is kept; a
-- later version of the terms asks nothing again.
CREATE TABLE store_terms_acceptances (
    tenant_id     bigint PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    user_id       bigint REFERENCES users(id) ON DELETE SET NULL,
    terms_version text NOT NULL,
    accepted_at   timestamptz NOT NULL DEFAULT now()
);

-- The customer organizations that existed before the Store Terms step: the
-- first owner or admin who signs in accepts them before anyone gets in. An
-- organization made later accepts at its first key for a pre-installed
-- integration instead. Vendor organizations run no engines and the shared
-- demo organization has no owner of its own, so neither is listed.
CREATE TABLE store_terms_signin_required (
    tenant_id bigint PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE
);
INSERT INTO store_terms_signin_required (tenant_id)
SELECT id FROM tenants WHERE kind = 'customer';

-- +goose Down
DROP TABLE store_terms_signin_required;
DROP TABLE store_terms_acceptances;
