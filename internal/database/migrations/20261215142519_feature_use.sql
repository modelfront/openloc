-- +goose Up
-- Feature use, for the Store report (always on a shared server, on any other
-- while the organization's feature use setting is on): how many successful calls each
-- organization made to each feature on a UTC day. Counts only; the feature
-- names are a fixed list in internal/featureuse.
CREATE TABLE feature_use_daily (
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day       date   NOT NULL,
    feature   text   NOT NULL,
    uses      bigint NOT NULL CHECK (uses > 0),
    PRIMARY KEY (tenant_id, day, feature)
);
-- The report reads one day of every organization.
CREATE INDEX idx_feature_use_daily_day ON feature_use_daily (day);

-- The people with at least one counted call on a UTC day, to count the
-- organization's active users. Every daily run deletes the rows older than
-- the day before the usage day, whatever the Store answers; a report the
-- Store takes deletes the days before its usage day.
CREATE TABLE feature_active_users (
    tenant_id bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    day       date   NOT NULL,
    user_id   bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (tenant_id, day, user_id)
);
-- The cleanup deletes by day; erasing a person deletes by user.
CREATE INDEX idx_feature_active_users_day ON feature_active_users (day);
CREATE INDEX idx_feature_active_users_user ON feature_active_users (user_id);

-- +goose Down
DROP TABLE feature_active_users;
DROP TABLE feature_use_daily;
