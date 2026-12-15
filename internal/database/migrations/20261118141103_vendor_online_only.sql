-- +goose Up
-- A client's switch for one of its vendor orgs: on, the vendor's people work
-- the client's tasks online only, in the CAT editor. No file leaves the app:
-- no download of the source, the translated file, a bilingual XLIFF or the QA
-- report, no XLIFF re-import, no MCP export tool. Set by the client's owners
-- and admins on its Vendors list, read on every request of the vendor org
-- (the tenant gate). Meaningful on a vendor org's row only. Off by default.
-- A constant default only touches the catalog.
ALTER TABLE tenants
    ADD COLUMN online_only boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE tenants
    DROP COLUMN online_only;
