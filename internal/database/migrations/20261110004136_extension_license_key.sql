-- +goose Up
-- An extension's optional license key, filled into its requests through
-- {{secret.license_key}}. Encrypted like the key or token next to it; NULL
-- when none is saved.
ALTER TABLE ai_vendor_tokens ADD COLUMN license_key_encrypted text;
ALTER TABLE cms_connections ADD COLUMN license_key_encrypted text;

-- +goose Down
ALTER TABLE cms_connections DROP COLUMN license_key_encrypted;
ALTER TABLE ai_vendor_tokens DROP COLUMN license_key_encrypted;
