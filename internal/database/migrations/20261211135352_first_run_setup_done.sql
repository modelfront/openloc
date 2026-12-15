-- +goose Up
-- A server is set up once its first organization exists, and stays set up
-- when that organization is deleted later: the first-run setup page must not
-- open again on a server that still has accounts and settings. One row at
-- most; a trigger writes it on the first organization from any path (the
-- setup page, create-org, sign-up, seed). The shared demo organization does
-- not count.
CREATE TABLE first_run_setup_done (
    id boolean PRIMARY KEY DEFAULT true CHECK (id),
    done_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO first_run_setup_done (id)
SELECT true WHERE EXISTS (SELECT 1 FROM tenants WHERE kind <> 'demo');

-- +goose StatementBegin
CREATE FUNCTION mark_first_run_setup_done() RETURNS trigger AS $$
BEGIN
    INSERT INTO first_run_setup_done (id) VALUES (true) ON CONFLICT (id) DO NOTHING;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER tenants_mark_first_run_setup_done
    AFTER INSERT ON tenants
    FOR EACH ROW WHEN (NEW.kind <> 'demo')
    EXECUTE FUNCTION mark_first_run_setup_done();

-- +goose Down
DROP TRIGGER IF EXISTS tenants_mark_first_run_setup_done ON tenants;
DROP FUNCTION IF EXISTS mark_first_run_setup_done();
DROP TABLE IF EXISTS first_run_setup_done;
