-- +goose Up
-- An organization accepts the Store Terms by a link to the Store's page; the
-- server records the version only when it knows one, else terms_version is
-- NULL. Older rows keep the version they name.
-- deploy-safe: the old code still writes a version; it reads a row without one as not accepted, which only asks again until the rollout ends.
ALTER TABLE store_terms_acceptances ALTER COLUMN terms_version DROP NOT NULL;

-- +goose Down
UPDATE store_terms_acceptances SET terms_version = 'unknown' WHERE terms_version IS NULL;
ALTER TABLE store_terms_acceptances ALTER COLUMN terms_version SET NOT NULL;
