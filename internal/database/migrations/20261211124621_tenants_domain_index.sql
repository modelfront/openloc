-- +goose Up
-- Every sign-in looks up the organization of the person's email domain.
CREATE INDEX tenants_domain_idx ON tenants (domain) WHERE domain IS NOT NULL;

-- +goose Down
DROP INDEX tenants_domain_idx;
