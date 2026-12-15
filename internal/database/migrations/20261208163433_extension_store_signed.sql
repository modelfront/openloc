-- +goose Up
-- store_signed: the zip carries the Store's counter-signature and no
-- pre-installed mark. Such an integration runs only while this server's
-- Store access holds, whatever its trust level shows.
-- deploy-safe: a new column with a default; the old code neither reads nor writes it.
ALTER TABLE extensions ADD COLUMN store_signed boolean NOT NULL DEFAULT false;
UPDATE extensions SET store_signed = true WHERE tier <> 'sideloaded';

-- +goose Down
ALTER TABLE extensions DROP COLUMN store_signed;
