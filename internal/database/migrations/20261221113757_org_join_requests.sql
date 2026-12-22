-- +goose Up
-- A person whose email domain already has an organization asks its owners and
-- admins to invite them. One row per person and organization; asking again
-- renews requested_at. An admin's dismiss sets dismissed_at.
CREATE TABLE org_join_requests (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    requested_at timestamptz NOT NULL DEFAULT now(),
    dismissed_at timestamptz,
    CONSTRAINT org_join_requests_tenant_user UNIQUE (tenant_id, user_id)
);
CREATE INDEX idx_org_join_requests_user ON org_join_requests (user_id);
-- The admins' notices name the person: they go with the request, when the
-- person is erased or joins.
CREATE TRIGGER cleanup_join_request_notifications BEFORE DELETE ON org_join_requests
    FOR EACH ROW EXECUTE FUNCTION cleanup_notifications_on_delete('join_request');

-- A request is answered once the person joins the organization, whichever
-- way they join (an invite, the email domain, a move to the team), so a
-- member removed later starts with no request.
-- +goose StatementBegin
CREATE FUNCTION close_join_request_on_membership() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    DELETE FROM org_join_requests WHERE tenant_id = NEW.tenant_id AND user_id = NEW.user_id;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER close_join_request_on_membership AFTER INSERT ON memberships
    FOR EACH ROW EXECUTE FUNCTION close_join_request_on_membership();

-- +goose Down
DROP TRIGGER close_join_request_on_membership ON memberships;
DROP FUNCTION close_join_request_on_membership();
DROP TABLE org_join_requests;
