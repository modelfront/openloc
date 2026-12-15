-- +goose Up
-- store_signed_sha256: the zip the Store mark was decided for. When it
-- differs from sha256 the mark is not decided, and the server decides it
-- once from the zip's signature. A developer-signed custom row without the
-- mark may carry the Store's signature at a lower trust level, so it starts
-- undecided.
-- deploy-safe: a new nullable column; the old code neither reads nor writes it.
ALTER TABLE extensions ADD COLUMN store_signed_sha256 text;
UPDATE extensions SET store_signed_sha256 = sha256 WHERE store_signed OR developer_key IS NULL;

-- +goose Down
ALTER TABLE extensions DROP COLUMN store_signed_sha256;
