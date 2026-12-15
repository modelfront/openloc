-- +goose Up
-- translation_history.vendor_tenant_id: the vendor org whose member wrote the
-- row, so a client's dashboards show that work under the vendor's name and
-- never name the person. Decided once, when the row is written, so it holds
-- when the task later changes hands, the member leaves or the vendor org is
-- deleted: no foreign key, on purpose.
--
-- A write made while acting for a vendor passes it; otherwise a BEFORE INSERT
-- trigger fills it. The trigger fires after translation_history_set_tenant
-- (triggers of one kind run in name order), so NEW.tenant_id is the client's.
-- The row is the vendor's when its writer is a member of the vendor org that
-- holds the row's step, or else a member of one of the client's vendor orgs
-- and not of the client itself. Adding a column with no default only touches
-- the catalog. No backfill: no vendor member could write a client's
-- translation before this column.
ALTER TABLE translation_history ADD COLUMN vendor_tenant_id bigint;

-- +goose StatementBegin
CREATE FUNCTION translation_history_set_vendor() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.vendor_tenant_id IS NULL AND NEW.created_by IS NOT NULL THEN
        SELECT jsa.vendor_tenant_id INTO NEW.vendor_tenant_id
        FROM job_step_assignments jsa
        JOIN memberships m ON m.tenant_id = jsa.vendor_tenant_id AND m.user_id = NEW.created_by
        WHERE jsa.id = NEW.job_step_assignment_id;
        IF NEW.vendor_tenant_id IS NULL AND NOT EXISTS (
            SELECT 1 FROM memberships cm WHERE cm.user_id = NEW.created_by AND cm.tenant_id = NEW.tenant_id
        ) THEN
            SELECT v.id INTO NEW.vendor_tenant_id
            FROM memberships m
            JOIN tenants v ON v.id = m.tenant_id AND v.kind = 'vendor'
            WHERE m.user_id = NEW.created_by AND v.client_tenant_id = NEW.tenant_id
            ORDER BY v.id
            LIMIT 1;
        END IF;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TRIGGER translation_history_set_vendor
    BEFORE INSERT ON translation_history
    FOR EACH ROW EXECUTE FUNCTION translation_history_set_vendor();

-- +goose Down
DROP TRIGGER IF EXISTS translation_history_set_vendor ON translation_history;
DROP FUNCTION IF EXISTS translation_history_set_vendor();
ALTER TABLE translation_history DROP COLUMN IF EXISTS vendor_tenant_id;
