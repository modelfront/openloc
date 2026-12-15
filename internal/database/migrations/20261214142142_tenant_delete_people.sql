-- +goose Up
-- The people whose accounts go with a deleted organization
-- (internal/usererase): listed when the delete starts, while their
-- memberships still say who they are, and erased one by one once the
-- organization's row is gone. tenant_id has no foreign key: the rows outlive
-- that row until each person is erased or kept.
CREATE TABLE tenant_delete_people (
    tenant_id bigint NOT NULL,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (tenant_id, user_id)
);
CREATE INDEX tenant_delete_people_user ON tenant_delete_people (user_id);

-- +goose Down
DROP TABLE tenant_delete_people;
