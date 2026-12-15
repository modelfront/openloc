-- +goose Up
-- A disabled member is shut out of the org: the tracker hears it as the
-- member leaving, so their open issue pages close. Enabled again, the member
-- is back with their role.
-- +goose StatementBegin
CREATE FUNCTION tracker_outbox_membership_disabled() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.disabled_at IS NOT NULL THEN
        INSERT INTO tracker_outbox (kind, tenant_id, user_id) VALUES ('member_removed', NEW.tenant_id, NEW.user_id);
    ELSE
        INSERT INTO tracker_outbox (kind, tenant_id, user_id, role) VALUES ('member_role', NEW.tenant_id, NEW.user_id, NEW.role);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- A role change while disabled waits for the enable, which sends the role.
DROP TRIGGER memberships_tracker_role ON memberships;
CREATE TRIGGER memberships_tracker_role AFTER UPDATE OF role ON memberships
    FOR EACH ROW WHEN (OLD.role IS DISTINCT FROM NEW.role AND NEW.disabled_at IS NULL)
    EXECUTE FUNCTION tracker_outbox_membership();

CREATE TRIGGER memberships_tracker_disabled AFTER UPDATE OF disabled_at ON memberships
    FOR EACH ROW WHEN ((OLD.disabled_at IS NULL) IS DISTINCT FROM (NEW.disabled_at IS NULL))
    EXECUTE FUNCTION tracker_outbox_membership_disabled();

-- +goose Down
DROP TRIGGER memberships_tracker_disabled ON memberships;
DROP TRIGGER memberships_tracker_role ON memberships;
CREATE TRIGGER memberships_tracker_role AFTER UPDATE OF role ON memberships
    FOR EACH ROW WHEN (OLD.role IS DISTINCT FROM NEW.role) EXECUTE FUNCTION tracker_outbox_membership();
DROP FUNCTION tracker_outbox_membership_disabled();
