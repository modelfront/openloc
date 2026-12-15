-- First-run setup of a server that is not set up yet.

-- name: LockFirstRunSetup :exec
-- Internal: serialises first-run setup across requests and replicas for the
-- rest of the transaction, so two visitors cannot both create the first
-- organization.
SELECT pg_advisory_xact_lock(hashtextextended('first_run_setup', 0));

-- name: SetupDone :one
-- Internal: server-wide, no tenant scope. True once the first organization
-- was created, also after it is deleted (first_run_setup_done); the shared
-- demo organization, which every server builds at start, does not count.
SELECT EXISTS (
    SELECT 1 FROM first_run_setup_done
    UNION ALL
    SELECT 1 FROM tenants WHERE kind <> 'demo'
) AS setup_done;
