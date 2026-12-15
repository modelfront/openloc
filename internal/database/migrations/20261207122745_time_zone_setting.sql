-- +goose Up
-- The time zone the app writes dates and times in: 'auto' follows the
-- browser's zone, anything else is an IANA name the server checked. The
-- organization sets the default; a person may override it for themselves
-- (NULL on users = follow the organization they are in).
ALTER TABLE tenants
    ADD COLUMN time_zone text NOT NULL DEFAULT 'auto'
        CONSTRAINT tenants_time_zone_check CHECK (char_length(time_zone) BETWEEN 1 AND 64);

ALTER TABLE users
    ADD COLUMN time_zone text
        CONSTRAINT users_time_zone_check CHECK (char_length(time_zone) BETWEEN 1 AND 64);

-- +goose Down
ALTER TABLE users DROP COLUMN time_zone;
ALTER TABLE tenants DROP COLUMN time_zone;
