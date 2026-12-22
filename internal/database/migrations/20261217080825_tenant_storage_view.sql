-- +goose Up
-- Every statement also runs on a database that has these objects already:
-- some recorded this file under another version.
-- The bytes an organization stores now: the files of its live projects and
-- the MadCap Flare project zips of their live packages. The plan's storage
-- check, the Usage page and the daily usage rows all read it, so they agree.
CREATE OR REPLACE VIEW tenant_storage AS
SELECT tn.id AS tenant_id,
       (COALESCE((SELECT sum(f.size_bytes)
                  FROM projects pr
                  JOIN files f ON f.project_id = pr.id
                  WHERE pr.tenant_id = tn.id AND pr.deleted_at IS NULL), 0)
        + COALESCE((SELECT sum(fp.size_bytes)
                    FROM projects pr
                    JOIN flare_packages fp ON fp.project_id = pr.id AND fp.deleted_at IS NULL
                    WHERE pr.tenant_id = tn.id AND pr.deleted_at IS NULL), 0))::bigint AS storage_bytes
FROM tenants tn;

-- +goose Down
DROP VIEW tenant_storage;
