-- +goose Up
-- How the app writes dates and times. 'auto' follows the browser's locale.
-- The organization sets the default; a person may override it for themselves
-- (NULL on users = follow the organization they are in).
ALTER TABLE tenants
    ADD COLUMN date_format text NOT NULL DEFAULT 'auto'
        CONSTRAINT tenants_date_format_check CHECK (date_format IN ('auto', 'dmy', 'mdy', 'ymd')),
    ADD COLUMN time_format text NOT NULL DEFAULT 'auto'
        CONSTRAINT tenants_time_format_check CHECK (time_format IN ('auto', '24h', '12h'));

ALTER TABLE users
    ADD COLUMN date_format text
        CONSTRAINT users_date_format_check CHECK (date_format IN ('auto', 'dmy', 'mdy', 'ymd')),
    ADD COLUMN time_format text
        CONSTRAINT users_time_format_check CHECK (time_format IN ('auto', '24h', '12h'));

-- +goose Down
ALTER TABLE users DROP COLUMN time_format, DROP COLUMN date_format;
ALTER TABLE tenants DROP COLUMN time_format, DROP COLUMN date_format;
