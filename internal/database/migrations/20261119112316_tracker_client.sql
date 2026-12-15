-- +goose Up
-- The issue tracker is a separate service this server calls. These tables
-- hold the client's side: where it is in the tracker's events feed, which
-- events it has told users about, and the membership changes still to send.

-- One row. events_after is the last event id read. refused_* is the
-- tracker's refusal of the instance key with that SHA-256: the server has no
-- tracker until the key changes or a call with it succeeds again.
CREATE TABLE tracker_client_state (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    events_after bigint NOT NULL DEFAULT 0 CHECK (events_after >= 0),
    refused_key_sha256 bytea,
    refused_code text CHECK (char_length(refused_code) <= 40),
    refused_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- An event users were told about: a repeat of it tells nobody again. Kept
-- 30 days, as long as the tracker keeps a read event.
CREATE TABLE tracker_event_receipts (
    event_id bigint PRIMARY KEY,
    received_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tracker_event_receipts_received_idx ON tracker_event_receipts (received_at);

-- Changes the tracker must hear of, sent in id order: a member's new role, a
-- member who left an org, an org deleted. No foreign keys: a row outlives
-- the org and the user it names.
CREATE TABLE tracker_outbox (
    id bigserial PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('member_role', 'member_removed', 'org_deleted')),
    tenant_id bigint NOT NULL,
    user_id bigint,
    role text,
    created_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    CHECK ((kind = 'org_deleted') = (user_id IS NULL)),
    CHECK ((kind = 'member_role') = (role IS NOT NULL))
);

-- Every path that changes a membership or deletes an org (the app, the MCP
-- server, the customer API, an org delete) writes the row, in its own
-- transaction.
-- +goose StatementBegin
CREATE FUNCTION tracker_outbox_membership() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        INSERT INTO tracker_outbox (kind, tenant_id, user_id) VALUES ('member_removed', OLD.tenant_id, OLD.user_id);
        RETURN OLD;
    END IF;
    INSERT INTO tracker_outbox (kind, tenant_id, user_id, role) VALUES ('member_role', NEW.tenant_id, NEW.user_id, NEW.role);
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION tracker_outbox_tenant() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO tracker_outbox (kind, tenant_id) VALUES ('org_deleted', OLD.id);
    RETURN OLD;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER memberships_tracker_role AFTER UPDATE OF role ON memberships
    FOR EACH ROW WHEN (OLD.role IS DISTINCT FROM NEW.role) EXECUTE FUNCTION tracker_outbox_membership();
CREATE TRIGGER memberships_tracker_removed AFTER DELETE ON memberships
    FOR EACH ROW EXECUTE FUNCTION tracker_outbox_membership();
CREATE TRIGGER tenants_tracker_deleted AFTER DELETE ON tenants
    FOR EACH ROW EXECUTE FUNCTION tracker_outbox_tenant();

-- +goose Down
DROP TRIGGER tenants_tracker_deleted ON tenants;
DROP TRIGGER memberships_tracker_removed ON memberships;
DROP TRIGGER memberships_tracker_role ON memberships;
DROP FUNCTION tracker_outbox_tenant();
DROP FUNCTION tracker_outbox_membership();
DROP TABLE tracker_outbox;
DROP TABLE tracker_event_receipts;
DROP TABLE tracker_client_state;
