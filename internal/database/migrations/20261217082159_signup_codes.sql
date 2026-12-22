-- +goose Up
-- A sign-up waiting for its emailed code: one row per address. request_hash
-- ties it to the browser that asked. A new request replaces it after the
-- wait; the right code deletes it; too many wrong codes lock it until it
-- expires; the sweep deletes it once expired.
CREATE TABLE signup_codes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email text NOT NULL UNIQUE,
    code_hash text NOT NULL,
    request_hash text NOT NULL,
    -- Empty for an address that already has an account: no account is made.
    password_hash text NOT NULL,
    name text NOT NULL,
    failed_attempts integer NOT NULL DEFAULT 0,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE INDEX idx_signup_codes_expires_at ON signup_codes (expires_at);

-- One row per wrong sign-up code, by email domain, so guessing is capped per
-- domain over a day whatever the addresses tried. The sweep deletes rows
-- older than a day.
CREATE TABLE signup_code_failures (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    domain text NOT NULL,
    created_at timestamp with time zone NOT NULL DEFAULT now()
);

CREATE INDEX idx_signup_code_failures_domain_created_at ON signup_code_failures (domain, created_at);
CREATE INDEX idx_signup_code_failures_created_at ON signup_code_failures (created_at);

-- +goose Down
DROP TABLE signup_code_failures;
DROP TABLE signup_codes;
