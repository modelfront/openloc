-- +goose Up
-- Vendor work the client sees as the vendor's.
--
-- The vendor org a person wrote a row for, so the client sees the vendor's
-- name on it and never the person, like translation_history.vendor_tenant_id.
-- Set when the row is written by a request acting for a vendor; no foreign key,
-- so the mark holds after the member leaves or the vendor org is deleted.
-- Adding a column with no default only touches the catalog. No backfill: no
-- vendor member could write these rows before vendor work shipped.
ALTER TABLE segment_comments ADD COLUMN vendor_tenant_id bigint;
ALTER TABLE translation_holds ADD COLUMN vendor_tenant_id bigint;
ALTER TABLE qa_results ADD COLUMN ignored_by_vendor_tenant_id bigint;
ALTER TABLE term_concept
    ADD COLUMN created_by_vendor_tenant_id bigint,
    ADD COLUMN updated_by_vendor_tenant_id bigint;
ALTER TABLE term
    ADD COLUMN created_by_vendor_tenant_id bigint,
    ADD COLUMN updated_by_vendor_tenant_id bigint;

-- An analysis a vendor org ran on its own jobs of the client's project: the
-- vendor's alone, never listed to the client. tenant_id stays the client's,
-- whose data the worker reads. Gone with the vendor org.
ALTER TABLE analyses ADD COLUMN vendor_tenant_id bigint REFERENCES tenants(id) ON DELETE CASCADE;
CREATE INDEX analyses_vendor_project_idx ON analyses (vendor_tenant_id, project_id) WHERE vendor_tenant_id IS NOT NULL;

-- +goose Down
-- Without the column a vendor's analysis would read as the client's own:
-- delete it from the client's view first.
UPDATE analyses SET deleted_at = now() WHERE vendor_tenant_id IS NOT NULL AND deleted_at IS NULL;
DROP INDEX IF EXISTS analyses_vendor_project_idx;
ALTER TABLE analyses DROP COLUMN IF EXISTS vendor_tenant_id;
ALTER TABLE term
    DROP COLUMN IF EXISTS created_by_vendor_tenant_id,
    DROP COLUMN IF EXISTS updated_by_vendor_tenant_id;
ALTER TABLE term_concept
    DROP COLUMN IF EXISTS created_by_vendor_tenant_id,
    DROP COLUMN IF EXISTS updated_by_vendor_tenant_id;
ALTER TABLE qa_results DROP COLUMN IF EXISTS ignored_by_vendor_tenant_id;
ALTER TABLE translation_holds DROP COLUMN IF EXISTS vendor_tenant_id;
ALTER TABLE segment_comments DROP COLUMN IF EXISTS vendor_tenant_id;
